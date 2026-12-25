package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/nhost/nhost/internal/lib/oapi"
	oapimw "github.com/nhost/nhost/internal/lib/oapi/middleware"
	"github.com/nhost/nhost/services/storage/api"
	"github.com/nhost/nhost/services/storage/controller"
	"github.com/nhost/nhost/services/storage/middleware"
	"github.com/nhost/nhost/services/storage/middleware/cdn/cdncachecontrol"
	"github.com/nhost/nhost/services/storage/middleware/cdn/fastly"
	"github.com/nhost/nhost/services/storage/middleware/securityheaders"
)

func getCORSOptions(cfg Config) oapimw.CORSOptions {
	return oapimw.CORSOptions{
		AllowOriginFunc:  nil,
		AllowedOrigins:   cfg.CORSAllowOrigins,
		AllowedMethods:   []string{"GET", "PUT", "POST", "HEAD", "DELETE"},
		AllowHeadersFunc: nil,
		AllowedHeaders: []string{
			"Authorization",
			"Origin",
			"if-match",
			"if-none-match",
			"if-modified-since",
			"if-unmodified-since",
			"x-hasura-admin-secret",
			"x-nhost-bucket-id",
			"x-nhost-file-name",
			"x-nhost-file-id",
			"x-hasura-role",
		},
		ExposedHeaders: []string{
			"Content-Length",
			"Content-Type",
			"Cache-Control",
			"CDN-Cache-Control",
			"ETag",
			"Last-Modified",
			"X-Error",
		},
		AllowCredentials: cfg.CORSAllowCredentials,
		// Conditionally required: the shared CORS middleware is fail-closed and
		// rejects allow-all origins combined with credentials, so without this
		// flag NewRouter would error at startup for any deployment that runs the
		// default ["*"] origins together with --cors-allow-credentials. Because
		// both AllowedOrigins and AllowCredentials are config-driven here,
		// deployments with explicit origins are unaffected; the flag only
		// preserves boot for the legacy allow-all + credentials combination.
		// Replace with explicit allowed origins in a follow-up migration.
		UnsafeAllowAllOriginsWithCredentials: true,
		MaxAge:                               "86400",
	}
}

func configureMiddleware(ctx context.Context, cfg Config, router *gin.Engine, logger *slog.Logger) {
	// Always set standard security headers on every response. Not behind a flag.
	router.Use(securityheaders.New())

	if cfg.CDNCacheControl {
		logger.InfoContext(ctx, "enabling cdn-cache-control middleware")
		router.Use(cdncachecontrol.New())
	}

	if cfg.FastlyService != "" {
		logger.InfoContext(ctx, "enabling fastly middleware")
		//nolint:contextcheck // Middleware uses the request context, not the build context.
		router.Use(fastly.New(cfg.FastlyService, cfg.FastlyKey, logger))
	}
}

// newRouter builds the Gin router and OpenAPI request validator for the API
// root prefix, compiling the request matcher once. It returns the canonical
// prefix the API routes are registered under. Gin cleans each route before
// registering it, so the OpenAPI matcher, route registration and presigned
// URLs all use that same form. Only prefixes Gin or the OpenAPI router reject
// at construction produce a prefix error naming the configured value. Some
// accepted prefixes (such as /a%20b) are registered but unreachable due to
// inherited Gin behavior. A failure in the embedded schema is a schema error.
func newRouter(
	ctx context.Context, cfg Config, logger *slog.Logger,
) (*gin.Engine, api.MiddlewareFunc, string, error) {
	prefix := oapi.CanonicalPrefix(cfg.APIRootPrefix)
	if err := oapi.CheckGinPrefix(prefix); err != nil {
		return nil, nil, "", prefixError(cfg.APIRootPrefix, err)
	}

	swagger, err := api.GetSpec()
	if err != nil {
		return nil, nil, "", fmt.Errorf("loading OpenAPI schema: %w", err)
	}

	//nolint:contextcheck // Middleware uses the request context, not the build context.
	router, mw, err := oapi.NewRouter(
		swagger,
		prefix,
		middleware.AuthenticationFunc(cfg.HasuraAdminSecret),
		getCORSOptions(cfg),
		logger,
	)

	var invalidPrefix *oapi.APIPrefixError

	switch {
	case errors.Is(err, oapimw.ErrWildcardWithCredentials):
		return nil, nil, "", fmt.Errorf("configuring CORS: %w", err)
	case errors.As(err, &invalidPrefix):
		return nil, nil, "", prefixError(cfg.APIRootPrefix, invalidPrefix.Err)
	case err != nil:
		return nil, nil, "", fmt.Errorf("embedded OpenAPI schema: %w", err)
	}

	router.GET("/healthz", func(c *gin.Context) {
		c.String(http.StatusOK, "ok")
	})

	configureMiddleware(ctx, cfg, router, logger)

	return router, mw, prefix, nil
}

func registerHandlers(
	router *gin.Engine, ctrl *controller.Controller, prefix string, validator api.MiddlewareFunc,
) {
	api.RegisterHandlersWithOptions(
		router,
		api.NewStrictHandlerWithOptions(ctrl, nil, api.StrictGinServerOptions{
			RequestErrorHandlerFunc:  oapi.RecordRequestError,
			HandlerErrorFunc:         oapi.RecordInternalError,
			ResponseErrorHandlerFunc: oapi.RecordInternalError,
		}),
		api.GinServerOptions{
			BaseURL:      prefix,
			Middlewares:  []api.MiddlewareFunc{validator},
			ErrorHandler: oapi.RecordError,
		},
	)
}
