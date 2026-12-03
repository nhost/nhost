package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nhost/nhost/internal/lib/oapi"
	"github.com/nhost/nhost/internal/lib/serve"
	crypto "github.com/nhost/nhost/services/auth/go/cryto"
	"github.com/nhost/nhost/services/auth/go/oidc"
	"github.com/nhost/nhost/services/auth/go/providers"
	"github.com/nhost/nhost/services/auth/go/sql"
)

type buildDependencies struct {
	openPool   func(context.Context, PostgresConfig) (*pgxpool.Pool, error)
	idTokens   func(context.Context, []string, []string) (*oidc.IDTokenValidatorProviders, error)
	appleOAuth func(context.Context, string, string, string, []string) (*providers.Provider, error)
}

func defaultBuildDependencies() buildDependencies {
	return buildDependencies{
		openPool: newPool,
		idTokens: func(ctx context.Context, apple, google []string) (*oidc.IDTokenValidatorProviders, error) {
			return oidc.NewIDTokenValidatorProviders(
				ctx,
				apple,
				google,
				nil,
			)
		},
		appleOAuth: providers.NewAppleProvider,
	}
}

// Definition assembles Auth at the service root with unlimited request read and
// write timeouts. Its service owns the database pool and key refresh lifecycle.
func Definition(cfg Config) serve.Definition {
	return serve.Definition{
		Name:      "auth",
		MountPath: "",
		Timeouts:  serve.RequestTimeouts{Read: 0, Write: 0},
		Build: func(ctx context.Context, logger *slog.Logger) (*serve.Service, error) {
			cfg := cfg // Build normalises its own copy.

			return build(ctx, &cfg, logger, defaultBuildDependencies())
		},
	}
}

type resources struct {
	stopBridge    func() bool
	cancelRefresh context.CancelFunc
	closeMemcache func() error
	closePool     func() // (*pgxpool.Pool).Close, which waits for checked-out connections
}

func (r resources) close(_ context.Context) error {
	r.stopBridge()
	r.cancelRefresh()

	var memcacheErr error
	if r.closeMemcache != nil {
		if err := r.closeMemcache(); err != nil {
			memcacheErr = fmt.Errorf("closing rate limit Memcached client: %w", err)
		}
	}

	// A Memcached failure must not leave the pool open.
	r.closePool()

	return memcacheErr
}

func (r resources) abort(ctx context.Context, logger *slog.Logger, startupErr error) error {
	releaseErr := r.close(ctx)
	if releaseErr == nil {
		return startupErr
	}

	if startupErr == nil {
		logger.ErrorContext(ctx, "closing Auth after startup panic", "error", releaseErr)
	}

	return errors.Join(startupErr, releaseErr)
}

// newResources owns pool and a key-refresh context. Startup must cancel
// in-flight key fetches, so the context follows ctx until Build hands it off;
// after that the first shutdown signal must not stop key refresh while HTTP is
// still draining, so only Close cancels it.
func newResources(ctx context.Context, pool *pgxpool.Pool) (context.Context, resources) {
	refreshCtx, cancelRefresh := context.WithCancel(context.WithoutCancel(ctx))

	return refreshCtx, resources{
		stopBridge:    context.AfterFunc(ctx, cancelRefresh),
		cancelRefresh: cancelRefresh,
		closeMemcache: nil,
		closePool:     pool.Close,
	}
}

// validateConfig checks the settings Build can check without side effects, so
// an invalid one fails before the pool opens. It returns the compiled request
// matcher Build attaches later and stores the canonical APIPrefix for route
// registration, Turnstile, the rate limiter and the controller.
func validateConfig(cfg *Config) (*oapi.RequestRouter, error) {
	if err := validateRateLimits(&cfg.RateLimit); err != nil {
		return nil, err
	}

	if err := validateWebAuthn(&cfg.WebAuthn); err != nil {
		return nil, err
	}

	requestRouter, prefix, err := validatePrefix(cfg.APIPrefix)
	if err != nil {
		return nil, err
	}

	cfg.APIPrefix = prefix

	return requestRouter, nil
}

//nolint:nonamedreturns // Join deferred cleanup failures with the startup error.
func build(
	ctx context.Context,
	cfg *Config,
	logger *slog.Logger,
	deps buildDependencies,
) (service *serve.Service, buildErr error) {
	requestRouter, err := validateConfig(cfg)
	if err != nil {
		return nil, err
	}

	pool, err := deps.openPool(ctx, cfg.Postgres)
	if err != nil {
		return nil, fmt.Errorf("failed to create database pool: %w", err)
	}

	refreshCtx, closer := newResources(ctx, pool)
	built := false

	// On panic, this releases Auth's resources before the runner logs the
	// panic, rolls back earlier services and re-panics.
	defer func() {
		if !built {
			buildErr = closer.abort(ctx, logger, buildErr)
		}
	}()

	encrypter, err := crypto.NewEncrypterFromString(cfg.EncryptionKey)
	if err != nil {
		return nil, fmt.Errorf("problem creating encrypter: %w", err)
	}

	db := sql.New(pool)
	if err := applyMigrations(ctx, cfg, db, encrypter, logger); err != nil {
		return nil, fmt.Errorf("failed to apply migrations: %w", err)
	}

	router, client, err := newHandler(
		ctx,
		refreshCtx,
		cfg,
		requestRouter,
		db,
		encrypter,
		logger,
		deps,
	)
	if client != nil {
		closer.closeMemcache = client.Close
	}

	if err != nil {
		return nil, fmt.Errorf("failed to create server: %w", err)
	}

	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("before serving Auth: %w", err)
	}

	if !closer.stopBridge() {
		// Cancellation won the race with handoff; the bridge has started.
		return nil, fmt.Errorf("before serving Auth: %w", ctx.Err())
	}

	built = true

	return &serve.Service{Handler: router, Background: nil, Close: closer.close}, nil
}
