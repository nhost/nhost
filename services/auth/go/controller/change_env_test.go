package controller_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/nhost/nhost/services/auth/go/api"
	"github.com/nhost/nhost/services/auth/go/controller"
	"github.com/nhost/nhost/services/auth/go/controller/mock"
	"github.com/nhost/nhost/services/auth/go/sql"
	"go.uber.org/mock/gomock"
)

func TestChangeEnvOAuth2CustomClaims(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, raw, url     string
		status             int
		configured, scoped bool
	}{
		{
			name:       "user only",
			raw:        `[{"key":"name","value":"displayName"}]`,
			url:        "http://graphql",
			status:     200,
			configured: true,
		},
		{
			name:       "grant only",
			raw:        `[{"key":"grant-id","grantValue":"id"}]`,
			url:        "http://graphql",
			status:     200,
			configured: true,
			scoped:     true,
		},
		{
			name:       "intersection",
			raw:        `[{"key":"items","value":"items[*].id","grantValue":"items[*].id"}]`,
			url:        "http://graphql",
			status:     200,
			configured: true,
			scoped:     true,
		},
		{name: "unset", status: 200},
		{name: "empty", raw: "[]", status: 200},
		{name: "null", raw: "null", status: 200},
		{
			name:       "invalid",
			raw:        `[{"key":"items"}]`,
			url:        "http://graphql",
			status:     400,
			configured: true,
			scoped:     true,
		},
		{
			name:       "no URL",
			raw:        `[{"key":"items","grantValue":"id"}]`,
			status:     400,
			configured: true,
			scoped:     true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			db := mock.NewMockDBClient(gomock.NewController(t))
			ctrl, getter := getController(
				t,
				gomock.NewController(t),
				getConfigOAuth2Enabled,
				func(_ *gomock.Controller) controller.DBClient { return db },
			)
			// Start configured so clearing the block must replace the running claimer.
			apply := func(raw, url string) *httptest.ResponseRecorder {
				t.Helper()

				body, err := json.Marshal(
					map[string]string{
						"AUTH_OAUTH2_PROVIDER_ACCESS_TOKEN_CUSTOM_CLAIMS": raw,
						"HASURA_GRAPHQL_GRAPHQL_URL":                      url,
					},
				)
				if err != nil {
					t.Fatal(err)
				}

				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Request = httptest.NewRequest(
					http.MethodPost,
					"/change-env",
					bytes.NewReader(body),
				)
				ctrl.PostChangeEnv(c)

				return w
			}
			if w := apply(
				`[{"key":"grant-id","grantValue":"id"}]`,
				"http://graphql",
			); w.Code != http.StatusOK {
				t.Fatalf("setup status %d: %s", w.Code, w.Body)
			}

			if !getter.OAuth2ClaimsConfigured() || !getter.OAuth2GrantScopedClaims() {
				t.Fatal("setup did not install a grant-scoped claimer")
			}

			requestID := uuid.New()
			db.EXPECT().
				GetOAuth2AuthRequest(t.Context(), requestID).
				Return(sql.AuthOauth2AuthRequest{
					ID:        requestID,
					ClientID:  "client",
					ExpiresAt: sql.TimestampTz(time.Now().Add(time.Hour)),
				}, nil)
			db.EXPECT().
				GetOAuth2ClientByClientID(t.Context(), "client").
				Return(sql.AuthOauth2Client{ClientID: "client"}, nil)

			w := apply(tt.raw, tt.url)
			if w.Code != tt.status {
				t.Fatalf("status %d; want %d: %s", w.Code, tt.status, w.Body)
			}

			response, err := ctrl.Oauth2LoginGet(t.Context(), api.Oauth2LoginGetRequestObject{
				Params: api.Oauth2LoginGetParams{RequestId: requestID},
			})
			if err != nil {
				t.Fatal(err)
			}

			login, ok := response.(api.Oauth2LoginGet200JSONResponse)
			if !ok || login.GrantScopedClaims != tt.scoped {
				t.Fatalf("consent response = %v; want grantScopedClaims %v", response, tt.scoped)
			}

			if getter.OAuth2ClaimsConfigured() != tt.configured ||
				getter.OAuth2GrantScopedClaims() != tt.scoped {
				t.Fatalf(
					"configured/scoped = %v/%v; want %v/%v",
					getter.OAuth2ClaimsConfigured(),
					getter.OAuth2GrantScopedClaims(),
					tt.configured,
					tt.scoped,
				)
			}
		})
	}
}
