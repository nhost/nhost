package serve

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"unicode"
)

var (
	errLoggerRequired   = errors.New("serve: logger is required")
	errShutdownTimeout  = errors.New("serve: shutdown timeout must be positive")
	errNoDefinitions    = errors.New("serve: at least one definition is required")
	errNameRequired     = errors.New("serve: definition name is required")
	errDuplicateName    = errors.New("serve: duplicate service name")
	errBuildRequired    = errors.New("serve: build function is required")
	errNilService       = errors.New("build returned a nil service")
	errNoHandler        = errors.New("serve: at least one handler is required")
	errMountNoHandler   = errors.New("mount path requires a handler")
	errInvalidMount     = errors.New("invalid mount path")
	errMountRequired    = errors.New("explicit mount path required with multiple handlers")
	errOverlappingMount = errors.New("duplicate or overlapping mount path")
)

type builtService struct {
	name      string
	mountPath string
	service   *Service
	worker    <-chan error
}

// Run builds the definitions in order, binds the public listener and starts the
// services. Caller cancellation or an HTTP or worker exit starts shutdown. Run
// drains HTTP before cancelling workers and closes eligible services in reverse
// build order, using one deadline. Startup failures roll back successful builds.
func Run(ctx context.Context, opts Options, definitions ...Definition) error {
	if err := validate(opts, definitions); err != nil {
		return err
	}

	services, err := buildAll(ctx, opts, definitions)
	if err != nil {
		return rollback(ctx, opts, services, err)
	}

	server, listener, err := bind(ctx, opts, services)
	if err != nil {
		return rollback(ctx, opts, services, err)
	}

	return runHTTP(ctx, opts, services, server, listener)
}

func validate(opts Options, definitions []Definition) error {
	switch {
	case opts.Logger == nil:
		return errLoggerRequired
	case opts.ShutdownTimeout <= 0:
		return errShutdownTimeout
	case len(definitions) == 0:
		return errNoDefinitions
	}

	names := make(map[string]bool, len(definitions))
	for _, definition := range definitions {
		switch {
		case definition.Name == "":
			return errNameRequired
		case names[definition.Name]:
			return fmt.Errorf("%w: %s", errDuplicateName, definition.Name)
		case definition.Build == nil:
			return fmt.Errorf("%s: %w", definition.Name, errBuildRequired)
		}

		names[definition.Name] = true
	}

	return nil
}

func buildAll(ctx context.Context, opts Options, definitions []Definition) ([]builtService, error) {
	services := make([]builtService, 0, len(definitions))
	for _, definition := range definitions {
		if err := ctx.Err(); err != nil {
			return services, fmt.Errorf("before building %s: %w", definition.Name, err)
		}

		service, err := definition.Build(ctx, opts.Logger)
		if err == nil && service == nil {
			err = errNilService
		}

		if err != nil {
			return services, fmt.Errorf("building %s: %w", definition.Name, err)
		}

		services = append(
			services,
			builtService{
				name:      definition.Name,
				mountPath: definition.MountPath,
				service:   service,
				worker:    nil,
			},
		)
	}

	return services, nil
}

func assembleHandler(services []builtService) (http.Handler, error) {
	var handlers []builtService
	for _, built := range services {
		mount := built.mountPath
		if built.service.Handler == nil {
			if mount != "" {
				return nil, fmt.Errorf("%s: %w %q", built.name, errMountNoHandler, mount)
			}

			continue
		}

		if mount != "" && !validMount(mount) {
			return nil, fmt.Errorf("%s: %w %q", built.name, errInvalidMount, mount)
		}

		handlers = append(handlers, built)
	}

	switch {
	case len(handlers) == 0:
		return nil, errNoHandler
	case len(handlers) == 1 && handlers[0].mountPath == "":
		return handlers[0].service.Handler, nil
	}

	mux := http.NewServeMux()
	for i, built := range handlers {
		mount := built.mountPath
		if mount == "" {
			return nil, fmt.Errorf("%s: %w (got %q)", built.name, errMountRequired, mount)
		}

		for _, other := range handlers[:i] {
			if mount == other.mountPath || strings.HasPrefix(mount, other.mountPath+"/") ||
				strings.HasPrefix(other.mountPath, mount+"/") {
				return nil, fmt.Errorf("%s: %w %q conflicts with %s at %q",
					built.name, errOverlappingMount, mount, other.name, other.mountPath)
			}
		}

		// ServeMux unescapes pattern segments. Escape literal mount paths first
		// so distinct URL.Path prefixes remain distinct patterns.
		pattern := (&url.URL{Path: mount}).EscapedPath() //nolint:exhaustruct // Only Path is used.
		handler := mountedHandler(mount, built.service.Handler)
		mux.Handle(pattern, handler)
		mux.Handle(pattern+"/", handler)
	}

	return mux, nil
}

func validMount(mount string) bool {
	return strings.HasPrefix(mount, "/") && mount != "/" && mount == path.Clean(mount) &&
		!strings.ContainsAny(mount, "{}") && strings.IndexFunc(mount, unicode.IsSpace) < 0
}

func mountedHandler(mount string, handler http.Handler) http.Handler {
	return http.StripPrefix(mount, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "" {
			// StripPrefix copies the request and URL before passing them here.
			r.URL.Path = "/"
		}

		handler.ServeHTTP(w, r)
	}))
}

func bind(
	ctx context.Context,
	opts Options,
	services []builtService,
) (*http.Server, net.Listener, error) {
	handler, err := assembleHandler(services)
	if err != nil {
		return nil, nil, err
	}

	addr := opts.Addr
	if addr == "" {
		addr = ":http"
	}

	var config net.ListenConfig

	listener, err := config.Listen(ctx, "tcp", addr)
	if err != nil {
		return nil, nil, fmt.Errorf("binding HTTP listener: %w", err)
	}

	if err := ctx.Err(); err != nil {
		closeErr := listener.Close()
		if closeErr != nil {
			closeErr = fmt.Errorf("closing unused HTTP listener: %w", closeErr)
		}

		return nil, nil, errors.Join(fmt.Errorf("before serving HTTP: %w", err), closeErr)
	}

	return &http.Server{ //nolint:exhaustruct // only listener settings are configurable.
		Addr:              opts.Addr,
		Handler:           handler,
		ReadTimeout:       opts.ReadTimeout,
		WriteTimeout:      opts.WriteTimeout,
		IdleTimeout:       opts.IdleTimeout,
		ReadHeaderTimeout: opts.ReadHeaderTimeout,
	}, listener, nil
}

func runHTTP(
	ctx context.Context,
	opts Options,
	services []builtService,
	server *http.Server,
	listener net.Listener,
) error {
	workerCtx, cancelWorkers := context.WithCancel(context.WithoutCancel(ctx))
	stopped := make(chan struct{}, 1)

	serveResult := make(chan error, 1)
	go func() {
		opts.Logger.InfoContext(ctx, "starting server", "address", server.Addr)

		err := server.Serve(listener)

		var unexpected error
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			unexpected = fmt.Errorf("serving HTTP: %w", err)
		}

		serveResult <- unexpected

		notifyStop(stopped)

		if err != nil {
			opts.Logger.WarnContext(ctx, err.Error())
		}
	}()

	for i := range services {
		if work := services[i].service.Background; work != nil {
			services[i].worker = startWorker(workerCtx, services[i].name, work, stopped)
		}
	}

	select {
	case <-ctx.Done():
	case <-stopped:
	}

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), opts.ShutdownTimeout)
	defer cancel()

	opts.Logger.WarnContext(ctx, "shutting down server")

	drainErr := server.Shutdown(shutdownCtx)
	if drainErr != nil {
		drainErr = fmt.Errorf("failed to shutdown server: %w", drainErr)
	}

	cancelWorkers()

	late, workerErr := waitWorkers(shutdownCtx, services)
	closeErr := closeServices(shutdownCtx, services)

	for _, built := range late {
		//nolint:gosec,contextcheck // Late cleanup deliberately has no parent context.
		go closeLate(opts, built)
	}

	_, serveErr := await(shutdownCtx, serveResult)

	return errors.Join(drainErr, serveErr, workerErr, closeErr)
}

func startWorker(
	ctx context.Context, name string, work func(context.Context) error, stopped chan<- struct{},
) <-chan error {
	result := make(chan error, 1)
	go func() {
		err := work(ctx)
		cancelErr := ctx.Err()

		switch {
		case cancelErr != nil && onlyCancellation(err, cancelErr):
			err = nil
		case err != nil:
			err = fmt.Errorf("running background for %s: %w", name, err)
		}

		result <- err

		notifyStop(stopped)
	}()

	return result
}

// onlyCancellation checks every leaf: errors.Is on the whole tree can match
// cancellation even when another branch reports a failure.
func onlyCancellation(err, cancelErr error) bool {
	switch wrapped := err.(type) { //nolint:errorlint // errors.As can skip siblings by matching a descendant.
	case interface{ Unwrap() error }:
		if child := wrapped.Unwrap(); child != nil {
			return onlyCancellation(child, cancelErr)
		}
	case interface{ Unwrap() []error }:
		children := wrapped.Unwrap()
		if len(children) == 0 {
			break
		}

		for _, child := range children {
			if !onlyCancellation(child, cancelErr) {
				return false
			}
		}

		return true
	}

	return errors.Is(err, cancelErr)
}

func notifyStop(stopped chan<- struct{}) {
	select {
	case stopped <- struct{}{}:
	default:
	}
}

// await prefers published results even when the deadline is already expired.
func await(ctx context.Context, result <-chan error) (bool, error) {
	select {
	case err := <-result:
		return true, err
	case <-ctx.Done():
		select {
		case err := <-result:
			return true, err
		default:
			return false, nil
		}
	}
}

func waitWorkers(ctx context.Context, services []builtService) ([]builtService, error) {
	var (
		errs []error
		late []builtService
	)
	for i, built := range services {
		if built.worker == nil {
			continue
		}

		done, err := await(ctx, built.worker)
		if !done {
			late = append(late, built)
			errs = append(
				errs,
				fmt.Errorf("waiting for background for %s: %w", built.name, ctx.Err()),
			)

			continue
		}

		services[i].worker = nil

		errs = append(errs, err)
	}

	return late, errors.Join(errs...)
}

func rollback(ctx context.Context, opts Options, services []builtService, cause error) error {
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), opts.ShutdownTimeout)
	defer cancel()

	return errors.Join(cause, closeServices(shutdownCtx, services))
}

func closeServices(ctx context.Context, services []builtService) error {
	var errs []error
	for _, built := range slices.Backward(services) {
		if built.worker != nil || built.service.Close == nil {
			continue
		}

		err := runClose(ctx, built.service.Close)
		if err != nil {
			errs = append(errs, fmt.Errorf("closing %s: %w", built.name, err))
		}
	}

	return errors.Join(errs...)
}

func runClose(ctx context.Context, hook func(context.Context) error) error {
	expired := ctx.Err()
	result := make(chan error, 1)

	started := make(chan struct{})
	go func() {
		close(started)

		result <- hook(ctx)
	}()

	<-started // Start even expired hooks in reverse order; their work may overlap.

	if expired != nil {
		return fmt.Errorf("shutdown budget exhausted: %w", expired)
	}

	if done, err := await(ctx, result); done {
		return err
	}

	return fmt.Errorf("shutdown budget exhausted: %w", ctx.Err())
}

func closeLate(opts Options, built builtService) {
	if err := <-built.worker; err != nil {
		opts.Logger.Error(
			"background exited after shutdown deadline",
			"service",
			built.name,
			"error",
			err,
		)
	}

	if built.service.Close == nil {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), opts.ShutdownTimeout)
	defer cancel()

	if err := built.service.Close(ctx); err != nil {
		opts.Logger.ErrorContext(ctx, "late close failed", "service", built.name, "error", err)
	}
}
