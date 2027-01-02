// Package serve runs one HTTP server and manages its services' lifecycle.
package serve

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"
	"time"
)

// Options configures logging, routing and shutdown. CleanupReserve is time within
// the shutdown budget reserved for cleanup after active connections are closed.
// Commands set Expire to exit when the budget expires, including during a blocked Build.
type Options struct {
	Logger          *slog.Logger
	ShutdownTimeout time.Duration
	CleanupReserve  time.Duration
	Expire          func()

	// BeforeRouting, if set, may change a request in place before the mux
	// selects a service. It does not run for OPTIONS *.
	BeforeRouting func(*http.Request) `exhaustruct:"optional"`
}

// Run builds the services, binds one listener, and serves until cancellation.
// It owns the server's handler and request context. Build hooks receive a
// startup context and are responsible for cleaning up their own failed build.
func Run(
	ctx context.Context,
	server *http.Server,
	opts Options,
	definitions ...Definition,
) (err error) {
	if err := validateServer(server, opts); err != nil {
		return err
	}

	stopping, stop := context.WithCancelCause(ctx)
	defer stop(nil)

	mux, services, err := prepareRoutes(definitions, stopping.Done())
	if err != nil {
		return err
	}

	var progress atomic.Pointer[shutdownProgress]

	budget, finish := shutdownBudget(stopping, opts.ShutdownTimeout, func() {
		progress.Load().logDeadline(opts)
	}, opts.Expire)
	defer finish()

	var listener net.Listener

	built := 0
	native, defaults := prepareServerTimeouts(server)

	defer func() { //nolint:contextcheck // Rollback uses the shared stop budget.
		if listener == nil && built > 0 {
			progress.Store(&shutdownProgress{stage: "rollback", services: services[:built]})
			stop(err)
			err = rollbackServices(budget(), services[:built], opts.Logger, err)
		}
	}()

	for i, def := range definitions {
		service := &services[i]
		progress.Store(&shutdownProgress{stage: "build", services: services[i : i+1]})

		err := buildService(stopping, def, service, opts.Logger)

		progress.Store(nil)

		if err != nil {
			return err
		}

		built++

		if err := configureServiceHandler(service, def, native, defaults, opts.Logger); err != nil {
			return err
		}
	}

	listener, err = bindListener(stopping, server.Addr)
	if err != nil {
		return err
	}

	progress.Store(&shutdownProgress{stage: "drain", services: services})
	installHTTP(server, mux, native, opts)

	return serveHTTP(stopping, stop, budget, server, listener, services, opts)
}

func serveHTTP(
	stopping context.Context,
	stop context.CancelCauseFunc,
	budget func() context.Context,
	server *http.Server,
	listener net.Listener,
	services []runningService,
	opts Options,
) error {
	lifetime, cancelLifetime := context.WithCancel(context.WithoutCancel(stopping))
	defer cancelLifetime()

	requests, cancelRequests := context.WithCancel(lifetime)

	requestContext := context.WithValue(requests, shutdownKey{}, stopping)
	server.BaseContext = func(net.Listener) context.Context { return requestContext }

	for i := range services {
		services[i].startBackground(lifetime, stop)
	}

	opts.Logger.Info("starting server", "address", listener.Addr().String())

	drained := make(chan error, 1)
	//nolint:contextcheck // The shutdown budget starts when the startup context is canceled.
	context.AfterFunc(stopping, func() {
		opts.Logger.Info("draining server")

		drained <- shutdown(budget(), server, cancelRequests, services, opts)
	})

	err := server.Serve(listener)
	switch {
	case errors.Is(err, http.ErrServerClosed):
		err = nil
	case err != nil:
		err = fmt.Errorf("serving HTTP: %w", err)
	}

	stop(err)

	err = errors.Join(<-drained, err)

	cause := context.Cause(stopping)
	if !isOnlyCancellation(cause, context.Canceled) && !errors.Is(err, cause) {
		return errors.Join(cause, err)
	}

	if err == nil {
		opts.Logger.Info("server stopped")
	}

	return err
}
