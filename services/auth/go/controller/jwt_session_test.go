package controller_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/go-cmp/cmp"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	oapimw "github.com/nhost/nhost/internal/lib/oapi/middleware"
	"github.com/nhost/nhost/services/auth/go/api"
	"github.com/nhost/nhost/services/auth/go/controller"
	"github.com/nhost/nhost/services/auth/go/controller/mock"
	"github.com/nhost/nhost/services/auth/go/sql"
	"github.com/nhost/nhost/services/auth/go/tokenpurpose"
	"go.uber.org/mock/gomock"
)

func TestSessionFromVerifiedToken(t *testing.T) {
	t.Parallel()

	getter := newAudienceGetter(t, "")
	userID := uuid.NewString()
	exp := time.Now().Add(time.Hour).Truncate(time.Second)

	const namespace = "https://hasura.io/jwt/claims"

	for _, tc := range []struct {
		name    string
		purpose tokenpurpose.Purpose
		legacy  bool
		role    string
	}{
		{name: "session", purpose: tokenpurpose.Session, role: "user"},
		{name: "legacy session", purpose: tokenpurpose.Session, legacy: true, role: "user"},
		{name: "anonymous", purpose: tokenpurpose.Session, role: "anonymous"},
		{name: "no default role", purpose: tokenpurpose.Session},
		{name: "OAuth2", purpose: tokenpurpose.OAuth2AccessToken},
		{name: "legacy OAuth2", purpose: tokenpurpose.OAuth2AccessToken, legacy: true},
		{name: "provider state", purpose: tokenpurpose.ProviderState},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			custom := map[string]any{
				"x-hasura-role":              "admin",
				"x-hasura-user-id":           uuid.NewString(),
				"X-Hasura-User-Id":           uuid.NewString(),
				"x-hasura-user-is-anonymous": strconv.FormatBool(tc.role == "anonymous"),
			}
			if tc.role != "" {
				custom["x-hasura-default-role"] = tc.role
			}

			claims := jwt.MapClaims{"sub": userID, namespace: custom}
			if tc.purpose == tokenpurpose.OAuth2AccessToken {
				claims["aud"], claims["scope"] = "client", "openid"
			}

			signAs := tc.purpose
			if tc.legacy {
				signAs = tokenpurpose.OIDCIDToken // Legacy tokens used typ JWT.
			}

			signed, err := getter.SignTokenWithClaims(claims, exp, signAs)
			if err != nil {
				t.Fatal(err)
			}

			token, err := getter.Validate(signed, tc.purpose)
			if err != nil {
				t.Fatal(err)
			}

			ctx := getter.ToContext(t.Context(), token)
			if raw, ok := getter.FromContext(ctx); !ok || raw != token {
				t.Fatal("verified token missing from context")
			}

			var want *oapimw.SessionVariables
			if tc.purpose == tokenpurpose.Session {
				variables := maps.Clone(custom)
				variables["x-hasura-role"] = tc.role
				variables["x-hasura-user-id"] = userID
				want = &oapimw.SessionVariables{
					Role: tc.role, Variables: variables, ExpiresAt: &exp, IsAdminSecret: false,
				}
			}

			if diff := cmp.Diff(want, oapimw.SessionFromContext(ctx)); diff != "" {
				t.Errorf("session (-want +got):\n%s", diff)
			}

			parsed, _ := token.Claims.(jwt.MapClaims)
			if diff := cmp.Diff(custom, parsed[namespace]); diff != "" {
				t.Errorf("mutated claims (-want +got):\n%s", diff)
			}
		})
	}
}

func TestOAuth2AccessTokenRoutes(t *testing.T) {
	t.Parallel()

	userID := uuid.New()
	ctrl, getter := getController(t, gomock.NewController(t), getConfigOAuth2Enabled,
		func(ctrl *gomock.Controller) controller.DBClient {
			db := mock.NewMockDBClient(ctrl)
			db.EXPECT().GetUser(gomock.Cond(func(ctx context.Context) bool {
				return oapimw.SessionFromContext(ctx) == nil
			}), userID).Return(getSigninUser(userID), nil)

			return db
		})

	signed := signTestToken(t, getter, userID, tokenpurpose.OAuth2AccessToken, map[string]any{
		"scope": "openid", "client_id": "client", "sid": "session", "jti": "token",
	})

	for _, tc := range []struct {
		path   string
		status int
		body   string
	}{
		{"/oauth2/userinfo", http.StatusOK, `{"sub":"` + userID.String() + `"}`},
		{"/user", http.StatusUnauthorized, `{"error":"unauthorized","reason":"invalid or expired token","securityScheme":"BearerAuth"}`},
	} {
		t.Run(tc.path, func(t *testing.T) {
			t.Parallel()

			var logs bytes.Buffer

			router := newLoggedAuthRouter(
				t,
				getter,
				slog.New(slog.NewJSONHandler(&logs, nil)),
				ctrl,
			)

			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.Header.Set("Authorization", "Bearer "+signed)

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != tc.status || strings.TrimSpace(rec.Body.String()) != tc.body {
				t.Errorf("got %d: %s, want %d: %s", rec.Code, rec.Body, tc.status, tc.body)
			}

			if tc.status == http.StatusOK {
				var record struct {
					JWT map[string]string `json:"jwt"`
				}
				if err := json.Unmarshal(logs.Bytes(), &record); err != nil {
					t.Fatal(err)
				}

				want := map[string]string{"client_id": "client", "sid": "session", "jti": "token"}
				if diff := cmp.Diff(want, record.JWT); diff != "" {
					t.Errorf("completion log JWT (-want +got):\n%s", diff)
				}
			}
		})
	}
}

func TestPublicAndOptionalAuthRoutes(t *testing.T) {
	t.Parallel()

	mocks := gomock.NewController(t)
	db := mock.NewMockDBClient(mocks)
	ctrl, getter := getController(t, mocks, getConfigOAuth2Enabled,
		func(*gomock.Controller) controller.DBClient { return db }, withElevationMode("disabled"))
	router := newLoggedAuthRouter(t, getter, slog.New(slog.DiscardHandler), ctrl)
	userID := uuid.New()

	expired, err := getter.SignTokenWithClaims(
		jwt.MapClaims{"sub": userID.String()},
		time.Now().Add(-time.Hour),
		tokenpurpose.Session,
	)
	if err != nil {
		t.Fatal(err)
	}

	oauth := signTestToken(t, getter, userID, tokenpurpose.OAuth2AccessToken, nil)
	headers := map[string]string{
		"expired": "Bearer " + expired,
		"OAuth2":  "Bearer " + oauth,
		"garbage": "Bearer garbage",
		"basic":   "Basic Y2xpZW50OnRlc3Q=",
	}
	anonymous := gomock.Cond(
		func(ctx context.Context) bool { return oapimw.SessionFromContext(ctx) == nil },
	)
	db.EXPECT().
		GetUserByRefreshTokenHash(anonymous, gomock.Any()).
		Return(sql.AuthUser{}, pgx.ErrNoRows).
		Times(len(headers))
	db.EXPECT().
		GetUserByEmail(anonymous, sql.Text("user@example.com")).
		Return(sql.AuthUser{}, pgx.ErrNoRows).
		Times(len(headers))
	db.EXPECT().
		GetUserByTicket(anonymous, sql.Text("passwordReset:test")).
		Return(sql.AuthUser{}, pgx.ErrNoRows).
		Times(len(headers))

	const invalidRequest = `{"error":"invalid-request","message":"The request payload is incorrect","status":400}`
	for _, tc := range []struct {
		path, body string
		status     int
		response   string
	}{
		{
			"/token", `{"refreshToken":"` + uuid.NewString() + `"}`, http.StatusUnauthorized,
			`{"error":"invalid-refresh-token","message":"Invalid or expired refresh token","status":401}`,
		},
		{
			"/signin/email-password", `{"email":"user@example.com","password":"test"}`, http.StatusUnauthorized,
			`{"error":"invalid-email-password","message":"Incorrect email or password","status":401}`,
		},
		{
			"/oauth2/token", "grant_type=refresh_token", http.StatusBadRequest,
			`{"error":"invalid_request","error_description":"Missing refresh_token"}`,
		},
		{
			"/user/password", `{"newPassword":"test","ticket":"passwordReset:test"}`, http.StatusUnauthorized,
			`{"error":"invalid-ticket","message":"Invalid ticket","status":401}`,
		},
		{"/signout", `{"all":true}`, http.StatusBadRequest, invalidRequest},
		{"/token/verify", `{}`, http.StatusBadRequest, invalidRequest},
	} {
		for name, header := range headers {
			t.Run(tc.path+"/"+name, func(t *testing.T) {
				t.Parallel()

				req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
				req.Header.Set("Authorization", header)
				req.Header.Set("Content-Type", "application/json")

				if tc.path == "/oauth2/token" {
					req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				}

				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)

				if rec.Code != tc.status || strings.TrimSpace(rec.Body.String()) != tc.response {
					t.Errorf("got %d: %s, want %d: %s", rec.Code, rec.Body, tc.status, tc.response)
				}
			})
		}
	}
}

func TestSessionIdentityErrors(t *testing.T) {
	t.Parallel()

	invalid := controller.ErrorResponse{
		Status:  http.StatusBadRequest,
		Error:   api.InvalidRequest,
		Message: "The request payload is incorrect",
	}

	missing := controller.ErrorResponse{
		Status:  http.StatusInternalServerError,
		Error:   api.InternalServerError,
		Message: "Internal server error",
	}
	for _, tc := range []struct {
		name           string
		missingSession bool
		wantRequired   controller.ErrorResponse
	}{
		{"missing session", true, missing},
		{"invalid subject", false, invalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctrl, getter := getController(
				t,
				gomock.NewController(t),
				getConfig,
				func(ctrl *gomock.Controller) controller.DBClient { return mock.NewMockDBClient(ctrl) },
				withIDTokenValidatorProviders(getTestIDTokenValidatorProviders()),
			)

			claims := map[string]any{
				"https://hasura.io/jwt/claims": map[string]any{
					"x-hasura-user-is-anonymous": "true", "x-hasura-user-id": uuid.NewString(),
				},
			}
			if !tc.missingSession {
				claims["sub"] = 123
			}

			signed := signTestToken(t, getter, uuid.New(), tokenpurpose.Session, claims)

			token, err := getter.Validate(signed, tokenpurpose.Session)
			if err != nil {
				t.Fatal(err)
			}

			ctx := getter.ToContext(t.Context(), token)
			if tc.missingSession {
				// A raw token alone must not provide an identity to these handlers.
				ctx = oapimw.SessionToContext(ctx, nil)
			}

			check := func(want controller.ErrorResponse, got any, err error) {
				t.Helper()

				if err != nil || got != want {
					t.Errorf("got %+v, %v; want %+v", got, err, want)
				}
			}
			user, err := ctrl.GetUser(ctx, api.GetUserRequestObject{})
			check(invalid, user, err)
			password, err := ctrl.ChangeUserPassword(ctx, api.ChangeUserPasswordRequestObject{
				Body: &api.UserPasswordRequest{NewPassword: "test"},
			})
			check(invalid, password, err)
			email, err := ctrl.DeanonymizeUser(ctx, api.DeanonymizeUserRequestObject{
				Body: &api.UserDeanonymizeRequest{Email: "user@example.com"},
			})
			check(tc.wantRequired, email, err)
			sms, err := ctrl.DeanonymizeUserSms(ctx, api.DeanonymizeUserSmsRequestObject{
				Body: &api.UserDeanonymizeSmsRequest{PhoneNumber: "+1234567890"},
			})
			check(tc.wantRequired, sms, err)

			nonce := "nonce"
			link, err := ctrl.LinkIdToken(ctx, api.LinkIdTokenRequestObject{
				Body: &api.LinkIdTokenRequest{
					Provider: "fake",
					IdToken:  testToken(t, nonce),
					Nonce:    &nonce,
				},
			})
			check(tc.wantRequired, link, err)
		})
	}
}
