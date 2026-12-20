package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/auth/go/api"
)

func TestUserinfoResponseIncludesCustomClaims(t *testing.T) {
	t.Parallel()

	const claim = "https://hasura.io/jwt/claims"

	claims := map[string]any{"x-hasura-default-role": "user"}
	body := api.OAuth2UserinfoResponse{
		Sub:                  "user-id",
		AdditionalProperties: map[string]any{claim: claims},
	}

	tests := []struct {
		method string
		visit  func(http.ResponseWriter) error
	}{
		{http.MethodGet, api.Oauth2UserinfoGet200JSONResponse(body).VisitOauth2UserinfoGetResponse},
		{
			http.MethodPost,
			api.Oauth2UserinfoPost200JSONResponse(body).VisitOauth2UserinfoPostResponse,
		},
	}
	for _, tt := range tests {
		t.Run(tt.method, func(t *testing.T) {
			t.Parallel()

			rec := httptest.NewRecorder()
			if err := tt.visit(rec); err != nil {
				t.Fatalf("writing userinfo response: %v", err)
			}

			var got map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("decoding userinfo response: %v", err)
			}

			want := map[string]any{"sub": body.Sub, claim: claims}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("userinfo response (-want +got):\n%s", diff)
			}
		})
	}
}
