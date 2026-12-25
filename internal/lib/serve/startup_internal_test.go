package serve

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRunRejectsInvalidConfigurationBeforeBuilding(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, want string
		change     func(*Options, *[]Definition)
	}{
		{"no logger", "logger is required", func(opts *Options, _ *[]Definition) { opts.Logger = nil }},
		{"no budget", "shutdown timeout", func(opts *Options, _ *[]Definition) { opts.ShutdownTimeout = 0 }},
		{"reserve consumes the shutdown budget", "cleanup reserve", func(opts *Options, _ *[]Definition) {
			opts.CleanupReserve = opts.ShutdownTimeout
		}},
		{"no routes", "at least one HTTP pattern", func(_ *Options, defs *[]Definition) { *defs = nil }},
		{"no name", "service name is required", func(_ *Options, defs *[]Definition) { (*defs)[0].Name = "" }},
		{"duplicate name", "duplicate service name", func(_ *Options, defs *[]Definition) {
			second := (*defs)[0]
			second.Patterns = []string{"/other"}
			*defs = append(*defs, second)
		}},
		{"no builder", "build function", func(_ *Options, defs *[]Definition) { (*defs)[0].Build = nil }},
		{"no patterns", "at least one HTTP pattern", func(_ *Options, defs *[]Definition) { (*defs)[0].Patterns = nil }},
		{"empty pattern", "registering test", func(_ *Options, defs *[]Definition) { (*defs)[0].Patterns = []string{""} }},
		{"malformed pattern", "registering test", func(_ *Options, defs *[]Definition) { (*defs)[0].Patterns = []string{"/{"} }},
		{"conflicting route", "registering other", func(_ *Options, defs *[]Definition) {
			second := (*defs)[0]
			second.Name = "other"
			*defs = append(*defs, second)
		}},
		{"negative read timeout", "read and write timeouts", func(_ *Options, defs *[]Definition) {
			(*defs)[0].Timeouts = &RequestTimeouts{Read: -time.Second}
		}},
		{"negative write timeout", "read and write timeouts", func(_ *Options, defs *[]Definition) {
			(*defs)[0].Timeouts = &RequestTimeouts{Write: -time.Second}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			opts := Options{Logger: slog.New(slog.DiscardHandler), ShutdownTimeout: time.Second}
			defs := []Definition{{
				Name:     "test",
				Patterns: []string{"/"},
				Build: func(context.Context, *slog.Logger) (*Service, error) {
					t.Error("built a service before rejecting the configuration")

					return nil, errInvalidServer
				},
			}}
			tt.change(&opts, &defs)

			err := Run(t.Context(), &http.Server{}, opts, defs...)
			if !errors.Is(err, errInvalidServer) || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Run = %v, want configuration error mentioning %q", err, tt.want)
			}
		})
	}
}

func TestDeadlineReportCanRaceBuild(t *testing.T) {
	t.Parallel()

	def := testDefinition("test", http.NotFoundHandler())

	_, services, err := prepareRoutes([]Definition{def}, t.Context().Done())
	if err != nil {
		t.Fatal(err)
	}

	// Under -race, guard against allocating cleanupDone after publishing build progress.
	progress := shutdownProgress{stage: "build", services: services}
	logger := slog.New(slog.DiscardHandler)

	var wg sync.WaitGroup

	wg.Go(func() {
		progress.logDeadline(Options{Logger: logger})
	})

	err = buildService(t.Context(), def, &services[0], logger)

	wg.Wait()

	if err != nil {
		t.Fatal(err)
	}
}

func TestRunRollsBackHandlerAndPatternMismatch(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		patterns []string
		handler  http.Handler
	}{
		{"patterns without a handler", []string{"/service"}, nil},
		{"handler without patterns", nil, http.NotFoundHandler()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var closes int

			bad := serviceWithHooks("service", tc.handler, nil, func(context.Context) error {
				closes++

				return nil
			})
			bad.Patterns = tc.patterns
			healthy := testDefinition("healthy", http.NotFoundHandler())
			opts := Options{Logger: slog.New(slog.DiscardHandler), ShutdownTimeout: time.Second}

			err := Run(
				t.Context(),
				&http.Server{Addr: "invalid-listener-address"},
				opts,
				healthy,
				bad,
			)
			if !errors.Is(err, errInvalidServer) || closes != 1 {
				t.Fatalf(
					"Run = %v, Close calls = %d; want configuration error and one Close",
					err,
					closes,
				)
			}
		})
	}
}

func TestRunJoinsWorkerWhenCanceledAfterBinding(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	workerDone := make(chan struct{})
	closed := make(chan struct{})

	var logs bytes.Buffer

	logger := slog.New(startupLog{
		Handler: slog.NewTextHandler(&logs, nil), bound: make(chan string, 1), onStart: cancel,
	})
	def := serviceWithHooks("test", http.NotFoundHandler(), func(ctx context.Context) error {
		<-ctx.Done()
		close(workerDone)

		return ctx.Err()
	}, func(context.Context) error {
		select {
		case <-workerDone:
		default:
			t.Error("service closed before its worker stopped")
		}

		close(closed)

		return nil
	})

	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, &http.Server{Addr: "127.0.0.1:0"},
			Options{Logger: logger, ShutdownTimeout: time.Second}, def)
	}()

	if err := waitTest(t, done, "Run to return"); err != nil {
		t.Fatal(err)
	}

	waitTest(t, closed, "Close to run")

	if !strings.Contains(logs.String(), `level=INFO msg="server stopped"`) {
		t.Errorf("missing clean stop in log: %s", logs.String())
	}
}
