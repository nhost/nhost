package serve

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"
	"unicode"
)

var (
	errLoggerRequired   = errors.New("serve: logger is required")
	errShutdownTimeout  = errors.New("serve: shutdown timeout must be positive")
	errNoDefinitions    = errors.New("serve: at least one definition is required")
	errNameRequired     = errors.New("serve: definition name is required")
	errDuplicateName    = errors.New("serve: duplicate service name")
	errBuildRequired    = errors.New("serve: build function is required")
	errNegativeTimeout  = errors.New("must not be negative")
	errNilService       = errors.New("build returned a nil service")
	errNoHandler        = errors.New("serve: at least one handler is required")
	errMountNoHandler   = errors.New("mount path requires a handler")
	errInvalidMount     = errors.New("invalid mount path")
	errMountRequired    = errors.New("explicit mount path required with multiple handlers")
	errOverlappingMount = errors.New("duplicate or overlapping mount path")
)

// mountedFallbackTimeout is the native http.Server ReadTimeout and
// WriteTimeout of the mounted server. It bounds every request until a matched service replaces it at
// dispatch: requests net/http answers before routing, such as OPTIONS *, and
// the mux's own 404s and path-cleaning redirects. Without it net/http could
// wait indefinitely to discard an unfinished request body before responding.
const mountedFallbackTimeout = 10 * time.Second

// disabledTimeout tells net/http not to apply a header or idle timeout. A zero
// field would inherit ReadTimeout instead.
const disabledTimeout time.Duration = -1

// serverTimeouts are the native http.Server timeouts for the public listener.
type serverTimeouts struct {
	read, write, readHeader, idle time.Duration
}

type builtService struct {
	name      string
	mountPath string
	timeouts  RequestTimeouts
	service   *Service
	worker    <-chan error
}

// Run builds the definitions in order, binds the public listener and starts the
// services. Caller cancellation or an HTTP or worker exit starts shutdown. Run
// drains HTTP before cancelling workers and closes eligible services in reverse
// build order, using one deadline. Startup failures roll back successful builds.
// If Build panics, Run rolls back earlier successful builds within the shutdown
// budget, then propagates the original panic.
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
	for i, definition := range definitions {
		switch {
		case definition.Name == "":
			return errNameRequired
		case names[definition.Name]:
			return fmt.Errorf("%w: %s", errDuplicateName, definition.Name)
		case definition.Build == nil:
			return fmt.Errorf("%s: %w", definition.Name, errBuildRequired)
		case definition.Timeouts.Read < 0:
			return fmt.Errorf("%s: Read timeout %w", definition.Name, errNegativeTimeout)
		case definition.Timeouts.Write < 0:
			return fmt.Errorf("%s: Write timeout %w", definition.Name, errNegativeTimeout)
		}

		if err := validateMountPath(definition, definitions[:i]); err != nil {
			return err
		}

		names[definition.Name] = true
	}

	return nil
}

// validateMountPath checks an explicit mount path against the static rules
// before any service is built: it must be a valid mount and must not equal or
// overlap an earlier explicit mount. Rules that depend on what a build
// returns, such as a mount without a handler, are checked after building.
func validateMountPath(definition Definition, earlier []Definition) error {
	mount := definition.MountPath
	if mount == "" {
		return nil
	}

	if !validMount(mount) {
		return fmt.Errorf("%s: %w %q", definition.Name, errInvalidMount, mount)
	}

	for _, other := range earlier {
		if other.MountPath != "" && mountsOverlap(mount, other.MountPath) {
			return fmt.Errorf("%s: %w %q conflicts with %s at %q",
				definition.Name, errOverlappingMount, mount, other.Name, other.MountPath)
		}
	}

	return nil
}

func mountsOverlap(a, b string) bool {
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

func buildAll(ctx context.Context, opts Options, definitions []Definition) ([]builtService, error) {
	services := make([]builtService, 0, len(definitions))
	for _, definition := range definitions {
		if err := ctx.Err(); err != nil {
			return services, fmt.Errorf("before building %s: %w", definition.Name, err)
		}

		service, err := buildWithRollback(ctx, opts, definition, services)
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
				timeouts:  definition.Timeouts,
				service:   service,
				worker:    nil,
			},
		)
	}

	return services, nil
}

// buildWithRollback catches panics only from Build, before the new service
// belongs to the runner.
func buildWithRollback(
	ctx context.Context, opts Options, definition Definition, earlier []builtService,
) (*Service, error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			opts.Logger.ErrorContext(
				ctx,
				"build panicked; rolling back earlier services",
				"service",
				definition.Name,
				"panic",
				fmt.Sprint(recovered),
			)

			if err := rollback(
				ctx,
				opts,
				withClosePanicRecovery(earlier, opts.Logger),
				nil,
			); err != nil {
				opts.Logger.ErrorContext(
					ctx,
					"rolling back after build panic",
					"service",
					definition.Name,
					"error",
					err,
				)
			}

			panic(recovered)
		}
	}()

	return definition.Build(ctx, opts.Logger)
}

// withClosePanicRecovery wraps hooks only for Build-panic rollback without
// changing the Service values returned by their builders.
func withClosePanicRecovery(services []builtService, logger *slog.Logger) []builtService {
	wrapped := slices.Clone(services)
	for i, built := range services {
		service := *built.service
		if hook := service.Close; hook != nil {
			service.Close = func(ctx context.Context) error {
				defer func() {
					if recovered := recover(); recovered != nil {
						// Log here even if the shared deadline has stopped the runner waiting.
						logger.ErrorContext(ctx, "close panicked during build rollback",
							"service", built.name, "panic", fmt.Sprint(recovered))
					}
				}()

				return hook(ctx)
			}
			wrapped[i].service = &service
		}
	}

	return wrapped
}

func assembleHandler(
	services []builtService, opts Options, fallback time.Duration,
) (http.Handler, serverTimeouts, error) {
	var handlers []builtService
	for _, built := range services {
		mount := built.mountPath
		if built.service.Handler == nil {
			if mount != "" {
				return nil, serverTimeouts{}, fmt.Errorf(
					"%s: %w %q",
					built.name,
					errMountNoHandler,
					mount,
				)
			}

			continue
		}

		handlers = append(handlers, built)
	}

	switch {
	case len(handlers) == 0:
		return nil, serverTimeouts{}, errNoHandler
	case len(handlers) == 1 && handlers[0].mountPath == "":
		// A lone root handler keeps native net/http timeouts, including the
		// inheritance of zero header and idle timeouts from ReadTimeout.
		return handlers[0].service.Handler, serverTimeouts{
			read:       handlers[0].timeouts.Read,
			write:      handlers[0].timeouts.Write,
			readHeader: opts.ReadHeaderTimeout,
			idle:       opts.IdleTimeout,
		}, nil
	}

	mux, err := mountHandlers(handlers, opts.Logger)
	if err != nil {
		return nil, serverTimeouts{}, err
	}

	// The native fallback bounds everything until a matched service sets its
	// own deadlines. Header and idle options must not inherit the fallback, so
	// a zero option becomes net/http's negative "disabled" value.
	return mux, serverTimeouts{
		read:       fallback,
		write:      fallback,
		readHeader: disabledIfZero(opts.ReadHeaderTimeout),
		idle:       disabledIfZero(opts.IdleTimeout),
	}, nil
}

func disabledIfZero(timeout time.Duration) time.Duration {
	if timeout == 0 {
		return disabledTimeout
	}

	return timeout
}

// newServer assembles the handler and the native timeouts for the listener.
func newServer(
	opts Options, services []builtService, fallback time.Duration,
) (*http.Server, error) {
	handler, timeouts, err := assembleHandler(services, opts, fallback)
	if err != nil {
		return nil, err
	}

	return &http.Server{ //nolint:exhaustruct // only listener settings are configurable.
		Addr:              opts.Addr,
		Handler:           handler,
		ReadTimeout:       timeouts.read,
		WriteTimeout:      timeouts.write,
		IdleTimeout:       timeouts.idle,
		ReadHeaderTimeout: timeouts.readHeader,
	}, nil
}

// mountHandlers registers each mounted service, with its own deadlines, on
// one ServeMux.
func mountHandlers(handlers []builtService, logger *slog.Logger) (*http.ServeMux, error) {
	mux := http.NewServeMux()
	for _, built := range handlers {
		mount := built.mountPath
		if mount == "" {
			return nil, fmt.Errorf(
				"%s: %w (got %q)",
				built.name,
				errMountRequired,
				mount,
			)
		}

		// ServeMux unescapes pattern segments. Escape literal mount paths first
		// so distinct URL.Path prefixes remain distinct patterns.
		pattern := (&url.URL{Path: mount}).EscapedPath() //nolint:exhaustruct // Only Path is used.
		handler := mountedHandler(mount, pattern, withRequestDeadlines(built, logger))
		mux.Handle(pattern, handler)
		mux.Handle(pattern+"/", handler)
	}

	return mux, nil
}

func validMount(mount string) bool {
	return strings.HasPrefix(mount, "/") && mount != "/" && mount == path.Clean(mount) &&
		!strings.ContainsAny(mount, "{}") && strings.IndexFunc(mount, unicode.IsSpace) < 0
}

// withRequestDeadlines applies a mounted service's own limits at dispatch: the
// write deadline always, and the read deadline for requests with a body. It
// always wraps the handler, because a zero limit must clear the mounted
// server's native fallback. If a deadline cannot be set, it logs the error and
// responds 500 without calling the handler.
func withRequestDeadlines(built builtService, logger *slog.Logger) http.Handler {
	handler := built.service.Handler

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := setDeadlines(w, r, built.timeouts); err != nil {
			logger.ErrorContext(
				r.Context(),
				"applying request deadlines",
				"service",
				built.name,
				"error",
				err,
			)
			http.Error(
				w,
				http.StatusText(http.StatusInternalServerError),
				http.StatusInternalServerError,
			)

			return
		}

		handler.ServeHTTP(w, r)
	})
}

// setDeadlines returns the first failure, wrapped with the operation that
// failed. A zero limit clears the deadline.
func setDeadlines(w http.ResponseWriter, r *http.Request, limits RequestTimeouts) error {
	now := time.Now()
	controller := http.NewResponseController(w)

	if err := controller.SetWriteDeadline(deadlineAfter(now, limits.Write)); err != nil {
		return fmt.Errorf("setting write deadline: %w", err)
	}

	// A bodyless request has a background read to detect disconnects.
	// Expiring that read would cancel the request context.
	if r.ContentLength != 0 {
		if err := controller.SetReadDeadline(deadlineAfter(now, limits.Read)); err != nil {
			return fmt.Errorf("setting read deadline: %w", err)
		}
	}

	return nil
}

// deadlineAfter returns the deadline for limit, or the zero time (no deadline)
// when limit is zero.
func deadlineAfter(now time.Time, limit time.Duration) time.Time {
	if limit <= 0 {
		return time.Time{}
	}

	return now.Add(limit)
}

func bind(
	ctx context.Context,
	opts Options,
	services []builtService,
) (*http.Server, net.Listener, error) {
	server, err := newServer(opts, services, mountedFallbackTimeout)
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

	return server, listener, nil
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
		opts.Logger.InfoContext(ctx, "starting server", "address", listener.Addr().String())

		err := server.Serve(listener)

		var unexpected error
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			unexpected = fmt.Errorf("serving HTTP: %w", err)
		}

		// Log before publishing the result: Run can return as soon as it
		// receives it, and the process may exit before a later log line.
		switch {
		case errors.Is(err, http.ErrServerClosed):
			opts.Logger.InfoContext(ctx, "server stopped")
		case err != nil:
			opts.Logger.WarnContext(ctx, err.Error())
		}

		serveResult <- unexpected

		notifyStop(stopped)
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

	opts.Logger.InfoContext(ctx, "shutting down server")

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
