package serve

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
)

var (
	errInvalidServer = errors.New("serve: invalid server configuration")
	errRollbackPanic = errors.New("startup rollback panicked")
)

func validateServer(server *http.Server, opts Options) error {
	switch {
	case server == nil:
		return fmt.Errorf("%w: server is required", errInvalidServer)
	case opts.Logger == nil:
		return fmt.Errorf("%w: logger is required", errInvalidServer)
	case opts.ShutdownTimeout <= 0:
		return fmt.Errorf("%w: shutdown timeout must be positive", errInvalidServer)
	case opts.CleanupReserve < 0 || opts.CleanupReserve >= opts.ShutdownTimeout:
		return fmt.Errorf(
			"%w: cleanup reserve must fit inside the shutdown budget",
			errInvalidServer,
		)
	}

	return nil
}

func prepareRoutes(
	definitions []Definition,
	stopping <-chan struct{},
) (*http.ServeMux, []runningService, error) {
	mux := http.NewServeMux()
	// The mux keeps each service's address, including its request lock.
	services := make([]runningService, len(definitions))
	names := make(map[string]bool, len(definitions))
	hasRoutes := false

	for i, def := range definitions {
		if err := validateDefinition(def); err != nil {
			return nil, nil, err
		}

		if names[def.Name] {
			return nil, nil, fmt.Errorf("%w: duplicate service name %q", errInvalidServer, def.Name)
		}

		service := &services[i]
		service.name = def.Name
		service.stopping = stopping
		// Deadline reporting can inspect this entry while Build is still running.
		service.cleanupDone = make(chan struct{})

		if err := registerService(mux, def.Patterns, service); err != nil {
			return nil, nil, err
		}

		names[def.Name] = true
		hasRoutes = hasRoutes || len(def.Patterns) > 0
	}

	if !hasRoutes {
		return nil, nil, fmt.Errorf("%w: at least one HTTP pattern is required", errInvalidServer)
	}

	return mux, services, nil
}

func validateDefinition(def Definition) error {
	switch {
	case def.Name == "":
		return fmt.Errorf("%w: service name is required", errInvalidServer)
	case def.Build == nil:
		return fmt.Errorf("%w: build function for %s is required", errInvalidServer, def.Name)
	}

	if t := def.Timeouts; t != nil && (t.Read < 0 || t.Write < 0) {
		return fmt.Errorf(
			"%w: %s read and write timeouts must not be negative", errInvalidServer, def.Name,
		)
	}

	return nil
}

// Let ServeMux check its own pattern syntax and conflicts before any Build runs.
func registerService(mux *http.ServeMux, patterns []string, service *runningService) (err error) {
	defer func() {
		if value := recover(); value != nil {
			err = fmt.Errorf("%w: registering %s: %v", errInvalidServer, service.name, value)
		}
	}()

	for _, pattern := range patterns {
		mux.Handle(pattern, service)
	}

	return nil
}

func configureServiceHandler(
	service *runningService,
	def Definition,
	native, defaults RequestTimeouts,
	logger *slog.Logger,
) error {
	if (service.Handler != nil) != (len(def.Patterns) > 0) {
		return fmt.Errorf(
			"%w: %s must provide a handler and HTTP patterns together",
			errInvalidServer,
			def.Name,
		)
	}

	if service.Handler != nil {
		service.logger = logger.With("service", def.Name)
		service.Handler = requestHandler(
			service.Handler,
			native,
			*cmp.Or(def.Timeouts, &defaults),
			service.logger,
			abandonedBodyWindow,
		)
	}

	return nil
}

func buildService(
	ctx context.Context,
	def Definition,
	service *runningService,
	logger *slog.Logger,
) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("before building %s: %w", def.Name, err)
	}

	defer func() {
		if value := recover(); value != nil {
			// A stuck rollback may reach the command's fatal deadline first.
			logger.ErrorContext(ctx, "service build panicked", "service", def.Name, "panic", value)
			panic(value)
		}
	}()

	hooks, err := def.Build(ctx, logger)
	if err != nil {
		return fmt.Errorf("building %s: %w", def.Name, err)
	}

	if hooks == nil {
		return fmt.Errorf("%w: %s built without a service", errInvalidServer, def.Name)
	}

	service.Service = *hooks

	return nil
}

func bindListener(ctx context.Context, address string) (net.Listener, error) {
	// Use the startup context for binding and address resolution.
	var config net.ListenConfig

	listener, err := config.Listen(ctx, "tcp", cmp.Or(address, ":http"))
	if err != nil {
		return nil, fmt.Errorf("binding HTTP listener: %w", err)
	}

	if cause := context.Cause(ctx); cause != nil {
		return nil, errors.Join(fmt.Errorf("before serving HTTP: %w", cause), listener.Close())
	}

	return listener, nil
}

func rollbackServices(
	ctx context.Context, services []runningService, logger *slog.Logger, cause error,
) error {
	go func() {
		for i := len(services) - 1; i >= 0; i-- {
			if budgetExpired(ctx) {
				return
			}

			service := &services[i]
			service.completeCleanup(rollbackService(ctx, service))
		}
	}()

	err := awaitServiceCleanup(ctx, services, nil)

	if cause == nil && err != nil {
		logger.Error("rolling back services after interrupted startup", "error", err)
	}

	return errors.Join(cause, err)
}

// Recover here so rollback can continue without replacing a build panic.
func rollbackService(ctx context.Context, service *runningService) (err error) {
	defer func() {
		if value := recover(); value != nil {
			err = fmt.Errorf("closing %s: %w: %v", service.name, errRollbackPanic, value)
		}
	}()

	return service.close(ctx)
}
