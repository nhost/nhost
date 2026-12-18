package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	_ "net/http/pprof" //nolint:gosec // Served only on the optional --pprof-bind listener.
	"time"

	"github.com/cshum/vipsgen/vips"
	serveutil "github.com/nhost/nhost/internal/lib/serve"
)

const readHeaderTimeout = 5 * time.Second

// withProfiling adds the optional diagnostics listener at addr to definition.
func withProfiling(definition serveutil.Definition, addr string) serveutil.Definition {
	return withDiagnostics(definition, func(ctx context.Context) (net.Listener, error) {
		var config net.ListenConfig

		listener, err := config.Listen(ctx, "tcp", addr)
		if err != nil {
			return nil, fmt.Errorf("binding diagnostics listener: %w", err)
		}

		return listener, nil
	})
}

// withDiagnostics starts a diagnostics listener after a successful build. A
// listen failure is logged and the service still starts. The listener is shut
// down in Close, before any close hook the service already had, so it is
// released both on startup rollback and on normal shutdown within the
// runner's budget.
func withDiagnostics(
	definition serveutil.Definition, listen func(context.Context) (net.Listener, error),
) serveutil.Definition {
	build := definition.Build
	definition.Build = func(ctx context.Context, logger *slog.Logger) (*serveutil.Service, error) {
		service, err := build(ctx, logger)
		if err != nil {
			return nil, fmt.Errorf("building profiled service: %w", err)
		}

		listener, err := listen(ctx)
		if err != nil {
			logger.ErrorContext(ctx, "pprof server failed", "error", err)

			return service, nil
		}

		closeProfile := serveDiagnostics(ctx, listener, logger)
		closeService := service.Close
		service.Close = func(ctx context.Context) error {
			profileErr := closeProfile(ctx)
			if closeService == nil {
				return profileErr
			}

			return errors.Join(profileErr, closeService(ctx))
		}

		return service, nil
	}

	return definition
}

func serveDiagnostics(
	ctx context.Context, listener net.Listener, logger *slog.Logger,
) func(context.Context) error {
	profile := &http.Server{ //nolint:exhaustruct // Only diagnostics listener settings are needed.
		// The runner keeps the Build context live until shutdown or startup rollback
		// begins. Timed pprof handlers should stop then, not drain like public requests.
		BaseContext:       func(net.Listener) context.Context { return ctx },
		Addr:              listener.Addr().String(),
		Handler:           newProfilingMux(logger),
		ReadHeaderTimeout: readHeaderTimeout,
	}

	done := make(chan struct{})
	go func() {
		defer close(done)

		if err := profile.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.ErrorContext(ctx, "pprof server failed", "error", err)
		}
	}()

	logger.InfoContext(ctx, "starting pprof server", "bind", listener.Addr().String())

	return func(ctx context.Context) error {
		if err := profile.Shutdown(ctx); err != nil {
			return fmt.Errorf("shutting down pprof server: %w", err)
		}

		// If rollback raced Serve, wait for Serve to observe the shutdown and
		// close the listener it was given before it registered with the server.
		select {
		case <-done:
			return nil
		case <-ctx.Done():
			return fmt.Errorf("waiting for pprof listener to close: %w", ctx.Err())
		}
	}
}

// newProfilingMux serves the diagnostics routes. Importing net/http/pprof
// registers the standard pprof handlers on http.DefaultServeMux; only that
// subtree is delegated, so other routes on the default mux are not exposed
// here. /debug/vips exists only on this private mux.
func newProfilingMux(logger *slog.Logger) *http.ServeMux {
	mux := http.NewServeMux()
	mux.Handle("/debug/pprof/", http.DefaultServeMux)
	mux.HandleFunc("/debug/vips", func(w http.ResponseWriter, req *http.Request) {
		var stats vips.MemoryStats
		vips.ReadVipsMemStats(&stats)

		w.Header().Set("Content-Type", "application/json")

		if err := json.NewEncoder(w).Encode(stats); err != nil {
			logger.ErrorContext(req.Context(), "writing vips memory stats", "error", err)
		}
	})

	return mux
}
