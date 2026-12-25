package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime/trace"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	serveutil "github.com/nhost/nhost/internal/lib/serve"
	"github.com/nhost/nhost/services/storage/image"
)

const unrelatedDefaultMuxPath = "/debug/storage-unrelated-default-mux"

// registerUnrelatedDefaultRoute adds a route to http.DefaultServeMux that the
// diagnostics listener must not expose.
var registerUnrelatedDefaultRoute = sync.OnceFunc(
	func() {
		http.HandleFunc(unrelatedDefaultMuxPath, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusTeapot)
		})
	},
)

// closeObserver records when the server closes the listener it was given.
type closeObserver struct {
	net.Listener

	once   sync.Once
	closed chan struct{}
}

func (l *closeObserver) Close() error {
	l.once.Do(func() { close(l.closed) })

	return l.Listener.Close() //nolint:wrapcheck // Test pass-through.
}

func testListener(t *testing.T) net.Listener {
	t.Helper()

	var config net.ListenConfig

	listener, err := config.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = listener.Close() })

	return listener
}

type profilingCase struct {
	name string
	// occupyPublic makes the public listener fail to bind after Build, so the
	// runner rolls the built service back without starting its worker.
	occupyPublic bool
	// diagnosticsFails makes the diagnostics listener fail to bind; the
	// service must still start.
	diagnosticsFails bool
	timedTrace       bool
}

//nolint:paralleltest // Runtime tracing is process-wide.
func TestProfilingLifecycle(t *testing.T) {
	for _, tc := range []profilingCase{
		{name: "cancel"},
		{name: "cancel during trace", timedTrace: true},
		{name: "public bind failure during trace", occupyPublic: true, timedTrace: true},
		{name: "public bind failure rolls back", occupyPublic: true},
		{name: "diagnostics bind failure is not fatal", diagnosticsFails: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.timedTrace && trace.IsEnabled() {
				t.Skip("runtime tracing already enabled")
			}

			runProfilingCase(t, tc)
		})
	}
}

func runProfilingCase(t *testing.T, tc profilingCase) {
	t.Helper()

	waitCtx, finish := context.WithTimeout(t.Context(), 5*time.Second)
	defer finish()

	ctx, cancel := context.WithCancel(waitCtx)
	defer cancel()

	diagnostics := &closeObserver{Listener: testListener(t), closed: make(chan struct{})}
	listen := func(context.Context) (net.Listener, error) {
		if tc.diagnosticsFails {
			return nil, syscall.EADDRINUSE
		}

		return diagnostics, nil
	}

	publicAddr := "127.0.0.1:0"
	if tc.occupyPublic {
		publicAddr = testListener(t).Addr().String()
	}

	started := make(chan struct{})

	var closed, expired atomic.Bool

	defs := []serveutil.Definition{
		withDiagnostics(profilingTestDefinition(started, &closed), listen),
	}

	var resume chan struct{}

	if tc.occupyPublic && tc.timedTrace {
		// Hold the public bind until the trace is active, after diagnostics Build returns.
		resume = make(chan struct{})

		defs = append(defs, serveutil.Definition{
			Name: "probe",
			Build: func(ctx context.Context, _ *slog.Logger) (*serveutil.Service, error) {
				select {
				case <-resume:
				case <-ctx.Done():
				}

				return &serveutil.Service{}, nil
			},
		})
	}

	done := make(chan error, 1)
	go func() {
		done <- serveutil.Run(ctx, &http.Server{Addr: publicAddr}, serveutil.Options{
			Logger:          slog.New(slog.DiscardHandler),
			ShutdownTimeout: 500 * time.Millisecond,
			Expire:          func() { expired.Store(true) },
		}, defs...)
	}()

	if !tc.occupyPublic {
		profilingResult(ctx, t, started)
	}

	if tc.timedTrace {
		traceDone := startTimedTrace(waitCtx, t, diagnostics.Addr().String())
		defer func() { <-traceDone }()

		if resume != nil {
			close(resume)
		}
	} else if !tc.occupyPublic && !tc.diagnosticsFails {
		checkProfilingListener(ctx, t, diagnostics.Addr().String())
	}

	if !tc.occupyPublic {
		cancel()
	}

	err := profilingResult(waitCtx, t, done)
	checkProfilingOutcome(t, tc, err, started)
	checkProfilingCleanup(t, tc, diagnostics, expired.Load(), closed.Load())
}

func checkProfilingCleanup(
	t *testing.T, tc profilingCase,
	diagnostics *closeObserver, expired, closed bool,
) {
	t.Helper()

	if expired {
		t.Error("profiling exhausted the shutdown budget")
	}

	if !closed {
		t.Error("the service's own close hook was not called")
	}

	if !tc.diagnosticsFails {
		// Observe the close directly: dialing the freed port could reach another
		// test's listener that reused it.
		select {
		case <-diagnostics.closed:
		default:
			t.Error("diagnostics listener was not closed when the runner returned")
		}
	}
}

func checkProfilingOutcome(t *testing.T, tc profilingCase, err error, started <-chan struct{}) {
	t.Helper()

	if !tc.occupyPublic {
		if err != nil {
			t.Errorf("runner result = %v; want nil", err)
		}

		return
	}

	if !errors.Is(err, syscall.EADDRINUSE) || errors.Is(err, serveutil.ErrShutdownTimeout) {
		t.Errorf("runner result = %v; want only the public bind failure", err)
	}

	select {
	case <-started:
		t.Error("worker started although the public listener failed to bind")
	default:
	}
}

func profilingTestDefinition(
	started chan<- struct{},
	closed *atomic.Bool,
) serveutil.Definition {
	return serveutil.Definition{
		Name:     "test-service",
		Patterns: []string{"/"},
		Build: func(_ context.Context, _ *slog.Logger) (*serveutil.Service, error) {
			return &serveutil.Service{
				Handler: http.NewServeMux(),
				Background: func(ctx context.Context) error {
					close(started)
					<-ctx.Done()

					return nil
				},
				Close: func(_ context.Context) error {
					closed.Store(true)

					return nil
				},
			}, nil
		},
	}
}

func profilingResult[T any](ctx context.Context, t *testing.T, ch <-chan T) T {
	t.Helper()

	select {
	case got := <-ch:
		return got
	case <-ctx.Done():
		t.Fatalf("waiting for profiling lifecycle: %v", ctx.Err())

		var zero T

		return zero
	}
}

func checkProfilingListener(ctx context.Context, t *testing.T, addr string) {
	t.Helper()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/debug/pprof/", nil)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	if err := resp.Body.Close(); err != nil {
		t.Error(err)
	}

	if resp.StatusCode != http.StatusOK {
		t.Errorf("pprof index returned %d; want 200", resp.StatusCode)
	}
}

// The client outlives runner cancellation so only the server can end the trace early.
func startTimedTrace(ctx context.Context, t *testing.T, addr string) <-chan struct{} {
	t.Helper()

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		"http://"+addr+"/debug/pprof/trace?seconds=3",
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}

	done := make(chan struct{})
	go func() {
		defer close(done)

		resp, err := client.Do(req)
		if err != nil {
			t.Error(err)
			return
		}

		if _, err := io.Copy(io.Discard, resp.Body); err != nil {
			t.Error(err)
		}

		if err := resp.Body.Close(); err != nil {
			t.Error(err)
		}

		if resp.StatusCode != http.StatusOK {
			t.Errorf("trace: %s", resp.Status)
		}
	}()

	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()

	for !trace.IsEnabled() {
		select {
		case <-done:
			t.Fatal("trace ended before shutdown")
		case <-ctx.Done():
			<-done
			t.Fatal("waiting for trace to start")
		case <-ticker.C:
		}
	}

	return done
}

// TestProfilingMux checks actual responses from the private diagnostics mux.
func TestProfilingMux(t *testing.T) {
	t.Parallel()

	registerUnrelatedDefaultRoute()
	image.NewTransformer(1, image.DefaultMaxImageDimension, image.DefaultMaxBlurSigma)

	logger := slog.New(slog.DiscardHandler)
	first, second := newProfilingMux(logger), newProfilingMux(logger)

	tests := []struct {
		path string
		want int
	}{
		{"/debug/pprof/", http.StatusOK},
		{"/debug/pprof/cmdline", http.StatusOK},
		{"/debug/pprof/symbol", http.StatusOK},
		{"/debug/pprof/goroutine?debug=1", http.StatusOK},
		{"/debug/vips", http.StatusOK},
		{unrelatedDefaultMuxPath, http.StatusNotFound},
		{"/debug/other", http.StatusNotFound},
	}
	for _, tc := range tests {
		t.Run(tc.path, func(t *testing.T) {
			t.Parallel()

			for _, mux := range []*http.ServeMux{first, second} {
				req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, tc.path, nil)
				w := httptest.NewRecorder()
				mux.ServeHTTP(w, req)

				if w.Code != tc.want {
					t.Errorf("%s: status = %d; want %d", tc.path, w.Code, tc.want)
				}

				if tc.path == "/debug/vips" &&
					(w.Header().Get("Content-Type") != "application/json" || !json.Valid(w.Body.Bytes())) {
					t.Errorf("expected vips memory stats as JSON, got %q", w.Body)
				}
			}
		})
	}

	// The unrelated route really is on the default mux, and /debug/vips is not.
	for path, want := range map[string]int{
		unrelatedDefaultMuxPath: http.StatusTeapot,
		"/debug/vips":           http.StatusNotFound,
	} {
		w := httptest.NewRecorder()
		http.DefaultServeMux.ServeHTTP(
			w,
			httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil),
		)

		if w.Code != want {
			t.Errorf("default mux %s: status = %d; want %d", path, w.Code, want)
		}
	}
}
