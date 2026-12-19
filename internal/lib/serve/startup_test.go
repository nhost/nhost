package serve_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nhost/nhost/internal/lib/serve"
)

var errTestBuild = errors.New("test build failure")

func TestRunRollsBackBuiltServicesInReverseOrder(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name    string
		failure error
		events  []string
	}{
		{"builder fails", errTestBuild, []string{"build first", "build second", "build third", "close second", "close first"}},
		{"port occupied before startup", syscall.EADDRINUSE, []string{"build first", "build second", "build third", "close third", "close second", "close first"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var cfg net.ListenConfig

			occupied, err := cfg.Listen(t.Context(), "tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() {
				if err := occupied.Close(); err != nil {
					t.Error(err)
				}
			})

			var events []string

			definitions := make([]serve.Definition, 0, 3)
			for _, name := range []string{"first", "second", "third"} {
				def := serve.Definition{
					Name:     name,
					Patterns: []string{"/" + name},
					Build: func(context.Context, *slog.Logger) (*serve.Service, error) {
						events = append(events, "build "+name)
						if name == "third" && errors.Is(tt.failure, errTestBuild) {
							return nil, errTestBuild
						}

						return &serve.Service{
							Handler: http.NotFoundHandler(),
							Background: func(context.Context) error {
								t.Error("background started before the server bound")
								return nil
							},
							Close: func(context.Context) error {
								events = append(events, "close "+name)
								return nil
							},
						}, nil
					},
				}
				definitions = append(definitions, def)
			}

			opts := serve.Options{
				Logger:          slog.New(slog.DiscardHandler),
				ShutdownTimeout: time.Second,
			}
			if err := serve.Run(
				t.Context(),
				&http.Server{Addr: occupied.Addr().String()},
				opts,
				definitions...); !errors.Is(
				err,
				tt.failure,
			) {
				t.Fatalf("Run = %v, want %v", err, tt.failure)
			}

			if !slices.Equal(events, tt.events) {
				t.Fatalf("events = %v, want %v", events, tt.events)
			}
		})
	}
}

func TestRunPreservesBuildPanicDuringRollback(t *testing.T) {
	t.Parallel()

	var (
		closed []string
		logs   bytes.Buffer
	)

	logger := slog.New(slog.NewTextHandler(&logs, nil))
	first := serve.Definition{
		Name:     "auth",
		Patterns: []string{"/auth"},
		Build: func(context.Context, *slog.Logger) (*serve.Service, error) {
			return &serve.Service{
				Handler: http.NotFoundHandler(),
				Close: func(context.Context) error {
					closed = append(closed, "auth")
					return nil
				},
			}, nil
		},
	}
	second := serve.Definition{
		Name:     "storage",
		Patterns: []string{"/storage"},
		Build: func(context.Context, *slog.Logger) (*serve.Service, error) {
			return &serve.Service{
				Handler: http.NotFoundHandler(),
				Close: func(context.Context) error {
					closed = append(closed, "storage")

					panic("close failed")
				},
			}, nil
		},
	}
	want := &struct{ message string }{message: "initial build panic"}
	third := serve.Definition{
		Name:     "constellation",
		Patterns: []string{"/graphql"},
		Build: func(context.Context, *slog.Logger) (*serve.Service, error) {
			panic(want)
		},
	}
	func() {
		defer func() {
			if got := recover(); got != want {
				t.Errorf("panic = %v, want the original value %v", got, want)
			}
		}()

		_ = serve.Run(
			t.Context(),
			&http.Server{},
			serve.Options{
				Logger: logger, ShutdownTimeout: time.Second,
				Expire: func() { t.Error("startup rollback missed the deadline") },
			},
			first, second, third,
		)
	}()

	if !slices.Equal(closed, []string{"storage", "auth"}) {
		t.Errorf("close order = %v, want [storage auth]", closed)
	}

	if output := logs.String(); !strings.Contains(output, "service build panicked") ||
		!strings.Contains(
			output,
			"service=constellation",
		) || !strings.Contains(output, want.message) {
		t.Error("the original Build panic was not logged")
	}

	if !strings.Contains(
		logs.String(),
		"closing storage: startup rollback panicked: close failed",
	) {
		t.Error("rollback did not report the Storage close panic")
	}
}

func TestRunCancellationDuringBuild(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name    string
		blocked bool
	}{
		{"cooperative", false},
		{"ignores cancellation", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()

				started := make(chan struct{})

				release := make(chan struct{})

				unblock := sync.OnceFunc(func() { close(release) })
				defer unblock()

				expired := make(chan struct{})

				closed := make(chan string, 2)
				opts := serve.Options{
					Logger:          slog.New(slog.DiscardHandler),
					ShutdownTimeout: time.Second,
					Expire:          func() { close(expired) },
				}

				result := make(chan error, 1)
				go func() {
					result <- serve.Run(ctx, &http.Server{Addr: "127.0.0.1:0"}, opts,
						serve.Definition{Name: "first", Patterns: []string{"/first"}, Build: func(context.Context, *slog.Logger) (*serve.Service, error) {
							return buildTestService("first", closed), nil
						}},
						serve.Definition{Name: "second", Patterns: []string{"/second"}, Build: func(ctx context.Context, _ *slog.Logger) (*serve.Service, error) {
							close(started)
							<-ctx.Done()

							if tt.blocked {
								<-release
							}

							return buildTestService("second", closed), nil
						}},
					)
				}()

				<-started

				now := time.Now()

				cancel()

				if tt.blocked {
					<-expired
					unblock()
				}

				err := <-result
				if !errors.Is(err, context.Canceled) ||
					errors.Is(err, serve.ErrShutdownTimeout) != tt.blocked {
					t.Fatalf("Run = %v", err)
				}

				if tt.blocked {
					if time.Since(now) != opts.ShutdownTimeout || len(closed) != 0 {
						t.Fatalf(
							"blocked build returned after %s, ran %d close hooks",
							time.Since(now),
							len(closed),
						)
					}
				} else if len(closed) != 2 || <-closed != "second" || <-closed != "first" {
					t.Fatal("canceled startup did not roll back in reverse order")
				}
			})
		})
	}
}

func buildTestService(name string, closed chan<- string) *serve.Service {
	return &serve.Service{
		Handler:    http.NotFoundHandler(),
		Background: nil,
		Close: func(context.Context) error {
			closed <- name
			return nil
		},
	}
}

func TestRunDoesNotResumeRollbackAfterDeadline(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		const budget = time.Second

		building := make(chan struct{})
		closing := make(chan struct{})
		closed := make(chan string, 1)
		release := make(chan struct{})

		first := serve.Definition{
			Name:     "first",
			Patterns: []string{"/first"},
			Build: func(context.Context, *slog.Logger) (*serve.Service, error) {
				return buildTestService("first", closed), nil
			},
		}
		second := serve.Definition{
			Name:     "second",
			Patterns: []string{"/second"},
			Build: func(ctx context.Context, _ *slog.Logger) (*serve.Service, error) {
				close(building)
				<-ctx.Done()
				// Consume part of the same budget the rollback will use.
				time.Sleep(budget / 2)

				return &serve.Service{
					Handler:    http.NotFoundHandler(),
					Background: nil,
					Close: func(context.Context) error {
						close(closing)
						<-release

						return nil
					},
				}, nil
			},
		}

		done := make(chan error, 1)
		go func() {
			opts := serve.Options{
				Logger:          slog.New(slog.DiscardHandler),
				ShutdownTimeout: budget,
			}
			done <- serve.Run(ctx, &http.Server{Addr: "127.0.0.1:0"}, opts,
				first,
				second,
			)
		}()

		<-building

		start := time.Now()

		cancel()
		<-closing

		err := <-done

		close(release)
		synctest.Wait()

		if !errors.Is(err, serve.ErrShutdownTimeout) || !errors.Is(err, context.Canceled) {
			t.Fatalf("Run = %v; want shutdown timeout and startup cancellation", err)
		}

		if elapsed := time.Since(start); elapsed != budget {
			t.Fatalf("canceled build and rollback took %s, want one %s budget", elapsed, budget)
		}

		if len(closed) != 0 {
			t.Fatal("rollback started another Close after the blocked hook was released")
		}
	})
}
