package middleware_test

import (
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/internal/lib/oapi/middleware"
	"github.com/nhost/nhost/internal/lib/oapi/middleware/mock"
	"go.uber.org/mock/gomock"
)

func TestSessionContext(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	want := &middleware.SessionVariables{
		Role:      "editor",
		Variables: map[string]any{"x-hasura-role": "editor"},
	}

	withSession := middleware.SessionToContext(ctx, want)
	if middleware.SessionFromContext(ctx) != nil {
		t.Fatal("unexpected session on parent context")
	}

	if got := middleware.SessionFromContext(withSession); got != want {
		t.Fatalf("expected stored session, got %+v", got)
	}
}

func TestExtractSession(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		adminSecret string
		headers     http.Header
		expected    *middleware.SessionVariables
	}{
		{
			name:        "valid admin secret",
			adminSecret: "my-admin-secret",
			headers: http.Header{
				"X-Hasura-Admin-Secret": {"my-admin-secret"},
			},
			expected: &middleware.SessionVariables{
				Role:          "admin",
				Variables:     map[string]any{"x-hasura-role": "admin"},
				IsAdminSecret: true,
			},
		},
		{
			name:        "admin secret with role override",
			adminSecret: "my-admin-secret",
			headers: http.Header{
				"X-Hasura-Admin-Secret": {"my-admin-secret"},
				"X-Hasura-Role":         {"editor"},
			},
			expected: &middleware.SessionVariables{
				Role:          "editor",
				Variables:     map[string]any{"x-hasura-role": "editor"},
				IsAdminSecret: true,
			},
		},
		{
			name:        "admin secret with extra session variables",
			adminSecret: "my-admin-secret",
			headers: http.Header{
				"X-Hasura-Admin-Secret": {"my-admin-secret"},
				"X-Hasura-User-Id":      {"user-456"},
			},
			expected: &middleware.SessionVariables{
				Role: "admin",
				Variables: map[string]any{
					"x-hasura-role":    "admin",
					"x-hasura-user-id": "user-456",
				},
				IsAdminSecret: true,
			},
		},
		{
			name:        "invalid admin secret",
			adminSecret: "my-admin-secret",
			headers: http.Header{
				"X-Hasura-Admin-Secret": {"wrong-secret"},
			},
			expected: &middleware.SessionVariables{
				Role:      "public",
				Variables: map[string]any{"x-hasura-role": "public"},
			},
		},
		{
			name:        "empty admin secret does not match empty header",
			adminSecret: "",
			headers:     http.Header{},
			expected: &middleware.SessionVariables{
				Role:      "public",
				Variables: map[string]any{"x-hasura-role": "public"},
			},
		},
		{
			name:        "empty admin secret does not match empty header value",
			adminSecret: "",
			headers: http.Header{
				"X-Hasura-Admin-Secret": {""},
			},
			expected: &middleware.SessionVariables{
				Role:      "public",
				Variables: map[string]any{"x-hasura-role": "public"},
			},
		},
		{
			name: "no-op authenticator ignores bearer token and role override",
			headers: http.Header{
				"Authorization": {"Bearer anything"},
				"X-Hasura-Role": {"editor"},
			},
			expected: &middleware.SessionVariables{
				Role:      "public",
				Variables: map[string]any{"x-hasura-role": "public"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			session, err := middleware.ExtractSession(
				tt.adminSecret,
				middleware.NewNoOpJWTAuthenticator(),
				tt.headers,
			)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if diff := cmp.Diff(tt.expected, session); diff != "" {
				t.Errorf("session mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestExtractSessionAdminPrecedence(t *testing.T) {
	t.Parallel()

	// No calls to the authenticator are expected, even with a token present.
	auth := mock.NewMockJWTAuthenticator(gomock.NewController(t))

	session, err := middleware.ExtractSession("my-admin-secret", auth, http.Header{
		"X-Hasura-Admin-Secret": {"my-admin-secret"},
		"Authorization":         {"Bearer signed"},
	})
	if err != nil {
		t.Fatal(err)
	}

	want := &middleware.SessionVariables{
		Role:          "admin",
		Variables:     map[string]any{"x-hasura-role": "admin"},
		IsAdminSecret: true,
	}
	if diff := cmp.Diff(want, session); diff != "" {
		t.Errorf("session mismatch (-want +got):\n%s", diff)
	}
}

func TestExtractSessionWithMockJWT(t *testing.T) {
	t.Parallel()

	expiresAt := time.Unix(1893456000, 0).UTC()
	tests := []struct {
		name        string
		defaultRole string
		override    string
		wantRole    string
	}{
		{name: "JWT success", defaultRole: "user", wantRole: "user"},
		{
			name:        "JWT with role override",
			defaultRole: "user",
			override:    "editor",
			wantRole:    "editor",
		},
		{name: "admin JWT does not set IsAdminSecret", defaultRole: "admin", wantRole: "admin"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			headers := http.Header{"Authorization": {"Bearer signed"}}
			if tt.override != "" {
				headers.Set("X-Hasura-Role", tt.override)
			}

			variables := map[string]any{
				"x-hasura-role":          tt.wantRole,
				"x-hasura-allowed-roles": []any{tt.defaultRole, "editor"},
				"x-hasura-default-role":  tt.defaultRole,
				"x-hasura-user-id":       "123",
			}
			auth := mock.NewMockJWTAuthenticator(gomock.NewController(t))
			auth.EXPECT().AuthenticateWithExpiration(headers, tt.override).
				Return(&middleware.SessionResult{Role: tt.wantRole, Variables: maps.Clone(variables)}, &expiresAt, nil)

			session, err := middleware.ExtractSession("my-admin-secret", auth, headers)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			want := &middleware.SessionVariables{
				Role:      tt.wantRole,
				Variables: variables,
				ExpiresAt: &expiresAt,
			}
			if diff := cmp.Diff(want, session); diff != "" {
				t.Errorf("session mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

var (
	errInvalidSignature = errors.New("invalid token signature")
	errExpiredToken     = errors.New("expired token")
)

func TestExtractSessionJWTError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
	}{
		{name: "invalid token", err: errInvalidSignature},
		{name: "expired token", err: errExpiredToken},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			headers := http.Header{"Authorization": {"Bearer rejected"}}
			auth := mock.NewMockJWTAuthenticator(gomock.NewController(t))
			auth.EXPECT().AuthenticateWithExpiration(headers, "").Return(nil, nil, tt.err)

			session, err := middleware.ExtractSession("", auth, headers)
			if session != nil || !errors.Is(err, tt.err) ||
				err.Error() != "jwt authentication: "+tt.err.Error() {
				t.Fatalf(
					"expected wrapped authenticator error and no session, got %+v, %v",
					session,
					err,
				)
			}
		})
	}
}

func TestNoOpJWTAuthenticator_Authenticate(t *testing.T) {
	t.Parallel()

	auth := middleware.NewNoOpJWTAuthenticator()

	result, err := auth.Authenticate(http.Header{
		"Authorization": {"Bearer anything"},
	}, "editor")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result != nil {
		t.Errorf("expected nil result, got %+v", result)
	}
}

func TestSessionMiddleware(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		headers    http.Header
		jwtErr     error
		wantStatus int
		wantBody   string
	}{
		{
			name:       "success sets session in context",
			headers:    http.Header{"X-Hasura-Admin-Secret": {"admin-secret"}},
			wantStatus: http.StatusOK,
			wantBody:   `{"role":"admin"}`,
		},
		{
			name:       "JWT failure aborts with 401",
			headers:    http.Header{"Authorization": {"Bearer invalid"}},
			jwtErr:     errInvalidSignature,
			wantStatus: http.StatusUnauthorized,
			wantBody:   `{"error":"authentication failed"}`,
		},
		{
			name:       "no credentials falls through to public",
			headers:    http.Header{},
			wantStatus: http.StatusOK,
			wantBody:   `{"role":"public"}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			auth := mock.NewMockJWTAuthenticator(gomock.NewController(t))
			if tt.headers.Get("X-Hasura-Admin-Secret") == "" {
				auth.EXPECT().AuthenticateWithExpiration(tt.headers, "").Return(nil, nil, tt.jwtErr)
			}

			router := gin.New()
			router.Use(middleware.Session("admin-secret", auth))
			router.GET("/test", func(ctx *gin.Context) {
				if tt.wantStatus == http.StatusUnauthorized {
					t.Fatal("failed authentication reached handler")
				}

				session := middleware.SessionFromContext(ctx.Request.Context())
				if session == nil {
					t.Fatal("missing session")
				}

				ctx.JSON(http.StatusOK, gin.H{"role": session.Role})
			})

			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			req.Header = tt.headers
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)

			if w.Code != tt.wantStatus || w.Body.String() != tt.wantBody {
				t.Fatalf("got %d %s, want %d %s", w.Code, w.Body, tt.wantStatus, tt.wantBody)
			}
		})
	}
}
