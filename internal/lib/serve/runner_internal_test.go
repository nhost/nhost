package serve

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const testWait = 3 * time.Second

func waitFor[T any](t *testing.T, ch <-chan T) T {
	t.Helper()

	select {
	case result := <-ch:
		return result
	case <-time.After(testWait):
		t.Fatal("timed out waiting for event")

		var zero T

		return zero
	}
}

func loopback(t *testing.T) net.Listener {
	t.Helper()

	var cfg net.ListenConfig

	listener, err := cfg.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			t.Error(err)
		}
	})

	return listener
}

type observedListener struct {
	net.Listener

	closed chan struct{}
	once   sync.Once
}

func (l *observedListener) Close() error {
	err := l.Listener.Close()
	l.once.Do(func() { close(l.closed) })

	if err != nil {
		return fmt.Errorf("closing observed listener: %w", err)
	}

	return nil
}

func TestBind_StandaloneHandlerAndTimeouts(t *testing.T) {
	t.Parallel()

	opts := Options{
		Addr:              "127.0.0.1:0",
		ReadTimeout:       41 * time.Second,
		WriteTimeout:      42 * time.Second,
		IdleTimeout:       43 * time.Second,
		ReadHeaderTimeout: 4 * time.Second,
	}
	handler := http.NewServeMux()

	server, listener, err := bind(t.Context(), opts, []builtService{
		{name: "standalone", service: &Service{Handler: handler}},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := listener.Close(); err != nil {
			t.Error(err)
		}
	})

	if server.Handler != handler {
		t.Error("standalone handler was wrapped")
	}

	if got, want := [4]time.Duration{
		server.ReadTimeout, server.WriteTimeout, server.IdleTimeout, server.ReadHeaderTimeout,
	}, [4]time.Duration{
		opts.ReadTimeout, opts.WriteTimeout, opts.IdleTimeout, opts.ReadHeaderTimeout,
	}; got != want {
		t.Errorf("read, write, idle and read-header timeouts = %v; want %v", got, want)
	}
}

func TestRunHTTP_DrainAndTeardown(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		expires bool
	}{{"drains", false}, {"drain expires", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			testDrain(t, tc.expires)
		})
	}
}

func testDrain(t *testing.T, expires bool) {
	t.Helper()
	listener := &observedListener{Listener: loopback(t), closed: make(chan struct{})}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	admitted := make(chan struct{})
	releaseRequest := make(chan struct{})

	finishRequest := sync.OnceFunc(func() { close(releaseRequest) })
	defer finishRequest()

	server := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			close(admitted)
			<-releaseRequest
			w.WriteHeader(http.StatusNoContent)
		}),
	}

	opts := Options{Logger: slog.New(slog.DiscardHandler), ShutdownTimeout: time.Second}
	if expires {
		opts.ShutdownTimeout = 120 * time.Millisecond
	}

	workers := make(chan string, 2)
	closed := make(chan string, 2)

	services := drainServices(t, workers, closed)
	if expires {
		services = drainTimeoutServices(t, closed)
	}

	runResult := make(chan error, 1)
	go func() { runResult <- runHTTP(ctx, opts, services, server, listener) }()

	requestDone := make(chan error, 1)
	go func() {
		client := &http.Client{Timeout: testWait}

		resp, err := client.Get("http://" + listener.Addr().String())
		if err == nil {
			err = resp.Body.Close()
		}

		requestDone <- err
	}()

	waitFor(t, admitted)
	cancel()
	waitFor(t, listener.closed)

	select {
	case name := <-workers:
		t.Fatalf("%s worker cancelled before the HTTP request drained", name)
	default:
	}

	if !expires {
		finishRequest()

		if err := waitFor(t, requestDone); err != nil {
			t.Fatal(err)
		}
	}

	err := waitFor(t, runResult)
	if expires {
		if !errors.Is(err, context.DeadlineExceeded) ||
			!strings.Contains(err.Error(), "failed to shutdown server") {
			t.Errorf("run error = %v; want HTTP drain timeout", err)
		}
	} else {
		if err != nil {
			t.Fatalf("run failed: %v", err)
		}

		if got := []string{
			waitFor(t, closed),
			waitFor(t, closed),
		}; !slices.Equal(
			got,
			[]string{"last", "first"},
		) {
			t.Fatalf("close order = %v; want last, first", got)
		}
	}

	if expires {
		waitFor(t, closed)
		waitFor(t, closed)
		finishRequest()

		if err := waitFor(t, requestDone); err != nil {
			t.Error(err)
		}
	}
}

func drainServices(t *testing.T, workers, closed chan string) []builtService {
	t.Helper()

	services := make([]builtService, 0, 2)
	for _, name := range []string{"first", "last"} {
		service := &Service{
			Background: func(ctx context.Context) error {
				<-ctx.Done()

				workers <- name

				return ctx.Err()
			},
			Close: func(ctx context.Context) error {
				if len(workers) != 2 || ctx.Err() != nil {
					t.Errorf(
						"closing %s before both workers finished or with invalid context: %v",
						name,
						ctx.Err(),
					)
				}

				closed <- name

				return nil
			},
		}
		services = append(services, builtService{name: name, service: service})
	}

	return services
}

func drainTimeoutServices(t *testing.T, closed chan<- string) []builtService {
	t.Helper()

	services := make([]builtService, 0, 2)
	for _, name := range []string{"first", "last"} {
		services = append(services, builtService{name: name, service: &Service{
			Close: func(ctx context.Context) error {
				if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
					t.Errorf("%s Close received a fresh deadline after drain timeout", name)
				}

				closed <- name

				return nil
			},
		}})
	}

	return services
}

func TestRunHTTP_ServeExit(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		stop func(*http.Server, net.Listener) error
		want error
	}{
		{"clean", func(server *http.Server, _ net.Listener) error { return server.Close() }, nil},
		{"unexpected", func(_ *http.Server, listener net.Listener) error { return listener.Close() }, net.ErrClosed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			listener := loopback(t)

			ctx, cancel := context.WithTimeout(t.Context(), testWait)
			defer cancel()

			server := &http.Server{Handler: http.NewServeMux()}
			opts := Options{Logger: slog.New(slog.DiscardHandler), ShutdownTimeout: time.Second}

			result := make(chan error, 1)
			go func() { result <- runHTTP(ctx, opts, nil, server, listener) }()

			client := &http.Client{Timeout: testWait}

			resp, err := client.Get("http://" + listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}

			if err := resp.Body.Close(); err != nil {
				t.Fatal(err)
			}

			if err := tc.stop(server, listener); err != nil {
				t.Fatal(err)
			}

			if err := waitFor(t, result); ctx.Err() != nil || !errors.Is(err, tc.want) {
				t.Errorf("Serve exit: %v; want %v before caller deadline", err, tc.want)
			}
		})
	}
}
