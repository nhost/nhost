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

// getCorsOptions builds the CORS configuration from the configured
// allowed-origins flag. An empty allow-list is the safe default: no origin
// matches, so no Access-Control-Allow-Origin is emitted and credentialed
// cross-origin reads are denied. A configured allow-all origin combined with
// credentials is rejected rather than silently reflecting arbitrary origins.
func getCorsOptions(
	ctx context.Context,
	allowedOrigins []string,
	logger *slog.Logger,
) (oapimw.CORSOptions, error) {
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

	if err := opts.Validate(); err != nil {
		return oapimw.CORSOptions{}, fmt.Errorf(
			"invalid CORS configuration (set %s to explicit origins): %w",
			flagCORSAllowedOrigins,
			err,
		)
	}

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

	return opts, nil
}

func playgroundHandler(path string) gin.HandlerFunc {
	h := playground.Handler("GraphQL", path)

	return func(c *gin.Context) {
		h.ServeHTTP(c.Writer, c.Request)
	}
}

//nolint:funlen // assembles the full HTTP wiring; splitting fragments the topology
func getRouter(
	ctx context.Context,
	cfg Config,
	ctrl *controller.Controller,
	jwtAuth middleware.JWTAuthenticator,
	hasuraProxy http.Handler,
	logger *slog.Logger,
) (*gin.Engine, error) {
	corsOpts, err := getCorsOptions(ctx, cfg.CORSAllowedOrigins, logger)
	if err != nil {
		return nil, err
	}

	spec, err := api.GetSpec()
	if err != nil {
		return nil, fmt.Errorf("loading embedded OpenAPI spec: %w", err)
	}

	router, validatorMW, err := oapi.NewRouter( //nolint:contextcheck
		spec,
		"",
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
	if proxyBodyLimit < 0 {
		return nil, fmt.Errorf("%s: %w, got %d", flagHasuraProxyRequestBodyLimitBytes,
			errProxyBodyLimit, proxyBodyLimit)
	}

	handler := api.NewStrictHandler(ctrl, nil)
	api.RegisterHandlersWithOptions(router, handler, api.GinServerOptions{
		BaseURL: "",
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
			api.MiddlewareFunc(controller.NewCaptureRawBody(proxyBodyLimit)), //nolint:contextcheck
			api.MiddlewareFunc(validatorMW),
		},
		ErrorHandler: oapi.RecordError,
	})

	if cfg.EnablePlayground {
		router.GET("/", playgroundHandler("/v1/graphql"))
	}

	maxBodyBytes, err := getMaxGraphQLRequestBodyBytes(cfg.GraphQLRequestBodyLimitBytes)
	if err != nil {
		return nil, err
	}

	//nolint:contextcheck // handler uses per-request contexts; startup ctx must not be captured.
	postHandler := ctrl.HandlerPostWithMaxBodyBytes(maxBodyBytes)
	router.POST("/v1/graphql", postHandler)
	router.GET("/v1/graphql", ctrl.HandlerGet)

	// legacy endpoints for backward compatibility with hasura deployment
	// to be removed when we do the one binary thing
	router.POST("/v1", postHandler)
	router.GET("/v1", ctrl.HandlerGet)

	if hasuraProxy != nil {
		router.NoRoute(func(c *gin.Context) {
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

			hasuraProxy.ServeHTTP(c.Writer, c.Request)
		})
	}

	return router, nil
}

func getMaxGraphQLRequestBodyBytes(maxBodyBytes int64) (int64, error) {
	if maxBodyBytes <= 0 {
		return 0, fmt.Errorf(
			"%s: %w", flagGraphQLRequestBodyLimitBytes, errFlagMustBeGreaterThanZero,
		)
	}

	return maxBodyBytes, nil
}
