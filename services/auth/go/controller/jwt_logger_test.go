package controller_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/golang-jwt/jwt/v5"
	"github.com/nhost/nhost/internal/lib/oapi"
	oapimw "github.com/nhost/nhost/internal/lib/oapi/middleware"
	"github.com/nhost/nhost/services/auth/go/controller"
	"github.com/nhost/nhost/services/auth/go/tokenpurpose"
)

// TestMiddlewareFuncLogsThroughRequestLogger checks that authentication
// failures are logged through the request logger carried by the context, so
// they keep the request and service attributes that logger holds.
func TestMiddlewareFuncLogsThroughRequestLogger(t *testing.T) {
	t.Parallel()

	signingGetter, err := controller.NewJWTGetter(
		jwtSecret, time.Hour, nil, controller.ElevationConfig{}, nil, "hasura-auth", "",
	)
	if err != nil {
		t.Fatalf("failed to create signing jwt getter: %v", err)
	}

	subjectlessToken, err := signingGetter.SignTokenWithClaims(
		jwt.MapClaims{},
		time.Now().Add(time.Minute),
		tokenpurpose.Session,
	)
	if err != nil {
		t.Fatalf("failed to sign subjectless token: %v", err)
	}

	cases := []struct {
		name        string
		elevation   controller.ElevationConfig
		token       string
		scheme      string
		wantLevel   string
		wantMessage string
	}{
		{
			name:        "unsupported security scheme",
			elevation:   controller.ElevationConfig{},
			token:       subjectlessToken,
			scheme:      "UnknownScheme",
			wantLevel:   "ERROR",
			wantMessage: "security scheme accepts no token purpose",
		},
		{
			name:        "invalid token",
			elevation:   controller.ElevationConfig{},
			token:       "not-a-jwt",
			scheme:      "BearerAuth",
			wantLevel:   "WARN",
			wantMessage: "error validating JWT",
		},
		{
			name:        "elevated claim verification error",
			elevation:   controller.ElevationConfig{Mode: "required"},
			token:       subjectlessToken,
			scheme:      "BearerAuthElevated",
			wantLevel:   "WARN",
			wantMessage: "error verifying elevated claim",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			jwtGetter, err := controller.NewJWTGetter(
				jwtSecret, time.Hour, nil, tc.elevation, nil, "hasura-auth", "",
			)
			if err != nil {
				t.Fatalf("failed to create jwt getter: %v", err)
			}

			var logBuffer bytes.Buffer

			logger := slog.New(slog.NewJSONHandler(&logBuffer, nil)).With(
				slog.String("service", "auth"),
			)
			ctx := oapimw.LoggerToContext(context.Background(), logger)

			input := &openapi3filter.AuthenticationInput{
				RequestValidationInput: &openapi3filter.RequestValidationInput{
					Request: &http.Request{
						Header: http.Header{"Authorization": []string{"Bearer " + tc.token}},
					},
					Route: &routers.Route{Path: "/user/password"},
				},
				SecuritySchemeName: tc.scheme,
			}

			var authErr *oapi.AuthenticatorError
			if err := jwtGetter.MiddlewareFunc(ctx, input); !errors.As(err, &authErr) {
				t.Fatalf("MiddlewareFunc() err = %v; want *oapi.AuthenticatorError", err)
			}

			var logRecord struct {
				Level   string `json:"level"`
				Message string `json:"msg"`
				Service string `json:"service"`
			}
			if err := json.Unmarshal(bytes.TrimSpace(logBuffer.Bytes()), &logRecord); err != nil {
				t.Fatalf("failed to decode request log record %q: %v", logBuffer.String(), err)
			}

			if logRecord.Level != tc.wantLevel {
				t.Errorf("log level = %q; want %q", logRecord.Level, tc.wantLevel)
			}

			if logRecord.Message != tc.wantMessage {
				t.Errorf("log message = %q; want %q", logRecord.Message, tc.wantMessage)
			}

			if logRecord.Service != "auth" {
				t.Errorf("log service = %q; want auth", logRecord.Service)
			}
		})
	}
}
