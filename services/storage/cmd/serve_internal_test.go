package cmd

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	oapimw "github.com/nhost/nhost/internal/lib/oapi/middleware"
	"github.com/nhost/nhost/services/storage/api"
	"github.com/nhost/nhost/services/storage/controller"
	"github.com/nhost/nhost/services/storage/controller/mock"
	"go.uber.org/mock/gomock"
)

func newTestServer(t *testing.T, secret string) (http.Handler, *mock.MockMetadataStorage) {
	t.Helper()

	cmd := CommandServe()
	if err := cmd.Set(flagHasuraAdminSecret, secret); err != nil {
		t.Fatalf("setting admin secret: %v", err)
	}

	ctrl := gomock.NewController(t)
	metadata := mock.NewMockMetadataStorage(ctrl)

	server, _, err := getServer(
		cmd,
		metadata,
		mock.NewMockContentStorage(ctrl),
		nil,
		slog.New(slog.DiscardHandler),
	)
	if err != nil {
		t.Fatalf("creating server: %v", err)
	}

	return server.Handler, metadata
}

func TestGetServerAdminOperations(t *testing.T) {
	t.Parallel()

	const unauthorized = `{"error":"unauthorized","reason":"invalid credentials","securityScheme":"X-Hasura-Admin-Secret"}`

	tests := []struct {
		name       string
		secret     string
		header     *string
		role       string
		wantStatus int
	}{
		{"valid secret", "configured", new("configured"), "", http.StatusOK},
		{"impersonated role", "configured", new("configured"), "user", http.StatusOK},
		{"missing header", "configured", nil, "", http.StatusUnauthorized},
		{"wrong secret", "configured", new("wrong"), "admin", http.StatusUnauthorized},
		{"unset secret and missing header", "", nil, "", http.StatusUnauthorized},
		{"unset secret and empty header", "", new(""), "", http.StatusUnauthorized},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			router, metadata := newTestServer(t, tt.secret)
			if tt.wantStatus == http.StatusOK {
				metadata.EXPECT().ListFiles(gomock.Any(), gomock.Any()).Return(nil, nil)
			}

			req := httptest.NewRequest(http.MethodPost, "/v1/ops/list-not-uploaded", nil)
			if tt.header != nil {
				req.Header.Set("X-Hasura-Admin-Secret", *tt.header)
			}

			if tt.role != "" {
				req.Header.Set("X-Hasura-Role", tt.role)
			}

			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)

			if response.Code != tt.wantStatus {
				t.Fatalf(
					"status = %d, want %d (body %q)",
					response.Code,
					tt.wantStatus,
					response.Body.String(),
				)
			}

			if tt.wantStatus == http.StatusUnauthorized && response.Body.String() != unauthorized {
				t.Errorf("body = %q, want %q", response.Body.String(), unauthorized)
			}
		})
	}
}

func TestGetServerForwardsFileCredentials(t *testing.T) {
	t.Parallel()

	router, metadata := newTestServer(t, "configured")
	req := httptest.NewRequest(http.MethodGet, "/v1/files/file-id", nil)
	req.Header.Set("Authorization", "Bearer arbitrary")
	req.Header.Set("X-Hasura-Role", "user")
	metadata.EXPECT().GetFileByID(gomock.Any(), "file-id", req.Header.Clone()).
		Do(func(ctx context.Context, _ string, _ http.Header) {
			session := oapimw.SessionFromContext(ctx)
			if session == nil || session.IsAdminSecret || session.Role != "public" {
				t.Error("expected a public session before Hasura validates the bearer token")
			}
		}).
		Return(api.FileMetadata{}, controller.ErrFileNotFound)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)

	if response.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", response.Code, http.StatusNotFound)
	}
}
