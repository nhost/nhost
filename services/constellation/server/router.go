package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/99designs/gqlgen/graphql/playground"
	"github.com/gin-gonic/gin"
	"github.com/nhost/nhost/internal/lib/oapi"
	oapimw "github.com/nhost/nhost/internal/lib/oapi/middleware"
	"github.com/nhost/nhost/services/constellation/api"
	"github.com/nhost/nhost/services/constellation/controller"
	"github.com/nhost/nhost/services/constellation/controller/middleware"
)

const (
	flagCORSAllowedOrigins               = "cors-allowed-origins"
	flagGraphQLRequestBodyLimitBytes     = "graphql-request-body-limit-bytes"
	flagHasuraProxyRequestBodyLimitBytes = "hasura-proxy-request-body-limit-bytes"
	graphQLEndpoint                      = "/v1/graphql"
)

var (
	errFlagMustBeGreaterThanZero = errors.New("must be greater than 0")
	errProxyBodyLimit            = errors.New("must be >= 0 (0 disables the limit)")
)

// allowRequestHeader is the AllowHeadersFunc used by the CORS middleware. It
// approves the small fixed set of standard request headers a browser sends
// on a GraphQL call plus the open-ended X-Hasura-* and X-Nhost-* families
// (Hasura session variables and Nhost internal headers like
// x-nhost-webhook-secret). The match is case-insensitive because browsers
// may send Access-Control-Request-Headers entries in any casing.
func allowRequestHeader(name string) bool {
	switch lower := strings.ToLower(name); lower {
	case "origin", "content-type", "accept", "authorization":
		return true
	default:
		return strings.HasPrefix(lower, "x-hasura-") || strings.HasPrefix(lower, "x-nhost-")
	}
}

// corsOptions builds the CORS configuration from the configured
// allowed-origins flag. An empty allow-list is the safe default: no origin
// matches, so no Access-Control-Allow-Origin is emitted and credentialed
// cross-origin reads are denied. validateConfig rejects a configured allow-all
// origin, which the middleware would otherwise refuse to build, before any
// startup work; the middleware itself still fails closed.
func corsOptions(allowedOrigins []string) oapimw.CORSOptions {
	if allowedOrigins == nil {
		// A non-nil, empty slice denies all cross-origin requests; a nil slice
		// would instead reflect every origin, which is not the safe default.
		allowedOrigins = []string{}
	}

	opts := oapimw.CORSOptions{
		AllowOriginFunc: nil,
		AllowedOrigins:  allowedOrigins,
		AllowedMethods: []string{
			"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS",
		},
		AllowHeadersFunc:                     allowRequestHeader,
		AllowedHeaders:                       nil,
		ExposedHeaders:                       nil,
		AllowCredentials:                     true,
		MaxAge:                               "86400",
		UnsafeAllowAllOriginsWithCredentials: false,
	}

	return opts
}

// getCorsOptions returns the CORS configuration and warns once when it denies
// every cross-origin request.
func getCorsOptions(
	ctx context.Context,
	allowedOrigins []string,
	logger *slog.Logger,
) oapimw.CORSOptions {
	opts := corsOptions(allowedOrigins)

	// Warn once at startup when the resolved allow-list is empty: this is the
	// fail-safe deny-all default, but it silently breaks deployments that
	// relied on the previous permissive "*" CORS, so operators get an
	// actionable signal naming the flag. Only the genuine empty-deny-all case
	// warrants the warning; an AllowOriginFunc would gate origins dynamically
	// and is intentionally left to the caller.
	if opts.AllowOriginFunc == nil && len(opts.AllowedOrigins) == 0 {
		logger.WarnContext(
			ctx,
			"CORS: no allowed origins configured; all cross-origin requests will be denied",
			slog.String("flag", flagCORSAllowedOrigins),
			slog.String("env", "CONSTELLATION_CORS_ALLOWED_ORIGINS"),
		)
	}

	return opts
}

// getRouter assembles the HTTP wiring for a configuration validateConfig has
// accepted.
func getRouter(
	ctx context.Context,
	cfg Config,
	ctrl *controller.Controller,
	jwtAuth middleware.JWTAuthenticator,
	hasuraProxy http.Handler,
	logger *slog.Logger,
) (*gin.Engine, error) {
	corsOpts := getCorsOptions(ctx, cfg.CORSAllowedOrigins, logger)

	spec, err := api.GetSpec()
	if err != nil {
		return nil, fmt.Errorf("loading embedded OpenAPI spec: %w", err)
	}

	router, validatorMW, err := oapi.NewRouter( //nolint:contextcheck
		spec,
		cfg.BasePath,
		controller.NewAuthFunc(),
		corsOpts,
		logger,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create router: %w", err)
	}

	// Session is service-specific middleware that must run after the shared
	// logger/tracing middleware (so it can enrich the request logger) and before
	// per-route OpenAPI validation (so NewAuthFunc can authorize against the
	// resolved session).
	router.Use(middleware.Session(cfg.AdminSecret, jwtAuth)) //nolint:contextcheck

	proxyBodyLimit := cfg.HasuraProxyRequestBodyLimitBytes

	handler := api.NewStrictHandlerWithOptions(ctrl, nil, api.StrictGinServerOptions{
		RequestErrorHandlerFunc:  oapi.RecordRequestError,
		HandlerErrorFunc:         oapi.RecordInternalError,
		ResponseErrorHandlerFunc: oapi.RecordInternalError,
	})
	api.RegisterHandlersWithOptions(router, handler, api.GinServerOptions{
		BaseURL: cfg.BasePath,
		// Order matters: CaptureRawBody rejects unauthenticated metadata
		// requests with 401 first — before reading/allocating the body and
		// before the ContentLength cap — so an unauthenticated caller cannot
		// probe the configured limit (413-vs-401) on this admin-only endpoint.
		// Authenticated requests then get the cheap ContentLength fast-fail and
		// the streaming MaxBytesReader cap for chunked bodies. The cap is the
		// same one the proxy NoRoute path uses so a request that would succeed
		// when routed to /v2/query is not silently rejected when routed to
		// /v1/metadata.
		Middlewares: []api.MiddlewareFunc{
			//nolint:contextcheck // Middleware uses the request context.
			api.MiddlewareFunc(
				controller.NewCaptureRawBody(cfg.BasePath+"/v1/metadata", proxyBodyLimit),
			),
			api.MiddlewareFunc(validatorMW),
		},
		ErrorHandler: oapi.RecordError,
	})

	//nolint:contextcheck // Registers handlers that use the request context.
	registerGraphQLRoutes(router, ctrl, cfg)

	if hasuraProxy != nil {
		router.NoRoute(
			func(c *gin.Context) {
				// Unhandled paths (/v2/query, /apis/*) are streamed to the Hasura
				// upstream and are reachable anonymously (Session does not abort
				// the public role), so bound the body to avoid forwarding an
				// unbounded payload. MaxBytesReader enforces the cap when the body
				// is read (not on Content-Length up front); on overflow the proxy's
				// read fails and the reverse proxy's own ErrorHandler
				// (hasuraproxy.handleProxyError) maps *http.MaxBytesError to 413 —
				// not oapi.RecordError, which only runs for the generated api routes.
				// 0 disables the cap.
				if proxyBodyLimit > 0 {
					c.Request.Body = http.MaxBytesReader(
						c.Writer, c.Request.Body, proxyBodyLimit,
					)
				}

				serveHasuraProxy(hasuraProxy, c.Writer, c.Request)
			},
		)
	}

	return router, nil
}

func registerGraphQLRoutes(router *gin.Engine, ctrl *controller.Controller, cfg Config) {
	endpoint := cfg.BasePath + graphQLEndpoint
	if cfg.EnablePlayground {
		page := playgroundPage(endpoint, cfg.PlaygroundOmitBasePath)
		router.GET(cfg.BasePath+"/", page)

		if cfg.BasePath != "" {
			router.GET(cfg.BasePath, page)
		}
	}

	post := ctrl.HandlerPostWithMaxBodyBytes(cfg.GraphQLRequestBodyLimitBytes)
	get := ctrl.HandlerGetWithMaxMessageBytes(cfg.GraphQLRequestBodyLimitBytes)

	router.POST(endpoint, post)
	router.GET(endpoint, get)
	router.POST(cfg.BasePath+"/v1", post)
	router.GET(cfg.BasePath+"/v1", get)
}

func playgroundPage(endpoint string, omitBasePath func(*http.Request) bool) gin.HandlerFunc {
	mounted := gin.WrapH(playground.Handler("GraphQL", endpoint))
	if omitBasePath == nil || endpoint == graphQLEndpoint {
		return mounted
	}

	public := gin.WrapH(playground.Handler("GraphQL", graphQLEndpoint))

	return func(c *gin.Context) {
		if omitBasePath(c.Request) {
			public(c)
			return
		}

		mounted(c)
	}
}
