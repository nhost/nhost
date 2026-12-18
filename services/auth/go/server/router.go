package server

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/bradfitz/gomemcache/memcache"
	"github.com/gin-gonic/gin"
	"github.com/nhost/nhost/internal/lib/oapi"
	oapimw "github.com/nhost/nhost/internal/lib/oapi/middleware"
	"github.com/nhost/nhost/services/auth/go/api"
	"github.com/nhost/nhost/services/auth/go/controller"
	crypto "github.com/nhost/nhost/services/auth/go/cryto"
	"github.com/nhost/nhost/services/auth/go/middleware"
	"github.com/nhost/nhost/services/auth/go/middleware/ratelimit"
	"github.com/nhost/nhost/services/auth/go/sql"
)

func getRateLimiter(cfg *Config, logger *slog.Logger) (gin.HandlerFunc, *memcache.Client) {
	var (
		store  ratelimit.Store
		client *memcache.Client
	)
	if cfg.RateLimit.MemcacheServer != "" {
		client = memcache.New(cfg.RateLimit.MemcacheServer)
		store = ratelimit.NewMemcacheStore(
			client,
			cfg.RateLimit.MemcachePrefix,
			logger.WithGroup("rate-limit-memcache"),
		)
	} else {
		store = ratelimit.NewInMemoryStore()
	}

	return ratelimit.RateLimit(
		cfg.APIPrefix,
		cfg.RateLimit.Global.Burst,
		cfg.RateLimit.Global.Interval,
		cfg.RateLimit.Email.Burst,
		cfg.RateLimit.Email.Interval,
		cfg.RateLimit.EmailIsGlobal,
		cfg.Users.RequireEmailVerification,
		cfg.RateLimit.SMS.Burst,
		cfg.RateLimit.SMS.Interval,
		cfg.RateLimit.BruteForce.Burst,
		cfg.RateLimit.BruteForce.Interval,
		cfg.RateLimit.Signups.Burst,
		cfg.RateLimit.Signups.Interval,
		cfg.RateLimit.OAuth2Server.Burst,
		cfg.RateLimit.OAuth2Server.Interval,
		store,
	), client
}

func getCORSOptions() oapimw.CORSOptions {
	return oapimw.CORSOptions{
		AllowOriginFunc:  nil,
		AllowedOrigins:   []string{"*"},
		AllowedMethods:   []string{"POST", "GET"},
		AllowHeadersFunc: nil,
		AllowedHeaders:   nil,
		ExposedHeaders:   []string{"Retry-After"},
		AllowCredentials: true,
		// Required: the shared CORS middleware is fail-closed and rejects
		// allow-all origins combined with credentials, so without this flag
		// NewRouter would error at startup. It preserves auth's legacy
		// credentialed allow-all behavior, which is equivalent to the old
		// middleware for browser clients (which always send an Origin header).
		// Replace this with explicit allowed origins in a follow-up migration.
		UnsafeAllowAllOriginsWithCredentials: true,
		MaxAge:                               "86400",
	}
}

func newHandler(
	ctx, refreshCtx context.Context,
	cfg *Config,
	requestRouter *oapi.RequestRouter,
	db *sql.Queries,
	encrypter *crypto.Encrypter,
	logger *slog.Logger,
	deps buildDependencies,
) (*gin.Engine, *memcache.Client, error) {
	ctrl, jwtGetter, err := getController(ctx, refreshCtx, cfg, db, encrypter, logger, deps)
	if err != nil {
		return nil, nil, err
	}

	handler := controller.NewStrictHandler(ctrl)

	//nolint:contextcheck // Installs middleware that uses the request context.
	router, mw, err := newRouter(requestRouter, jwtGetter, logger)
	if err != nil {
		return nil, nil, err
	}

	if cfg.TurnstileSecret != "" {
		router.Use(middleware.Turnstile( //nolint:contextcheck // Operates on request contexts.
			cfg.TurnstileSecret, cfg.APIPrefix,
		))
	}

	var client *memcache.Client

	// The Memcached client dials lazily, so nothing needs closing before the
	// service serves a request; Close releases its pooled connections.
	if cfg.RateLimit.Enabled {
		var limiter gin.HandlerFunc

		//nolint:contextcheck // Installs middleware that uses the request context.
		limiter, client = getRateLimiter(
			cfg,
			logger,
		)
		router.Use(limiter)
	}

	registerRoutes(
		router,
		handler,
		mw,
		cfg.APIPrefix,
		cfg.BasePath,
		ctrl.PostChangeEnv,
		cfg.EnableChangeEnv,
	)

	return router, client, nil
}

func newRouter(
	requestRouter *oapi.RequestRouter, jwtGetter *controller.JWTGetter, logger *slog.Logger,
) (*gin.Engine, api.MiddlewareFunc, error) {
	router, mw, err := requestRouter.NewRouter(jwtGetter.MiddlewareFunc, getCORSOptions(), logger)
	if err != nil {
		return nil, nil, fmt.Errorf("configuring CORS: %w", err)
	}

	return router, mw, nil
}

func registerRoutes(
	router *gin.Engine,
	handler api.ServerInterface,
	validator api.MiddlewareFunc,
	mountedPrefix, basePath string,
	changeEnv gin.HandlerFunc,
	enableChangeEnv bool,
) {
	api.RegisterHandlersWithOptions(
		router,
		handler,
		api.GinServerOptions{
			BaseURL:      mountedPrefix,
			Middlewares:  []api.MiddlewareFunc{validator},
			ErrorHandler: oapi.RecordError,
		},
	)

	if enableChangeEnv {
		router.POST(mountedPrefix+"/change-env", changeEnv)
	}

	// Also serve health at the service root when the API has its own prefix.
	if mountedPrefix != basePath {
		router.GET(basePath+"/healthz", func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{"status": "ok"})
		})
		router.HEAD(basePath+"/healthz", func(c *gin.Context) {
			c.Status(http.StatusOK)
		})
	}
}
