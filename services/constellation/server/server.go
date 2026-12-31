// Package server assembles Constellation's HTTP routes and service lifecycle.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/nhost/nhost/internal/lib/serve"
	"github.com/nhost/nhost/services/constellation/controller"
	"github.com/nhost/nhost/services/constellation/internal/hasuraproxy"
	"github.com/nhost/nhost/services/constellation/internal/jwt"
	"github.com/nhost/nhost/services/constellation/internal/jwt/jwtconfig"
	"github.com/nhost/nhost/services/constellation/metadata"
	"github.com/nhost/nhost/services/constellation/metadata/source"
)

const (
	flagJWTSecret                = "jwt-secret"
	flagHasuraUpstreamURL        = "hasura-upstream-url"
	flagSubscriptionPollInterval = "subscription-poll-interval"
)

var errPollInterval = errors.New("must be >= 0 (0 uses the default)")

// Config contains the resolved service settings. An empty MetadataDatabaseURL
// selects file metadata. An empty HasuraUpstreamURL disables the proxy.
type Config struct {
	// BasePath is the engine's service path. Standalone serving uses the root.
	BasePath string
	// PlaygroundOmitBasePath reports whether the browser reaches GraphQL without
	// BasePath. If nil, the playground always includes BasePath.
	PlaygroundOmitBasePath           func(*http.Request) bool
	MetadataPath                     string
	MetadataDatabaseURL              string
	AdminSecret                      string
	JWTSecret                        string
	Version                          string
	SubscriptionPollInterval         time.Duration
	DevMode                          bool
	EnablePlayground                 bool
	CORSAllowedOrigins               []string
	GraphQLRequestBodyLimitBytes     int64
	HasuraUpstreamURL                string
	HasuraProxyRequestBodyLimitBytes int64
}

// Definition builds Constellation's router and metadata worker.
func Definition(cfg Config) serve.Definition {
	return serve.Definition{
		Name:     "constellation",
		Patterns: nil,
		Timeouts: nil,
		Build: func(ctx context.Context, logger *slog.Logger) (*serve.Service, error) {
			if err := validateConfig(cfg); err != nil {
				return nil, err
			}

			return build(ctx, cfg, logger, initJWTAuth)
		},
	}
}

type jwtBuilder func(context.Context, string, *slog.Logger) (*jwt.Authenticator, error)

func build(
	ctx context.Context,
	cfg Config,
	logger *slog.Logger,
	newJWT jwtBuilder,
) (*serve.Service, error) {
	metadataSource, err := newSource(ctx, cfg, logger)
	if err != nil {
		return nil, err
	}

	// Cancellation during startup must stop JWKS fetches, but the initial
	// context must not stop refresh while Run drains HTTP after a successful build.
	jwtCtx, cancelJWT := context.WithCancel(context.WithoutCancel(ctx))

	unlink := context.AfterFunc(ctx, cancelJWT)
	defer unlink()

	resources := ownedResources{
		source:     metadataSource,
		cancelJWT:  cancelJWT,
		auth:       nil,
		controller: nil,
	}

	ready := false
	defer func() {
		if !ready {
			resources.close(ctx)
		}
	}()

	resources.auth, err = newJWT(jwtCtx, cfg.JWTSecret, logger)
	if err != nil {
		return nil, fmt.Errorf("initializing JWT auth: %w", err)
	}

	ctrl, proxy, err := newController(ctx, cfg, logger, metadataSource, resources.auth)
	if err != nil {
		return nil, err
	}

	resources.controller = ctrl

	router, err := getRouter(ctx, cfg, ctrl, resources.auth, proxy, logger)
	if err != nil {
		return nil, fmt.Errorf("building HTTP router: %w", err)
	}

	unlink()

	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("finishing Constellation build: %w", err)
	}

	ready = true

	return resources.service(router, logger), nil
}

func (r *ownedResources) service(router http.Handler, logger *slog.Logger) *serve.Service {
	return &serve.Service{
		Handler: router,
		Background: func(ctx context.Context) error {
			logger.InfoContext(ctx, "starting controller")
			r.controller.WatchMetadata(ctx, logger)
			logger.WarnContext(ctx, "controller has stopped")

			return nil
		},
		Close: func(ctx context.Context) error {
			r.close(ctx)
			return nil
		},
	}
}

type ownedResources struct {
	source     metadata.Source
	cancelJWT  context.CancelFunc
	auth       *jwt.Authenticator
	controller *controller.Controller
}

func (r *ownedResources) close(ctx context.Context) {
	if r.controller != nil {
		r.controller.Close(ctx)
	}

	r.source.Close()

	if r.auth != nil {
		r.auth.Close()
	}

	r.cancelJWT()
}

func newController(
	ctx context.Context, cfg Config, logger *slog.Logger, metadataSource metadata.Source,
	auth *jwt.Authenticator,
) (*controller.Controller, http.Handler, error) {
	// A single proxy serves both unhandled paths and unsupported metadata operations.
	var hasuraProxy http.Handler
	if cfg.HasuraUpstreamURL != "" {
		proxy, err := hasuraproxy.New(cfg.HasuraUpstreamURL, cfg.BasePath, logger)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid %s: %w", flagHasuraUpstreamURL, err)
		}

		hasuraProxy = proxy
	}

	ctrl, err := controller.New(ctx, cfg.SubscriptionPollInterval, cfg.AdminSecret, cfg.DevMode,
		auth, metadataSource, logger, cfg.Version, hasuraProxy)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create controller: %w", err)
	}

	return ctrl, hasuraProxy, nil
}

// validateConfig rejects settings Build can check without side effects. It runs
// first in Definition's Build, before the metadata source opens or JWT setup
// starts, so the standalone CLI and an embedding engine share it.
func validateConfig(cfg Config) error {
	// Zero keeps the subscription default; a negative interval would make the
	// subscription ticker panic once a client subscribes.
	if cfg.SubscriptionPollInterval < 0 {
		return fmt.Errorf("%s: %w, got %s",
			flagSubscriptionPollInterval, errPollInterval, cfg.SubscriptionPollInterval)
	}

	if cfg.GraphQLRequestBodyLimitBytes <= 0 {
		return fmt.Errorf(
			"%s: %w", flagGraphQLRequestBodyLimitBytes, errFlagMustBeGreaterThanZero,
		)
	}

	// The runtime guard only applies a positive cap, so a negative value
	// would silently disable it like zero does, with no operator-visible signal.
	if cfg.HasuraProxyRequestBodyLimitBytes < 0 {
		return fmt.Errorf("%s: %w, got %d", flagHasuraProxyRequestBodyLimitBytes,
			errProxyBodyLimit, cfg.HasuraProxyRequestBodyLimitBytes)
	}

	if err := corsOptions(cfg.CORSAllowedOrigins).Validate(); err != nil {
		return fmt.Errorf(
			"invalid CORS configuration (set %s to explicit origins): %w",
			flagCORSAllowedOrigins,
			err,
		)
	}

	return nil
}

//nolint:ireturn // Selects the file or database implementation of metadata.Source.
func newSource(ctx context.Context, cfg Config, logger *slog.Logger) (metadata.Source, error) {
	if cfg.MetadataDatabaseURL == "" {
		return source.NewFileMetadataSource(cfg.MetadataPath), nil
	}

	src, err := source.NewDatabaseMetadataSource(ctx, cfg.MetadataDatabaseURL, time.Second, logger)
	if err != nil {
		return nil, fmt.Errorf("creating database metadata source: %w", err)
	}

	return src, nil
}

// initJWTAuth builds a JWT authenticator from the configured secrets. At least
// one JWT secret is required: an empty configuration is a fatal
// misconfiguration, not a request to disable authentication. Starting with
// authentication silently disabled would be an unsafe posture, so this fails
// loudly instead.
func initJWTAuth(
	ctx context.Context, secret string, logger *slog.Logger,
) (*jwt.Authenticator, error) {
	jwtCfg, err := jwtconfig.ParseConfig([]string{secret})
	if err != nil {
		return nil, fmt.Errorf("failed to parse jwt config: %w", err)
	}

	jwtAuth, err := jwt.NewAuthenticator(ctx, jwtCfg, logger)
	if err != nil {
		if errors.Is(err, jwt.ErrNoSecrets) {
			return nil, fmt.Errorf(
				"at least one jwt secret must be configured via %s: %w", flagJWTSecret, err,
			)
		}

		return nil, fmt.Errorf("failed to create jwt authenticator: %w", err)
	}

	return jwtAuth, nil
}
