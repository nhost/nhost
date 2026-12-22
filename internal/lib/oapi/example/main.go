package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/gin-gonic/gin"
	"github.com/lmittmann/tint"
	"github.com/nhost/nhost/internal/lib/oapi"
	"github.com/nhost/nhost/internal/lib/oapi/example/api"
	"github.com/nhost/nhost/internal/lib/oapi/example/controller"
	"github.com/nhost/nhost/internal/lib/oapi/middleware"
)

const apiPrefix = "/"

func getLogger() *slog.Logger {
	handler := tint.NewHandler(os.Stdout, &tint.Options{
		AddSource:   true,
		Level:       slog.LevelDebug,
		TimeFormat:  time.StampMilli,
		NoColor:     false,
		ReplaceAttr: nil,
	})

	return slog.New(handler)
}

func authFn(
	ctx context.Context,
	input *openapi3filter.AuthenticationInput,
) error {
	_, ok := ctx.Value(oapi.GinContextKey).(*gin.Context)
	if !ok {
		return &oapi.AuthenticatorError{
			Scheme:  input.SecuritySchemeName,
			Code:    "unauthorized",
			Message: "unable to get context",
		}
	}

	return &oapi.AuthenticatorError{
		Scheme:  input.SecuritySchemeName,
		Code:    "unauthorized",
		Message: "your access token is invalid",
	}
}

func setupRouter(logger *slog.Logger) (*gin.Engine, error) {
	ctrl := controller.NewController()
	handler := api.NewStrictHandlerWithOptions(ctrl, nil, api.StrictGinServerOptions{
		RequestErrorHandlerFunc:  oapi.RecordRequestError,
		HandlerErrorFunc:         oapi.RecordInternalError,
		ResponseErrorHandlerFunc: oapi.RecordInternalError,
	})

	swagger, err := api.GetSpec()
	if err != nil {
		return nil, fmt.Errorf("loading OpenAPI schema: %w", err)
	}

	router, mw, err := oapi.NewRouter(
		swagger,
		apiPrefix,
		authFn,
		middleware.CORSOptions{
			AllowOriginFunc:                      nil,
			AllowedOrigins:                       []string{"http://localhost:8080"},
			AllowedMethods:                       []string{http.MethodGet, http.MethodPost},
			AllowHeadersFunc:                     nil,
			AllowedHeaders:                       nil,
			ExposedHeaders:                       nil,
			AllowCredentials:                     false,
			MaxAge:                               "",
			UnsafeAllowAllOriginsWithCredentials: false,
		},
		logger,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create oapi router: %w", err)
	}

	api.RegisterHandlersWithOptions(
		router,
		handler,
		api.GinServerOptions{
			BaseURL:      apiPrefix,
			Middlewares:  []api.MiddlewareFunc{mw},
			ErrorHandler: oapi.RecordError,
		},
	)

	return router, nil
}

func run(ctx context.Context) error {
	logger := getLogger()

	router, err := setupRouter(logger) //nolint:contextcheck
	if err != nil {
		return err
	}

	server := &http.Server{ //nolint:exhaustruct
		Addr:              ":8080",
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second, //nolint:mnd
	}

	if err := server.ListenAndServe(); err != nil {
		logger.ErrorContext(ctx, "server failed", slog.String("error", err.Error()))
	}

	return nil
}

func main() {
	if err := run(context.Background()); err != nil {
		panic(err)
	}
}
