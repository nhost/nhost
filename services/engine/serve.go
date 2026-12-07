package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	serveutil "github.com/nhost/nhost/internal/lib/serve"
	authcmd "github.com/nhost/nhost/services/auth/go/cmd"
	auth "github.com/nhost/nhost/services/auth/go/server"
	constellationcmd "github.com/nhost/nhost/services/constellation/cmd"
	constellation "github.com/nhost/nhost/services/constellation/server"
	storagecmd "github.com/nhost/nhost/services/storage/cmd"
	storage "github.com/nhost/nhost/services/storage/server"
	"github.com/urfave/cli/v3"
)

var errShutdownBudget = errors.New(
	"shutdown-timeout must be positive, with shutdown-cleanup-reserve between zero and the shutdown timeout",
)

const (
	flagBind            = "bind"
	flagDebug           = "debug"
	flagShutdownTimeout = "shutdown-timeout"
	flagCleanupReserve  = "shutdown-cleanup-reserve"

	shutdownTimeout = 30 * time.Second
	cleanupReserve  = 5 * time.Second
)

type startEngine func(
	context.Context, *http.Server, serveutil.Options, ...serveutil.Definition,
) error

func commandServe(start startEngine) *cli.Command {
	return &cli.Command{ //nolint:exhaustruct // Use defaults for unset CLI options.
		Name:  "serve",
		Usage: "Serve Auth, Storage and Constellation on one HTTP listener",
		Flags: []cli.Flag{
			&cli.StringFlag{ //nolint:exhaustruct // Use defaults for unset flag options.
				Name: flagBind, Usage: "Shared HTTP listener address", Value: ":8000",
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
				Name:    flagDebug,
				Usage:   "Enable debug logging",
				Sources: cli.EnvVars("ENGINE_DEBUG"),
			},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			return runSharedEngine(ctx, cmd, start)
		},
	}
}

func runSharedEngine(ctx context.Context, cmd *cli.Command, start startEngine) error {
	budget := cmd.Duration(flagShutdownTimeout)

	reserve := cmd.Duration(flagCleanupReserve)
	if budget <= 0 || reserve < 0 || reserve >= budget {
		return errShutdownBudget
	}

	cfg, err := loadServiceConfigs(ctx, cmd.Root().Version)
	if err != nil {
		return err
	}

	server := cfg.httpServer
	server.Addr = cmp.Or(cmd.String(flagBind), ":0")

	cfg.auth.BasePath = "/auth"
	cfg.storage.BasePath = "/storage"
	cfg.graphql.BasePath = "/graphql"

	authService := auth.Definition(cfg.auth)
	storageService := storage.Definition(cfg.storage)
	graphqlService := constellation.Definition(cfg.graphql)
	authService.Timeouts = new(serveutil.RequestTimeouts)
	storageService.Timeouts = new(serveutil.RequestTimeouts)

	if err := start(
		ctx,
		server,
		serveutil.Options{
			Logger:          newLogger(cmd.Bool(flagDebug)),
			ShutdownTimeout: budget,
			CleanupReserve:  reserve,
			Expire:          func() { os.Exit(1) },
		},
		engineRoute(cfg.auth.BasePath, authService),
		engineRoute(cfg.storage.BasePath, storageService),
		engineRoute(cfg.graphql.BasePath, graphqlService),
	); err != nil {
		return fmt.Errorf("serving engine: %w", err)
	}

	return nil
}

type serviceConfigs struct {
	auth       auth.Config
	storage    storage.Config
	graphql    constellation.Config
	httpServer *http.Server
}

func loadServiceConfigs(ctx context.Context, version string) (serviceConfigs, error) {
	// The loaders keep service settings; the engine owns listener and logging settings.
	authConfig, err := authcmd.ConfigFromEnv(ctx)
	if err != nil {
		return serviceConfigs{}, fmt.Errorf("loading service settings: %w", err)
	}

	storageConfig, err := storagecmd.ConfigFromEnv(ctx)
	if err != nil {
		return serviceConfigs{}, fmt.Errorf("loading service settings: %w", err)
	}

	graphqlConfig, httpServer, err := constellationcmd.ConfigFromEnv(ctx)
	if err != nil {
		return serviceConfigs{}, fmt.Errorf("loading service settings: %w", err)
	}

	// Storage's /version uses its own build version, set at link time.
	authConfig.Version = version
	graphqlConfig.Version = version

	return serviceConfigs{
		auth:       authConfig,
		storage:    storageConfig,
		graphql:    graphqlConfig,
		httpServer: httpServer,
	}, nil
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
