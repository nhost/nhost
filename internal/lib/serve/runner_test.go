package serve_test

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/nhost/nhost/internal/lib/serve"
)

var (
	errTest  = errors.New("test failure")
	errClose = errors.New("close failure")
)

const waitLimit = 3 * time.Second

func options() serve.Options {
	return serve.Options{
		Addr: "127.0.0.1:0", Logger: slog.New(slog.DiscardHandler), ShutdownTimeout: time.Second,
	}
}

func definition(name string, service *serve.Service) serve.Definition {
	return serve.Definition{
		Name:  name,
		Build: func(context.Context, *slog.Logger) (*serve.Service, error) { return service, nil },
	}
}

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()

	select {
	case result := <-ch:
		return result
	case <-time.After(waitLimit):
		t.Fatal("timed out waiting for result")

		var zero T

		return zero
	}
}

func TestRun_ValidatesBeforeBuilding(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		alter func(*serve.Options, []serve.Definition) []serve.Definition
	}{
		{
			"missing logger",
			func(o *serve.Options, ds []serve.Definition) []serve.Definition { o.Logger = nil; return ds },
		},
		{
			"missing budget",
			func(o *serve.Options, ds []serve.Definition) []serve.Definition { o.ShutdownTimeout = 0; return ds },
		},
		{
			"no definitions",
			func(_ *serve.Options, _ []serve.Definition) []serve.Definition { return nil },
		},
		{
			"missing name",
			func(_ *serve.Options, ds []serve.Definition) []serve.Definition { ds[1].Name = ""; return ds },
		},
		{
			"duplicate name",
			func(_ *serve.Options, ds []serve.Definition) []serve.Definition { ds[1].Name = ds[0].Name; return ds },
		},
		{
			"missing build",
			func(_ *serve.Options, ds []serve.Definition) []serve.Definition { ds[1].Build = nil; return ds },
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			opts := options()
			defs := []serve.Definition{
				{Name: "first", Build: func(context.Context, *slog.Logger) (*serve.Service, error) {
					t.Error("built before validating all options and definitions")
					return nil, errTest
				}},
				definition("second", nil),
			}

			defs = tc.alter(&opts, defs)
			if err := serve.Run(t.Context(), opts, defs...); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

// TestRun_Rollback exercises the stopped-before-start path with real loopback bind errors.
func TestRun_Rollback(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		want         error
		handlerCount int
		wantClosed   []string
	}{
		{"build fails", errTest, 1, []string{"second", "first"}},
		{"nil build result", nil, 1, []string{"second", "first"}},
		{"startup cancelled", context.Canceled, 1, []string{"second", "first"}},
		{"no handler", nil, 0, []string{"second", "first"}},
		{"multiple handlers", nil, 2, []string{"second", "first"}},
		{"occupied port", syscall.EADDRINUSE, 1, []string{"second", "first"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			testRollback(t, tc.name, tc.want, tc.handlerCount, tc.wantClosed)
		})
	}
}

func testRollback(t *testing.T, mode string, want error, handlerCount int, wantClosed []string) {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	opts := options()
	if mode == "occupied port" {
		opts.Addr = occupyPort(t, opts.Addr)
	}

	closed := make(chan string, len(wantClosed))
	defs := rollbackDefinitions(ctx, t, cancel, opts.Logger, mode, handlerCount, closed)

	switch mode {
	case "build fails":
		defs = append(
			defs,
			serve.Definition{
				Name: "broken",
				Build: func(context.Context, *slog.Logger) (*serve.Service, error) {
					return nil, errTest
				},
			},
		)
	case "nil build result":
		defs = append(defs, definition("broken", nil))
	}

	if err := serve.Run(ctx, opts, defs...); err == nil || (want != nil && !errors.Is(err, want)) {
		t.Fatalf("rollback error = %v; want failure wrapping %v", err, want)
	}

	got := make([]string, 0, len(closed))
	for range len(closed) {
		got = append(got, <-closed)
	}

	if !slices.Equal(got, wantClosed) {
		t.Fatalf("close order = %v; want %v", got, wantClosed)
	}
}

func rollbackDefinitions(ctx context.Context, t *testing.T, cancel context.CancelFunc,
	expectedLogger *slog.Logger, mode string, handlerCount int, closed chan<- string,
) []serve.Definition {
	t.Helper()

	defs := make([]serve.Definition, 0, 3)
	for i, name := range []string{"first", "second"} {
		defs = append(
			defs,
			serve.Definition{
				Name: name,
				Build: func(got context.Context, logger *slog.Logger) (*serve.Service, error) {
					if got != ctx || logger != expectedLogger {
						t.Error("Build did not receive the original context and logger")
					}

					if mode == "startup cancelled" && i == 1 {
						cancel()
					}

					service := &serve.Service{
						Background: func(context.Context) error { t.Error("worker started during rollback"); return nil },
						Close: func(shutdownCtx context.Context) error {
							if shutdownCtx.Err() != nil {
								t.Errorf("rollback context is expired: %v", shutdownCtx.Err())
							}

							closed <- name

							return nil
						},
					}
					if i < handlerCount {
						service.Handler = http.NewServeMux()
					}

					return service, nil
				},
			},
		)
	}

	return defs
}

func occupyPort(t *testing.T, addr string) string {
	t.Helper()

	var config net.ListenConfig

	listener, err := config.Listen(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := listener.Close(); err != nil {
			t.Error(err)
		}
	})

	return listener.Addr().String()
}

func TestRun_WorkerExit(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		result error
	}{
		{"clean", nil}, {"unexpected", errTest}, {"independent cancellation", context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithTimeout(t.Context(), waitLimit)
			defer cancel()

			var closeCalls atomic.Int32

			service := &serve.Service{
				Handler:    http.NewServeMux(),
				Background: func(context.Context) error { return tc.result },
				Close: func(context.Context) error {
					closeCalls.Add(1)

					if tc.result != nil {
						return errClose
					}

					return nil
				},
			}

			err := serve.Run(ctx, options(), definition("test worker", service))
			if ctx.Err() != nil || closeCalls.Load() != 1 || !errors.Is(err, tc.result) ||
				(tc.result != nil && (!errors.Is(err, errClose) || !strings.Contains(err.Error(), "test worker"))) {
				t.Fatalf(
					"Run = %v, %d closes, caller context = %v",
					err,
					closeCalls.Load(),
					ctx.Err(),
				)
			}
		})
	}
}

func TestRun_ClosesLateWorkerOnce(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	opts := options()
	opts.ShutdownTimeout = 120 * time.Millisecond
	started := make(chan struct{})
	cancelled := make(chan struct{})
	release := make(chan struct{})

	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()

	lateClosed := make(chan lateCloseObservation, 2)

	type observation struct {
		name     string
		deadline time.Time
		err      error
	}

	eligible := make(chan observation, 2)
	closeHook := func(name string) func(context.Context) error {
		return func(ctx context.Context) error {
			deadline, _ := ctx.Deadline()
			eligible <- observation{name: name, deadline: deadline, err: ctx.Err()}

			return nil
		}
	}

	result := make(chan error, 1)
	go func() {
		result <- serve.Run(ctx, opts,
			definition("first", &serve.Service{Handler: http.NewServeMux(), Close: closeHook("first")}),
			definition("stuck", &serve.Service{
				Background: func(ctx context.Context) error {
					close(started)
					<-ctx.Done()
					close(cancelled)
					<-release

					return ctx.Err()
				},
				Close: func(ctx context.Context) error {
					deadline, ok := ctx.Deadline()
					lateClosed <- lateCloseObservation{done: ctx.Done(), remaining: time.Until(deadline), hasDeadline: ok, err: ctx.Err()}

					return nil
				},
			}),
			definition("last", &serve.Service{Close: closeHook("last")}),
		)
	}()

	receive(t, started)

	start := time.Now()

	cancel()
	receive(t, cancelled)

	err := receive(t, result)
	if elapsed := time.Since(
		start,
	); elapsed < opts.ShutdownTimeout ||
		elapsed > 5*opts.ShutdownTimeout {
		t.Errorf("Run returned after %s; expected near %s", elapsed, opts.ShutdownTimeout)
	}

	if !errors.Is(err, context.DeadlineExceeded) ||
		!strings.Contains(err.Error(), "background for stuck") {
		t.Fatalf("Run = %v; want timeout naming stuck background", err)
	}

	select {
	case <-lateClosed:
		t.Fatal("stuck service closed before its worker returned")
	default:
	}

	// An expired deadline still dispatches both hooks in reverse order.
	// Once dispatched, their goroutines can observe the deadline in either order.
	last := strings.Index(err.Error(), "closing last:")

	first := strings.Index(err.Error(), "closing first:")
	if last < 0 || first <= last {
		t.Errorf("Run = %v; want expired closes reported in reverse order", err)
	}

	one, two := receive(t, eligible), receive(t, eligible)
	if one.name == two.name || one.deadline != two.deadline ||
		!errors.Is(
			one.err,
			context.DeadlineExceeded,
		) || !errors.Is(two.err, context.DeadlineExceeded) {
		t.Errorf("eligible closes = %+v and %+v; want both on the same expired context", one, two)
	}

	unblock()
	assertLateClose(t, lateClosed, opts.ShutdownTimeout)
}

type lateCloseObservation struct {
	done        <-chan struct{}
	remaining   time.Duration
	hasDeadline bool
	err         error
}

func assertLateClose(t *testing.T, lateClosed <-chan lateCloseObservation, timeout time.Duration) {
	t.Helper()

	got := receive(t, lateClosed)
	if !got.hasDeadline || got.err != nil || got.remaining <= 0 || got.remaining > timeout {
		t.Errorf(
			"late Close had %s remaining (deadline present: %t), context error = %v",
			got.remaining,
			got.hasDeadline,
			got.err,
		)
	}

	receive(t, got.done)

	select {
	case <-lateClosed:
		t.Fatal("late Close ran twice")
	case <-time.After(20 * time.Millisecond):
	}
}

func TestRun_CloseTimeoutDoesNotResetDeadline(t *testing.T) {
	t.Parallel()

	opts := options()
	opts.ShutdownTimeout = 100 * time.Millisecond
	deadline := make(chan time.Time, 1)
	laterCtx := make(chan context.Context, 1)

	release := make(chan struct{})
	defer close(release)

	err := serve.Run(t.Context(), opts,
		definition("later", &serve.Service{
			Handler:    http.NewServeMux(),
			Background: func(context.Context) error { return nil },
			Close:      func(ctx context.Context) error { laterCtx <- ctx; return nil },
		}),
		definition("blocking close", &serve.Service{Close: func(ctx context.Context) error {
			end, _ := ctx.Deadline()
			deadline <- end

			<-release

			return nil
		}}),
	)
	if !errors.Is(err, context.DeadlineExceeded) ||
		!strings.Contains(err.Error(), "closing blocking close") {
		t.Fatalf("Run = %v; want named Close timeout", err)
	}

	ctx := receive(t, laterCtx)
	if end, _ := ctx.Deadline(); end != receive(t, deadline) ||
		!errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Errorf(
			"later close did not receive the original expired deadline: %v, %v",
			end,
			ctx.Err(),
		)
	}
}
