// Package cmd defines the top-level CLI commands for the constellation
// binary. It wires `urfave/cli/v3` flag definitions to internal subsystems
// (controller, metadata source, JWT authenticator, HTTP server).
package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	_ "net/http/pprof" //nolint:gosec // pprof is gated behind a CLI flag
	"net/url"
	"os"
	"time"

	"github.com/nhost/nhost/internal/lib/clienv"
	serveutil "github.com/nhost/nhost/internal/lib/serve"
	"github.com/nhost/nhost/services/constellation/controller"
	"github.com/nhost/nhost/services/constellation/server"
	"github.com/urfave/cli/v3"
)

const (
	flagDebug                        = "debug"
	flagLogFormatTEXT                = "log-format-text"
	flagBindAddress                  = "bind-address"
	flagEnablePlayground             = "enable-playground"
	flagMetadataPath                 = "metadata-path"
	flagAdminSecret                  = "admin-secret"
	flagJWTSecret                    = "jwt-secret"
	flagSubscriptionPollInterval     = "subscription-poll-interval"
	flagMetadataDatabaseURL          = "metadata-database-url"
	flagProfileAddress               = "profile-address"
	flagCORSAllowedOrigins           = "cors-allowed-origins"
	flagDevMode                      = "dev-mode"
	flagGraphQLRequestBodyLimitBytes = "graphql-request-body-limit-bytes"
	flagHTTPReadTimeout              = "http-read-timeout"
	//nolint:gosec // CLI flag name contains "write" but is not a credential.
	flagHTTPWriteTimeout = "http-write-timeout"
	flagHTTPIdleTimeout  = "http-idle-timeout"
	envHTTPReadTimeout   = "CONSTELLATION_HTTP_READ_TIMEOUT"
	envHTTPIdleTimeout   = "CONSTELLATION_HTTP_IDLE_TIMEOUT"

	envHTTPWriteTimeout                  = "CONSTELLATION_HTTP_WRITE_TIMEOUT"
	flagHasuraUpstreamURL                = "hasura-upstream-url"
	flagHasuraProxyRequestBodyLimitBytes = "hasura-proxy-request-body-limit-bytes"

	// defaultHasuraUpstreamURL intentionally targets the Nhost Hasura sidecar so
	// compatibility endpoints proxy by default in normal side-by-side deployments.
	// Standalone deployments can pass --hasura-upstream-url "" (or set
	// CONSTELLATION_HASURA_UPSTREAM_URL empty) to disable the fallback.
	defaultHasuraUpstreamURL = "http://hasura-service:8080/"

	// defaultHasuraProxyRequestBodyLimitBytes bounds bodies forwarded to the
	// Hasura upstream via the NoRoute fallback. Generous (100 MiB) so large
	// migrations / bulk run_sql still pass, but not unbounded.
	defaultHasuraProxyRequestBodyLimitBytes int64 = 100 * 1024 * 1024

	defaultHTTPReadTimeout   = 30 * time.Second
	defaultHTTPWriteTimeout  = 5 * time.Minute
	defaultHTTPIdleTimeout   = 120 * time.Second
	maxHTTPReadHeaderTimeout = 5 * time.Second
	shutdownTimeout          = 30 * time.Second
)

var (
	errFlagMustBeGreaterThanZero = errors.New("must be greater than 0")
	errInvalidUpstream           = errors.New(
		"CONSTELLATION_HASURA_UPSTREAM_URL must be an absolute HTTP or HTTPS URL",
	)
)

func generalFlags() []cli.Flag {
	return []cli.Flag{
		&cli.BoolFlag{ //nolint:exhaustruct
			Name:     flagDebug,
			Usage:    "enable debug logging",
			Category: "general",
			Sources:  cli.EnvVars("CONSTELLATION_DEBUG"),
		},
		&cli.BoolFlag{ //nolint:exhaustruct
			Name:     flagLogFormatTEXT,
			Usage:    "format logs in plain text",
			Category: "general",
			Sources:  cli.EnvVars("CONSTELLATION_LOG_FORMAT_TEXT"),
		},
	}
}

func serverFlags() []cli.Flag { //nolint:funlen // long flag list; splitting harms readability
	return []cli.Flag{
		&cli.BoolFlag{ //nolint:exhaustruct
			Name:     flagEnablePlayground,
			Usage:    "enable graphql playground (under /v1)",
			Category: "server",
			Sources:  cli.EnvVars("CONSTELLATION_ENABLE_PLAYGROUND"),
		},
		&cli.StringFlag{ //nolint:exhaustruct
			Name:     flagBindAddress,
			Usage:    "bind address for the server",
			Value:    ":8000",
			Category: "server",
			Sources:  cli.EnvVars("CONSTELLATION_BIND_ADDRESS"),
		},
		&cli.DurationFlag{ //nolint:exhaustruct
			Name:     flagSubscriptionPollInterval,
			Usage:    "Polling interval for subscriptions",
			Category: "server",
			Value:    time.Second,
			Sources:  cli.EnvVars("CONSTELLATION_SUBSCRIPTION_POLL_INTERVAL"),
		},
		&cli.StringFlag{ //nolint:exhaustruct
			Name:     flagProfileAddress,
			Usage:    "Enable CPU/memory profiling server on this address (e.g. :6060)",
			Category: "server",
			Sources:  cli.EnvVars("CONSTELLATION_PROFILE_ADDRESS"),
		},
		&cli.StringSliceFlag{ //nolint:exhaustruct
			Name: flagCORSAllowedOrigins,
			Usage: "Origins permitted to make credentialed cross-origin requests. " +
				"Entries may use \"*\" as a wildcard matching any run of " +
				"characters (e.g. \"https://my-app-*-org.vercel.app\"). " +
				"When empty, cross-origin requests are not granted access. " +
				"A bare \"*\" cannot be combined with credentials and is rejected at startup",
			Category: "server",
			Sources:  cli.EnvVars("CONSTELLATION_CORS_ALLOWED_ORIGINS"),
		},
		&cli.BoolFlag{ //nolint:exhaustruct
			Name: flagDevMode,
			Usage: "return raw connector/database error detail to clients instead " +
				"of the sanitized generic message. For development only — never " +
				"enable in production, as it leaks internal schema and data values",
			Category: "server",
			Sources:  cli.EnvVars("CONSTELLATION_DEV_MODE"),
		},
		&cli.Int64Flag{ //nolint:exhaustruct
			Name: flagGraphQLRequestBodyLimitBytes,
			Usage: "maximum JSON request body size accepted by POST /v1/graphql " +
				"and POST /v1, and maximum GraphQL WebSocket message size, in bytes",
			Value:    controller.DefaultMaxGraphQLRequestBodyBytes,
			Category: "server",
			Sources:  cli.EnvVars("CONSTELLATION_GRAPHQL_REQUEST_BODY_LIMIT_BYTES"),
		},
		&cli.DurationFlag{ //nolint:exhaustruct
			Name:     flagHTTPReadTimeout,
			Usage:    "maximum time allowed to read an HTTP request, including the body",
			Value:    defaultHTTPReadTimeout,
			Category: "server",
			Sources:  cli.EnvVars(envHTTPReadTimeout),
		},
		&cli.DurationFlag{ //nolint:exhaustruct
			Name:     flagHTTPWriteTimeout,
			Usage:    "maximum time allowed to write an HTTP response",
			Value:    defaultHTTPWriteTimeout,
			Category: "server",
			Sources:  cli.EnvVars(envHTTPWriteTimeout),
		},
		&cli.DurationFlag{ //nolint:exhaustruct
			Name:     flagHTTPIdleTimeout,
			Usage:    "maximum time to keep idle HTTP keep-alive connections open",
			Value:    defaultHTTPIdleTimeout,
			Category: "server",
			Sources:  cli.EnvVars(envHTTPIdleTimeout),
		},
		&cli.StringFlag{ //nolint:exhaustruct
			Name: flagHasuraUpstreamURL,
			Usage: "absolute URL of a Hasura instance to reverse-proxy requests " +
				"to for endpoints Constellation does not yet serve natively " +
				"(e.g. /v1/metadata, /v2/query, /apis/*). Defaults to " +
				defaultHasuraUpstreamURL + " for Nhost side-by-side deployments. " +
				"Set to an empty string to disable the proxy; when disabled, " +
				"unhandled routes return 404",
			Value:    defaultHasuraUpstreamURL,
			Category: "server",
			Sources:  cli.EnvVars("CONSTELLATION_HASURA_UPSTREAM_URL"),
		},
		&cli.Int64Flag{ //nolint:exhaustruct
			Name: flagHasuraProxyRequestBodyLimitBytes,
			Usage: "maximum request body size, in bytes, forwarded to the Hasura " +
				"upstream by the proxy fallback for routes Constellation does not " +
				"serve natively. 0 disables the limit",
			Value:    defaultHasuraProxyRequestBodyLimitBytes,
			Category: "server",
			Sources: cli.EnvVars(
				"CONSTELLATION_HASURA_PROXY_REQUEST_BODY_LIMIT_BYTES",
			),
		},
	}
}

func dataFlags() []cli.Flag {
	return []cli.Flag{
		&cli.StringFlag{ //nolint:exhaustruct
			Name:     flagMetadataPath,
			Usage:    "Path to metadata.yaml file",
			Value:    "./metadata/metadata.yaml",
			Category: "metadata",
			Sources:  cli.EnvVars("CONSTELLATION_METADATA_PATH"),
		},
		&cli.StringFlag{ //nolint:exhaustruct
			Name:     flagMetadataDatabaseURL,
			Usage:    "PostgreSQL URL for reading Hasura metadata from hdb_catalog.hdb_metadata",
			Category: "metadata",
			Sources:  cli.EnvVars("CONSTELLATION_METADATA_DATABASE_URL"),
		},
	}
}

func securityFlags() []cli.Flag {
	return []cli.Flag{
		&cli.StringFlag{ //nolint:exhaustruct
			Name:     flagAdminSecret,
			Usage:    "Admin secret for securing the GraphQL API",
			Category: "security",
			Required: true,
			Sources:  cli.EnvVars("CONSTELLATION_ADMIN_SECRET"),
		},
		&cli.StringFlag{ //nolint:exhaustruct
			Name:     flagJWTSecret,
			Usage:    "JWT secret configuration (JSON string or JSON array of secrets)",
			Category: "security",
			Required: true,
			Sources:  cli.EnvVars("CONSTELLATION_JWT_SECRET"),
		},
	}
}

func serveFlags() []cli.Flag {
	flags := generalFlags()
	flags = append(flags, serverFlags()...)
	flags = append(flags, dataFlags()...)
	flags = append(flags, securityFlags()...)

	return flags
}

// CommandServe returns the "serve" CLI command, which starts the
// constellation HTTP server.
func CommandServe() *cli.Command {
	return &cli.Command{ //nolint:exhaustruct
		Name:   "serve",
		Usage:  "Serve the application",
		Flags:  serveFlags(),
		Action: serve,
	}
}

func serve(ctx context.Context, cmd *cli.Command) error {
	logger := getLogger(cmd.Bool(flagDebug), cmd.Bool(flagLogFormatTEXT))
	logger.InfoContext(ctx, cmd.Root().Name+" v"+cmd.Root().Version)
	logFlags(ctx, logger, cmd)

	httpServer, err := configuredHTTPServer(cmd)
	if err != nil {
		return fmt.Errorf("configuring HTTP server: %w", err)
	}

	httpServer.Addr = cmd.String(flagBindAddress)

	definition := server.Definition(serviceConfig(cmd))
	definition.Patterns = []string{"/"}

	if addr := cmd.String(flagProfileAddress); addr != "" {
		definition = withProfiling(definition, addr)
	}

	if err := serveutil.Run(ctx, httpServer, serveutil.Options{
		Logger: logger, ShutdownTimeout: shutdownTimeout, CleanupReserve: 0,
		Expire: func() { os.Exit(1) },
	}, definition); err != nil {
		return fmt.Errorf("serving Constellation: %w", err)
	}

	return nil
}

// ConfigFromEnv loads Constellation's service settings for the engine and reports
// which variables supplied them. An explicit empty upstream disables the proxy.
// The engine supplies the admin secret.
func ConfigFromEnv(defaultUpstream string) (server.Config, []string, error) {
	command := CommandServe()

	names, err := clienv.Load(
		command, flagBindAddress, flagDebug, flagLogFormatTEXT, flagProfileAddress,
		flagAdminSecret, flagHTTPReadTimeout, flagHTTPWriteTimeout, flagHTTPIdleTimeout,
	)
	if err != nil {
		return server.Config{}, nil, fmt.Errorf("loading Constellation config: %w", err)
	}

	cfg := serviceConfig(command)
	if !command.IsSet(flagHasuraUpstreamURL) {
		cfg.HasuraUpstreamURL = defaultUpstream
	} else if cfg.HasuraUpstreamURL != "" {
		// The proxy's validation error includes the supplied URL.
		u, err := url.Parse(cfg.HasuraUpstreamURL)
		if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return server.Config{}, nil, fmt.Errorf(
				"loading Constellation config: %w",
				errInvalidUpstream,
			)
		}
	}

	return cfg, names, nil
}

func serviceConfig(cmd *cli.Command) server.Config {
	return server.Config{
		BasePath:                         "",
		MetadataPath:                     cmd.String(flagMetadataPath),
		MetadataDatabaseURL:              cmd.String(flagMetadataDatabaseURL),
		AdminSecret:                      cmd.String(flagAdminSecret),
		JWTSecret:                        cmd.String(flagJWTSecret),
		Version:                          cmd.Root().Version,
		SubscriptionPollInterval:         cmd.Duration(flagSubscriptionPollInterval),
		DevMode:                          cmd.Bool(flagDevMode),
		EnablePlayground:                 cmd.Bool(flagEnablePlayground),
		PlaygroundOmitBasePath:           nil,
		CORSAllowedOrigins:               cmd.StringSlice(flagCORSAllowedOrigins),
		GraphQLRequestBodyLimitBytes:     cmd.Int64(flagGraphQLRequestBodyLimitBytes),
		HasuraUpstreamURL:                cmd.String(flagHasuraUpstreamURL),
		HasuraProxyRequestBodyLimitBytes: cmd.Int64(flagHasuraProxyRequestBodyLimitBytes),
	}
}

func withProfiling(definition serveutil.Definition, addr string) serveutil.Definition {
	build := definition.Build
	definition.Build = func(ctx context.Context, logger *slog.Logger) (*serveutil.Service, error) {
		service, err := build(ctx, logger)
		if err != nil {
			return nil, fmt.Errorf("building profiled service: %w", err)
		}

		closeProfile := startProfileServer(ctx, addr, logger)
		closeService := service.Close
		service.Close = func(ctx context.Context) error {
			return errors.Join(closeProfile(ctx), closeService(ctx))
		}

		return service, nil
	}

	return definition
}

func configuredHTTPServer(cmd *cli.Command) (*http.Server, error) {
	read := cmd.Duration(flagHTTPReadTimeout)
	write := cmd.Duration(flagHTTPWriteTimeout)
	idle := cmd.Duration(flagHTTPIdleTimeout)

	for _, check := range []struct {
		value     time.Duration
		flag, env string
	}{
		{read, flagHTTPReadTimeout, envHTTPReadTimeout},
		{write, flagHTTPWriteTimeout, envHTTPWriteTimeout},
		{idle, flagHTTPIdleTimeout, envHTTPIdleTimeout},
	} {
		if check.value <= 0 {
			return nil, fmt.Errorf(
				"%s (%s): %w",
				check.flag,
				check.env,
				errFlagMustBeGreaterThanZero,
			)
		}
	}

	return &http.Server{ //nolint:exhaustruct // The command supplies the address and handler.
		ReadTimeout:       read,
		WriteTimeout:      write,
		ReadHeaderTimeout: min(read, maxHTTPReadHeaderTimeout),
		IdleTimeout:       idle,
	}, nil
}

// startProfileServer starts a pprof server. The caller must pass a non-empty
// profileAddr. serve checks --profile-address before calling withProfiling.
//
// Note: the _ "net/http/pprof" import registers handlers on http.DefaultServeMux
// at import time. The main server must not use DefaultServeMux to avoid
// exposing pprof endpoints unintentionally.
func startProfileServer(
	ctx context.Context,
	profileAddr string,
	logger *slog.Logger,
) func(context.Context) error {
	profileServer := &http.Server{ //nolint:exhaustruct // Only diagnostics settings are needed.
		// The runner keeps the Build context live until shutdown or startup rollback
		// begins. Timed pprof handlers should stop then, not drain like public requests.
		BaseContext:       func(net.Listener) context.Context { return ctx },
		Addr:              profileAddr,
		Handler:           http.DefaultServeMux,
		ReadHeaderTimeout: maxHTTPReadHeaderTimeout,
	}

	done := make(chan struct{})
	go func() {
		defer close(done)

		logger.InfoContext(
			ctx, "starting profiling server", slog.String("address", profileAddr),
		)

		if err := profileServer.ListenAndServe(); err != nil {
			logger.WarnContext(
				ctx, "profiling server stopped", slog.String("error", err.Error()),
			)
		}
	}()

	return func(ctx context.Context) error {
		if err := profileServer.Shutdown(ctx); err != nil {
			return fmt.Errorf("failed to shutdown profiling server: %w", err)
		}

		// Rollback can race ListenAndServe before it registers its listener with Shutdown.
		select {
		case <-done:
			return nil
		case <-ctx.Done():
			return fmt.Errorf("waiting for profiling listener to close: %w", ctx.Err())
		}
	}
}
