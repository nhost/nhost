package serve

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

var errTestWorker = errors.New("worker failure")

func TestRunBackgroundOnlyService(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	stopped := make(chan struct{})
	closed := make(chan struct{})
	worker := serviceWithHooks("worker", nil, func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		close(stopped)

		return ctx.Err()
	}, func(context.Context) error {
		select {
		case <-stopped:
		default:
			t.Error("closed worker resources before the worker exited")
		}

		close(closed)

		return nil
	})
	worker.Patterns = nil

	run := startTestServer(t, time.Second, worker, testDefinition("http", http.NotFoundHandler()))
	conn := dialHTTP1(t, run.addr(t))
	waitTest(t, started, "the worker to start")
	conn.send("GET / HTTP/1.1\r\nHost: localhost\r\n\r\n")
	conn.expectStatus(http.StatusNotFound, time.Second)

	run.cancel()

	if err := run.wait(t); err != nil {
		t.Fatal(err)
	}

	waitTest(t, closed, "Close to run")
}

func TestRunStopsOnWorkerExit(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		err  error
	}{
		{"normal exit", nil},
		{"failure", errTestWorker},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			stopWorker := make(chan struct{})

			stop := sync.OnceFunc(func() { close(stopWorker) })
			defer stop()

			closed := make(chan struct{})
			def := serviceWithHooks(
				"test",
				http.NotFoundHandler(),
				func(context.Context) error {
					<-stopWorker

					return tt.err
				},
				func(context.Context) error {
					close(closed)

					return nil
				},
			)
			run := startTestServer(t, time.Second, def)
			run.addr(t)
			stop()

			if err := run.wait(t); !errors.Is(err, tt.err) {
				t.Fatalf("Run = %v, want %v", err, tt.err)
			}

			waitTest(t, closed, "Close to run")
		})
	}
}

func TestRunWorkerErrorDuringCancellation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		failure error
	}{
		{"joined cancellation alone", nil},
		{"cancellation and failure", errTestWorker},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			def := serviceWithHooks(
				"indexer",
				http.NotFoundHandler(),
				func(ctx context.Context) error {
					<-ctx.Done()

					return fmt.Errorf("flushing: %w", errors.Join(ctx.Err(), tt.failure))
				},
				nil,
			)
			run := startTestServer(t, time.Second, def)
			run.addr(t)
			run.cancel()

			err := run.wait(t)
			if tt.failure == nil {
				if err != nil {
					t.Fatal(err)
				}

				return
			}

			if !errors.Is(err, tt.failure) || !errors.Is(err, context.Canceled) ||
				!strings.Contains(err.Error(), "running background for indexer") {
				t.Fatalf("Run = %v, want service, failure and cancellation", err)
			}
		})
	}
}

var errTestClose = errors.New("cleanup failed")

func TestShutdownBudgetStartsAtCancellationAndDisarmsOnExit(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		stopping, stop := context.WithCancel(t.Context())

		unexpected := func() { t.Error("expired after shutdown finished") }

		awaitBudget, finish := shutdownBudget(stopping, time.Second, unexpected, unexpected)
		defer finish()

		time.Sleep(2 * time.Second)
		stop()

		budget := awaitBudget()
		if deadline, ok := budget.Deadline(); !ok || time.Until(deadline) != time.Second {
			t.Fatalf("shutdown budget deadline = %s, want one second from cancellation", deadline)
		}

		finish()
		<-budget.Done()
		time.Sleep(2 * time.Second)
	})
}

func TestShutdownBudgetReportsExpiryAtCleanupBoundary(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		// Each iteration wakes at the deadline without waiting for the timer
		// callback, so the scheduler picks which runs first. A missing wait in
		// the finalizer fails only when the test goroutine wins; repeating the
		// scenario makes that order, and the regression, near certain.
		for i := range 32 {
			if !shutdownBudgetReportsExpiryAtCleanupBoundary(t, i) {
				return
			}
		}
	})
}

func shutdownBudgetReportsExpiryAtCleanupBoundary(t *testing.T, iteration int) bool {
	t.Helper()

	stopping, stop := context.WithCancel(t.Context())

	release := make(chan struct{})
	defer close(release)

	reported := make(chan struct{})
	expired := make(chan struct{})
	budget, finish := shutdownBudget(stopping, time.Second,
		func() { close(reported) },
		func() {
			close(expired)
			<-release
		},
	)

	services := []runningService{runningTestService("first", &Service{})}

	stop()

	ctx := budget()

	time.Sleep(time.Second)
	services[0].completeCleanup(errTestClose)

	err := awaitServiceCleanup(ctx, services, nil)
	if !errors.Is(err, ErrShutdownTimeout) || !errors.Is(err, errTestClose) {
		t.Fatalf("iteration %d: %v", iteration, err)
	}

	finish()

	select {
	case <-reported:
	default:
		t.Errorf("iteration %d: missing deadline record on return", iteration)
	}

	synctest.Wait()

	select {
	case <-expired:
	default:
		t.Errorf("iteration %d: disarmed expiry after timeout", iteration)
	}

	return !t.Failed()
}

func TestRunLogsDeadlineBeforeExpire(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		stage, pending string
		wantErr        error
	}{
		{"build", `["slow"]`, context.Canceled},
		{"rollback", `["route","slow"]`, ErrShutdownTimeout},
	} {
		t.Run(tt.stage, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				ctx, stop := context.WithCancel(t.Context())
				defer stop()

				release := make(chan struct{})

				unblock := sync.OnceFunc(func() { close(release) })
				defer unblock()

				var logs bytes.Buffer

				logged := make(chan string, 1)
				opts := Options{
					Logger:          slog.New(slog.NewJSONHandler(&logs, nil)),
					ShutdownTimeout: time.Second,
					Expire:          func() { logged <- logs.String() },
				}

				slow := serviceWithHooks("slow", nil, nil, func(context.Context) error {
					<-release
					return nil
				})
				slow.Patterns = nil

				defs := []Definition{testDefinition("route", http.NotFoundHandler()), slow}
				if tt.stage == "build" {
					defs[1].Build = func(ctx context.Context, _ *slog.Logger) (*Service, error) {
						stop()
						<-release

						return nil, ctx.Err()
					}
				} else {
					finished := serviceWithHooks("finished", nil, nil, nil)
					finished.Patterns = nil
					defs = append(defs, finished, Definition{
						Name: "failed",
						Build: func(context.Context, *slog.Logger) (*Service, error) {
							return nil, errTestClose
						},
					})
				}

				result := make(chan error, 1)
				go func() { result <- Run(ctx, &http.Server{}, opts, defs...) }()

				output := waitTest(t, logged, "Expire to observe the deadline log")
				for _, want := range []string{
					`"msg":"shutdown deadline exceeded"`, `"stage":"` + tt.stage + `"`,
					`"pending":` + tt.pending, `"invoking_expire":true`,
				} {
					if !strings.Contains(output, want) {
						t.Errorf("log before Expire is missing %s: %s", want, output)
					}
				}

				unblock()

				if err := waitTest(t, result, "Run to return"); !errors.Is(err, tt.wantErr) {
					t.Fatalf("Run = %v, want %v", err, tt.wantErr)
				}
			})
		})
	}
}

func TestLateCleanupGetsFreshDeadlineAfterWorkerExits(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		const limit = time.Second

		budget, cancel := context.WithTimeout(t.Context(), limit)
		defer cancel()

		release := make(chan struct{})

		releaseWorker := sync.OnceFunc(func() { close(release) })
		defer releaseWorker()

		closed := make(chan time.Duration, 1)

		var logs bytes.Buffer

		opts := Options{Logger: slog.New(slog.NewTextHandler(&logs, nil)), ShutdownTimeout: limit}
		services := []runningService{runningTestService("slow worker", &Service{
			Background: func(context.Context) error {
				<-release

				return errTestWorker
			},
			Close: func(ctx context.Context) error {
				deadline, ok := ctx.Deadline()
				if !ok || ctx.Err() != nil {
					t.Error("late Close needs a fresh deadline")
				}

				closed <- time.Until(deadline)

				return errTestClose
			},
		})}
		service := &services[0]
		service.startBackground(t.Context(), func(error) {})

		start := time.Now()

		err := shutdown(
			budget,
			&http.Server{},
			func() {},
			services,
			opts,
		)
		if !errors.Is(err, ErrShutdownTimeout) || time.Since(start) != limit {
			t.Fatalf(
				"drain returned %v after %s, want timeout at %s",
				err,
				time.Since(start),
				limit,
			)
		}

		assertPending(t, closed, "closed while worker was still running")
		synctest.Sleep(2 * limit)
		releaseWorker()
		synctest.Wait()

		select {
		case got := <-closed:
			if got != limit {
				t.Fatalf("late Close budget = %s, want %s", got, limit)
			}
		default:
			t.Fatal("Close never ran after the worker returned")
		}

		for _, want := range []string{service.name, errTestWorker.Error(), errTestClose.Error()} {
			if !strings.Contains(logs.String(), want) {
				t.Errorf("late cleanup log missing %q: %s", want, logs.String())
			}
		}
	})
}

func TestCleanupReserveDoesNotShortenCloseDeadline(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		budget, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()

		httpServer := httptest.NewTestServer(t, http.NotFoundHandler())

		transport, ok := httpServer.Client().Transport.(*http.Transport)
		if !ok {
			t.Fatal("expected an HTTP transport")
		}

		idle, err := transport.DialContext(t.Context(), "tcp", "example.com:80")
		if err != nil {
			t.Fatal(err)
		}

		defer closeTestConn(t, idle)

		synctest.Wait()

		services := []runningService{runningTestService("slow cleanup", &Service{
			Close: func(ctx context.Context) error {
				time.Sleep(27 * time.Second)

				return ctx.Err()
			},
		})}

		if err := shutdown(
			budget,
			httpServer.Config,
			func() { t.Error("canceled requests while only cleanup was running") },
			services,
			Options{Logger: slog.New(slog.DiscardHandler), CleanupReserve: 5 * time.Second},
		); err != nil {
			t.Errorf("shutdown = %v, want successful cleanup", err)
		}
	})
}

func TestShutdownForceClosesHTTPBeforeCleanupDeadline(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		const total, reserve = 30 * time.Second, 5 * time.Second

		entered := make(chan struct{})
		release := make(chan struct{})

		unblock := sync.OnceFunc(func() { close(release) })
		defer unblock()

		services := []runningService{runningTestService("active", &Service{
			Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				close(entered)
				<-release
			}),
			Close: func(ctx context.Context) error {
				<-release
				time.Sleep(2 * time.Second)

				return ctx.Err()
			},
		})}
		// Keep the handler and cleanup blocked on channels so virtual time can advance.
		server := httptest.NewTestServer(t, services[0].Handler)
		conn := dialTestHTTP1(t, server)
		conn.send("GET / HTTP/1.1\r\nHost: localhost\r\n\r\n")
		<-entered

		started := time.Now()

		budget, cancel := context.WithTimeout(t.Context(), total)
		defer cancel()

		canceled := make(chan time.Duration, 1)
		result := make(chan error, 1)

		go func() {
			result <- shutdown(budget, server.Config, func() {
				canceled <- time.Since(started)
			}, services, Options{
				Logger: slog.New(slog.DiscardHandler), ShutdownTimeout: total, CleanupReserve: reserve,
			})
		}()

		select {
		case elapsed := <-canceled:
			if elapsed != total-reserve {
				t.Errorf("request cancellation after %s, want %s", elapsed, total-reserve)
			}
		case <-budget.Done():
			t.Fatal("HTTP cutoff did not cancel requests before the overall deadline")
		}

		conn.expectPeerClose(started.Add(total))
		unblock()

		if err := <-result; !errors.Is(err, ErrShutdownTimeout) ||
			!errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("shutdown = %v, want HTTP cutoff error", err)
		}

		if elapsed := time.Since(started); elapsed != total-reserve+2*time.Second {
			t.Errorf(
				"shutdown returned after %s, want cleanup to finish during the reserve",
				elapsed,
			)
		}
	})
}

func TestShutdownReportsWorkerFailureWhenCloseIsBlocked(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		defer close(release)

		services := []runningService{runningTestService("failed", &Service{
			Background: func(context.Context) error { return errTestWorker },
			Close: func(context.Context) error {
				<-release

				return nil
			},
		})}
		service := &services[0]
		service.startBackground(t.Context(), func(error) {})
		waitTest(t, service.workerDone, "the worker failure")

		budget, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()

		err := shutdown(budget, &http.Server{}, func() {}, services,
			Options{Logger: slog.New(slog.DiscardHandler), ShutdownTimeout: time.Second})
		if !errors.Is(err, ErrShutdownTimeout) || !errors.Is(err, errTestWorker) {
			t.Fatalf("shutdown = %v, want both the timeout and the worker error", err)
		}
	})
}

func TestShutdownAndRollbackKeepCompletedCloseErrors(t *testing.T) {
	t.Parallel()

	for _, mode := range []string{"shutdown", "rollback"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				budget, cancel := context.WithTimeout(t.Context(), time.Second)
				defer cancel()

				release := make(chan struct{})
				defer close(release)

				services := []runningService{
					runningTestService("blocked", &Service{Close: func(context.Context) error {
						<-release

						return nil
					}}),
					runningTestService(
						"failed",
						&Service{Close: func(context.Context) error { return errTestClose }},
					),
				}
				logger := slog.New(slog.DiscardHandler)

				var err error
				if mode == "rollback" {
					err = rollbackServices(budget, services, logger, nil)
				} else {
					err = shutdown(
						budget,
						&http.Server{},
						func() {},
						services,
						Options{Logger: logger},
					)
				}

				if !errors.Is(err, ErrShutdownTimeout) || !errors.Is(err, errTestClose) {
					t.Fatalf(
						"%s = %v, want both the timeout and the completed Close error",
						mode,
						err,
					)
				}
			})
		})
	}
}

func runningTestService(name string, hooks *Service) runningService {
	return runningService{
		Service: *hooks, name: name, cleanupDone: make(chan struct{}),
	}
}
