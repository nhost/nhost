package integration_test

import (
	"net/http"
	"testing"
	"time"

	gojwt "github.com/golang-jwt/jwt/v5"
	"github.com/google/go-cmp/cmp"
	"github.com/jackc/pgx/v5"
)

//nolint:paralleltest // Both engines write to the same fixture as part of the shared integration stack.
func TestMutationSessionReference(t *testing.T) {
	const (
		userID   = "550e8400-e29b-41d4-a716-446655440001"
		mutation = `mutation { insert_guc_probe_one(object: {note: "x"}) { seen_session } }`
	)

	conn, err := pgx.Connect(t.Context(), getEnvOrDefault("DATABASE_URL", defaultDBURL))
	if err != nil {
		t.Fatalf("connect to fixture database: %v", err)
	}
	defer conn.Close(t.Context())
	defer func() {
		if _, err := conn.Exec(
			t.Context(),
			"TRUNCATE public.guc_probe RESTART IDENTITY",
		); err != nil {
			t.Errorf("reset session probe: %v", err)
		}
	}()

	tests := []struct {
		name    string
		headers http.Header
		want    map[string]any
	}{
		{
			name:    "user JWT",
			headers: http.Header{"Authorization": {"Bearer " + mutationSessionJWT(t, userID)}},
			want: map[string]any{
				"x-hasura-role":              "user",
				"x-hasura-user-id":           userID,
				"x-hasura-user-is-anonymous": "false",
			},
		},
		{
			name:    "admin secret",
			headers: http.Header{"X-Hasura-Admin-Secret": {adminSecret}},
			want:    map[string]any{"x-hasura-role": "admin"},
		},
		{
			name: "admin secret with role override",
			headers: http.Header{
				"X-Hasura-Admin-Secret": {adminSecret},
				"X-Hasura-Role":         {"user"},
				"X-Hasura-User-Id":      {userID},
			},
			want: map[string]any{"x-hasura-role": "user", "x-hasura-user-id": userID},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := query{Query: mutation}

			hasura, err := makeHTTPQuery(t.Context(), hasuraURL, req, tt.headers)
			if err != nil {
				t.Fatalf("Hasura mutation: %v", err)
			}

			want := map[string]any{"data": map[string]any{
				"insert_guc_probe_one": map[string]any{"seen_session": tt.want},
			}}
			if diff := cmp.Diff(want, hasura); diff != "" {
				t.Errorf("Hasura mutation response (-want +got):\n%s", diff)
			}

			constellation, err := makeHTTPQuery(t.Context(), constellationURL, req, tt.headers)
			if err != nil {
				t.Fatalf("Constellation mutation: %v", err)
			}

			if diff := cmp.Diff(hasura, constellation); diff != "" {
				t.Errorf("mutation responses differ (-Hasura +Constellation):\n%s", diff)
			}
		})
	}
}

func mutationSessionJWT(t *testing.T, userID string) string {
	t.Helper()

	// The default is the local integration key in .secrets.example and the Makefile.
	const defaultSigningKey = "0f987876650b4a085e64594fae9219e7781b17506bec02489ad061fba8cb22db"

	token := gojwt.NewWithClaims(gojwt.SigningMethodHS256, gojwt.MapClaims{
		"exp": gojwt.NewNumericDate(time.Now().Add(time.Hour)),
		"https://hasura.io/jwt/claims": map[string]any{
			"x-hasura-default-role":      "user",
			"x-hasura-allowed-roles":     []string{"user"},
			"x-hasura-user-id":           userID,
			"x-hasura-user-is-anonymous": "false",
		},
	})

	signed, err := token.SignedString(
		[]byte(getEnvOrDefault("INTEGRATION_JWT_SIGNING_KEY", defaultSigningKey)),
	)
	if err != nil {
		t.Fatalf("sign integration JWT: %v", err)
	}

	return signed
}
