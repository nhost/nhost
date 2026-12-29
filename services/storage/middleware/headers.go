package middleware

import (
	"context"
	"net/http"
	"strings"

	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/nhost/nhost/internal/lib/oapi"
	oapimw "github.com/nhost/nhost/internal/lib/oapi/middleware"
)

const HeadersContextKey = "request.headers"

func SessionHeadersFromContext(ctx context.Context) http.Header {
	headers, _ := ctx.Value(HeadersContextKey).(http.Header)

	sessionHeaders := http.Header{}
	if headers == nil {
		return sessionHeaders
	}

	for key, values := range headers {
		if strings.HasPrefix(key, "X-Hasura-") || key == "Authorization" {
			for _, value := range values {
				sessionHeaders.Add(key, value)
			}
		}
	}

	return sessionHeaders
}

func AcceptHeaderFromContext(ctx context.Context) []string {
	headers, _ := ctx.Value(HeadersContextKey).(http.Header)
	if headers == nil {
		return nil
	}

	return headers.Values("Accept")
}

func AuthenticationFunc(adminSecret string) openapi3filter.AuthenticationFunc {
	return func(ctx context.Context,
		input *openapi3filter.AuthenticationInput,
	) error {
		if input.SecuritySchemeName == "X-Hasura-Admin-Secret" {
			// Hasura validates user tokens, so only the admin secret is resolved here.
			session, err := oapimw.ExtractSession(
				adminSecret,
				oapimw.NewNoOpJWTAuthenticator(),
				input.RequestValidationInput.Request.Header,
			)
			if err != nil || !session.IsAdminSecret {
				return &oapi.AuthenticatorError{
					Scheme:  input.SecuritySchemeName,
					Code:    "unauthorized",
					Message: "invalid credentials",
				}
			}
		}

		c := oapi.GetGinContext(ctx)
		c.Set(HeadersContextKey, input.RequestValidationInput.Request.Header)

		return nil
	}
}
