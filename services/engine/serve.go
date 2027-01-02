package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/nhost/nhost/internal/lib/clienv"
	serveutil "github.com/nhost/nhost/internal/lib/serve"
	authcmd "github.com/nhost/nhost/services/auth/go/cmd"
	auth "github.com/nhost/nhost/services/auth/go/server"
	constellationcmd "github.com/nhost/nhost/services/constellation/cmd"
	constellation "github.com/nhost/nhost/services/constellation/server"
	"github.com/nhost/nhost/services/engine/httpmetrics"
	storagecmd "github.com/nhost/nhost/services/storage/cmd"
	storage "github.com/nhost/nhost/services/storage/server"
	"github.com/urfave/cli/v3"
)

var (
	errShutdownBudget = errors.New(
		"shutdown-timeout must be positive, with shutdown-cleanup-reserve between zero and the shutdown timeout",
	)
	errInvalidHasuraURL   = errors.New("ENGINE_HASURA_URL must be an HTTP or HTTPS origin")
	errNonPositiveTimeout = errors.New("must be greater than 0")
)

const (
	flagBind            = "bind"
	flagMetrics         = "metrics"
	flagDebug           = "debug"
	flagShutdownTimeout = "shutdown-timeout"
	flagCleanupReserve  = "shutdown-cleanup-reserve"

	flagAdminSecret      = "admin-secret"
	flagHasuraURL        = "hasura-url"
	flagHTTPReadTimeout  = "http-read-timeout"
	flagHTTPWriteTimeout = "http-write-timeout" //nolint:gosec // Timeout flag name, not a credential.
	flagHTTPIdleTimeout  = "http-idle-timeout"
	envHTTPReadTimeout   = "ENGINE_HTTP_READ_TIMEOUT"
	envHTTPWriteTimeout  = "ENGINE_HTTP_WRITE_TIMEOUT" //nolint:gosec // Timeout variable name, not a credential.
	envHTTPIdleTimeout   = "ENGINE_HTTP_IDLE_TIMEOUT"

	defaultHTTPReadTimeout   = 30 * time.Second
	defaultHTTPWriteTimeout  = 5 * time.Minute
	defaultHTTPIdleTimeout   = 120 * time.Second
	maxHTTPReadHeaderTimeout = 5 * time.Second
	defaultBind              = ":8000"
	shutdownTimeout          = 30 * time.Second
	cleanupReserve           = 5 * time.Second
)

type startEngine func(
	context.Context, *http.Server, serveutil.Options, ...serveutil.Definition,
) error

func commandServe(start startEngine, initLogger func(bool) *slog.Logger) *cli.Command {
	return &cli.Command{ //nolint:exhaustruct // Use defaults for unset CLI options.
		Name:         "serve",
		OnUsageError: usageError,
		Usage:        "Serve Auth, Storage and Constellation on one HTTP listener",
		Flags: []cli.Flag{
			&cli.StringFlag{ //nolint:exhaustruct // Use defaults for unset flag options.
				Name: flagBind, Usage: "Shared HTTP listener address", Value: defaultBind,
				Sources: cli.EnvVars("ENGINE_BIND"),
			},
			&cli.DurationFlag{ //nolint:exhaustruct // Use defaults for unset flag options.
				Name:    flagShutdownTimeout,
				Usage:   "Total time allowed for engine shutdown",
				Value:   shutdownTimeout,
				Sources: cli.EnvVars("ENGINE_SHUTDOWN_TIMEOUT"),
			},
			&cli.DurationFlag{ //nolint:exhaustruct // Use defaults for unset flag options.
				Name:    flagCleanupReserve,
				Usage:   "Time reserved for cleanup after closing active HTTP connections",
				Value:   cleanupReserve,
				Sources: cli.EnvVars("ENGINE_SHUTDOWN_CLEANUP_RESERVE"),
			},
			&cli.BoolFlag{ //nolint:exhaustruct // Use defaults for unset flag options.
				Name:    flagMetrics,
				Usage:   "Expose embedded service HTTP metrics at /metrics",
				Sources: cli.EnvVars("ENGINE_METRICS_ENABLED"),
			},
			&cli.BoolFlag{ //nolint:exhaustruct // Use defaults for unset flag options.
				Name:    flagDebug,
				Usage:   "Enable debug logging",
				Sources: cli.EnvVars("ENGINE_DEBUG"),
			},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			logger := initLogger(cmd.Bool(flagDebug))
			return runSharedEngine(ctx, cmd, sharedCommand(), start, logger)
		},
	}
}

func runSharedEngine(
	ctx context.Context,
	cmd, sharedCmd *cli.Command,
	start startEngine,
	logger *slog.Logger,
) error {
	budget := cmd.Duration(flagShutdownTimeout)

	reserve := cmd.Duration(flagCleanupReserve)
	if budget <= 0 || reserve < 0 || reserve >= budget {
		return errShutdownBudget
	}

	cfg, names, err := loadServiceConfigs(sharedCmd, cmd.Root().Version)

	if canceled := ctx.Err(); canceled != nil {
		return fmt.Errorf("loading settings: %w", canceled)
	}

	if err != nil {
		return err
	}

	// Metadata resolves environment references on every load. Remove settings
	// only after all loaders succeed and before building any service.
	engineFlags := slices.Concat(cmd.Flags, sharedCmd.Flags)
	if err := unsetSettings(engineFlags, names); err != nil {
		return err
	}

	server := cfg.httpServer
	server.ErrorLog = slog.NewLogLogger(logger.Handler(), slog.LevelWarn)
	server.Addr = cmp.Or(cmd.String(flagBind), defaultBind)

	cfg.auth.BasePath = "/auth"
	cfg.storage.BasePath = "/storage"
	cfg.graphql.BasePath = "/graphql"
	cfg.graphql.PlaygroundOmitBasePath = isIngressRequest

	authService := auth.Definition(cfg.auth)
	storageService := storage.Definition(cfg.storage)
	graphqlService := constellation.Definition(cfg.graphql)
	// Auth and Storage keep the listener's header and idle limits but get no
	// absolute read or write deadline after headers, so long transfers finish.
	authService.Timeouts = new(serveutil.RequestTimeouts)
	storageService.Timeouts = new(serveutil.RequestTimeouts)

	if err := start(
		ctx,
		server,
		serveutil.Options{
			Logger:          logger,
			ShutdownTimeout: budget,
			CleanupReserve:  reserve,
			Expire:          func() { os.Exit(1) },
			BeforeRouting:   mountPrivateHost,
		},
		engineRoutes(cmd.Bool(flagMetrics),
			mount{cfg.auth.BasePath, authService},
			mount{cfg.storage.BasePath, storageService},
			mount{cfg.graphql.BasePath, graphqlService},
		)...,
	); err != nil {
		return fmt.Errorf("serving engine: %w", err)
	}

	return nil
}

const ingressHeader = "X-Nhost-Engine-Ingress"

func isIngressRequest(r *http.Request) bool { return r.Header.Get(ingressHeader) == "1" }

type mount struct {
	path    string
	service serveutil.Definition
}

func engineRoutes(enabled bool, mounts ...mount) []serveutil.Definition {
	var metrics *httpmetrics.Metrics
	if enabled {
		names := make([]string, len(mounts))
		for i, mount := range mounts {
			names[i] = mount.service.Name
		}

		metrics = httpmetrics.New(names...)
	}

	routes := make([]serveutil.Definition, 0, len(mounts)+1)
	for _, mount := range mounts {
		routes = append(routes, engineRoute(mount.path, mount.service, metrics))
	}

	routes = append(routes, healthDefinition())
	if metrics != nil {
		routes = append(routes, metricsDefinition(metrics.Handler()))
	}

	return routes
}

func engineRoute(
	path string,
	def serveutil.Definition,
	metrics *httpmetrics.Metrics,
) serveutil.Definition {
	// The service owns the bare path as well as its subtree.
	def.Patterns = []string{path, path + "/"}
	build := def.Build
	def.Build = func(ctx context.Context, logger *slog.Logger) (*serveutil.Service, error) {
		service, err := build(ctx, logger.With("service", def.Name))
		if err == nil && service != nil && service.Handler != nil {
			service.Handler = publicSlashRedirects(path, service.Handler)
			if metrics != nil {
				service.Handler = metrics.Middleware(def.Name, service.Handler)
			}
		}

		return service, err
	}

	return def
}

func metricsDefinition(scrape http.Handler) serveutil.Definition {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, marked := r.Header[ingressHeader]; marked {
			http.NotFound(w, r)
			return
		}

		scrape.ServeHTTP(w, r)
	})

	return endpoint("metrics", "GET /metrics", handler)
}

func healthDefinition() serveutil.Definition {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := w.Write([]byte("ok")); err != nil {
			slog.WarnContext(r.Context(), "writing health response", "error", err)
		}
	})

	return endpoint("health", "GET /healthz", handler)
}

func endpoint(name, pattern string, handler http.Handler) serveutil.Definition {
	return serveutil.Definition{
		Name:     name,
		Patterns: []string{pattern},
		Timeouts: nil,
		Build: func(context.Context, *slog.Logger) (*serveutil.Service, error) {
			return &serveutil.Service{Handler: handler, Background: nil, Close: nil}, nil
		},
	}
}

type sharedConfig struct {
	adminSecret string
	hasuraURL   string
	httpServer  *http.Server
}

// Keep these settings off the public command: CLI parse errors can include values.
func sharedCommand() *cli.Command {
	return &cli.Command{ //nolint:exhaustruct // clienv reads only the flags.
		Name: "shared",
		Flags: []cli.Flag{
			&cli.StringFlag{ //nolint:exhaustruct // Environment only.
				Name: flagAdminSecret, Required: true, Sources: cli.EnvVars("ENGINE_ADMIN_SECRET"),
			},
			&cli.StringFlag{ //nolint:exhaustruct // Environment only.
				Name: flagHasuraURL, Required: true, Sources: cli.EnvVars("ENGINE_HASURA_URL"),
			},
			&cli.DurationFlag{ //nolint:exhaustruct // Environment only.
				Name:    flagHTTPReadTimeout,
				Value:   defaultHTTPReadTimeout,
				Sources: cli.EnvVars(envHTTPReadTimeout),
			},
			&cli.DurationFlag{ //nolint:exhaustruct // Environment only.
				Name:    flagHTTPWriteTimeout,
				Value:   defaultHTTPWriteTimeout,
				Sources: cli.EnvVars(envHTTPWriteTimeout),
			},
			&cli.DurationFlag{ //nolint:exhaustruct // Environment only.
				Name:    flagHTTPIdleTimeout,
				Value:   defaultHTTPIdleTimeout,
				Sources: cli.EnvVars(envHTTPIdleTimeout),
			},
		},
	}
}

func sharedConfigFromCommand(cmd *cli.Command) (sharedConfig, error) {
	raw := cmd.String(flagHasuraURL)

	origin, err := url.Parse(raw)
	if err != nil || (origin.Scheme != "http" && origin.Scheme != "https") ||
		origin.Hostname() == "" || origin.User != nil || (origin.Path != "" && origin.Path != "/") ||
		strings.ContainsAny(raw, "?#") {
		// Parse errors include the URL. Even bare ? and # delimiters aren't part of an origin.
		return sharedConfig{}, errInvalidHasuraURL
	}

	read := cmd.Duration(flagHTTPReadTimeout)
	write := cmd.Duration(flagHTTPWriteTimeout)
	idle := cmd.Duration(flagHTTPIdleTimeout)

	for _, timeout := range []struct {
		env   string
		value time.Duration
	}{
		{envHTTPReadTimeout, read},
		{envHTTPWriteTimeout, write},
		{envHTTPIdleTimeout, idle},
	} {
		if timeout.value <= 0 {
			return sharedConfig{}, fmt.Errorf("%s: %w", timeout.env, errNonPositiveTimeout)
		}
	}

	return sharedConfig{
		adminSecret: cmd.String(flagAdminSecret),
		hasuraURL:   strings.TrimSuffix(raw, "/"),
		httpServer: &http.Server{ //nolint:exhaustruct // The engine supplies the address and logger before serving.
			ReadTimeout:       read,
			WriteTimeout:      write,
			ReadHeaderTimeout: min(read, maxHTTPReadHeaderTimeout),
			IdleTimeout:       idle,
		},
	}, nil
}

type serviceConfigs struct {
	auth       auth.Config
	storage    storage.Config
	graphql    constellation.Config
	httpServer *http.Server
}

func loadServiceConfigs(sharedCmd *cli.Command, version string) (serviceConfigs, []string, error) {
	if _, err := clienv.Load(sharedCmd); err != nil {
		return serviceConfigs{}, nil, fmt.Errorf("loading shared settings: %w", err)
	}

	shared, err := sharedConfigFromCommand(sharedCmd)
	if err != nil {
		return serviceConfigs{}, nil, fmt.Errorf("loading shared settings: %w", err)
	}

	authConfig, authVars, err := authcmd.ConfigFromEnv()
	if err != nil {
		return serviceConfigs{}, nil, fmt.Errorf("loading service settings: %w", err)
	}

	storageConfig, storageVars, err := storagecmd.ConfigFromEnv()
	if err != nil {
		return serviceConfigs{}, nil, fmt.Errorf("loading service settings: %w", err)
	}

	graphqlConfig, graphqlVars, err := constellationcmd.ConfigFromEnv(shared.hasuraURL + "/")
	if err != nil {
		return serviceConfigs{}, nil, fmt.Errorf("loading service settings: %w", err)
	}

	authConfig.Hasura.AdminSecret = shared.adminSecret
	storageConfig.HasuraAdminSecret = shared.adminSecret
	graphqlConfig.AdminSecret = shared.adminSecret

	// Storage appends /graphql or /metadata. Auth replaces /graphql for metadata.
	storageConfig.HasuraEndpoint = shared.hasuraURL + "/v1"
	authConfig.Hasura.GraphQLURL = shared.hasuraURL + "/v1/graphql"

	// Storage's /version uses its own build version, set at link time.
	authConfig.Version = version
	graphqlConfig.Version = version

	return serviceConfigs{
		auth:       authConfig,
		storage:    storageConfig,
		graphql:    graphqlConfig,
		httpServer: shared.httpServer,
	}, slices.Concat(authVars, storageVars, graphqlVars), nil
}

func unsetSettings(engineFlags []cli.Flag, names []string) error {
	// Remove every engine variable, even when a command-line flag overrode it.
	for _, flag := range engineFlags {
		if sourced, ok := flag.(cli.DocGenerationFlag); ok {
			names = append(names, sourced.GetEnvVars()...)
		}
	}

	for _, name := range names {
		if err := os.Unsetenv(name); err != nil {
			return fmt.Errorf("removing %s from the environment: %w", name, err)
		}
	}

	return nil
}

func newLogger(debug bool) *slog.Logger {
	level := slog.LevelInfo
	if debug {
		level = slog.LevelDebug
	}

	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		AddSource: debug, Level: level, ReplaceAttr: nil,
	}))
}
