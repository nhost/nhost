package controller_test

import (
	"bytes"
	json "encoding/json/v2"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	gojwt "github.com/golang-jwt/jwt/v5"
	"github.com/google/go-cmp/cmp"

	"github.com/nhost/nhost/services/constellation/controller"
	"github.com/nhost/nhost/services/constellation/controller/middleware"
	"github.com/nhost/nhost/services/constellation/internal/jwt"
	"github.com/nhost/nhost/services/constellation/internal/jwt/jwtconfig"
	"github.com/nhost/nhost/services/constellation/internal/lib/testdb"
	"github.com/nhost/nhost/services/constellation/metadata"
)

const mutationSessionDDL = `
CREATE TABLE session_probe (
    id serial PRIMARY KEY,
    note text,
    seen_session jsonb,
    backend_pid integer NOT NULL DEFAULT pg_backend_pid()
);
CREATE VIEW session_state AS
    SELECT pg_backend_pid() AS backend_pid,
           nullif(current_setting('hasura.user', true), '')::jsonb AS seen_session;

CREATE FUNCTION capture_mutation_session() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.seen_session := nullif(current_setting('hasura.user', true), '')::jsonb;
    IF TG_OP = 'UPDATE' AND NEW.seen_session->>'x-hasura-role' = 'user' THEN
        RAISE EXCEPTION 'user update rejected by session trigger';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER capture_mutation_session BEFORE INSERT OR UPDATE ON session_probe
    FOR EACH ROW EXECUTE FUNCTION capture_mutation_session();`

//nolint:paralleltest,tparallel // Run requests in order against one pool and verify rollback against earlier writes.
func TestPostgresMutationSessionsHTTP(t *testing.T) {
	t.Parallel()

	pool := testdb.NewPostgres(
		t,
		mutationSessionDDL,
		`INSERT INTO session_probe(note) VALUES ('seed')`,
	)

	ctrl, err := newComputedController(
		t,
		mutationSessionMetadata(pool.Config().ConnConfig.ConnString()),
		true,
	)
	if err != nil {
		t.Fatal(err)
	}

	auth, token := newMutationSessionJWT(t)
	router := gin.New()
	router.Use(middleware.Session(testAdminSecret, auth))
	router.POST("/graphql", ctrl.HandlerPost)

	tests := []struct {
		name    string
		headers http.Header
		want    map[string]any
	}{
		{
			name: "JWT",
			headers: http.Header{
				"Authorization":    {"Bearer " + token},
				"X-Hasura-User-Id": {"ignored"},
			},
			want: map[string]any{
				"x-hasura-role": "user", "x-hasura-user-id": "jwt-user",
				"x-hasura-user-is-anonymous": "false",
			},
		},
		{
			name:    "admin secret",
			headers: http.Header{"X-Hasura-Admin-Secret": {testAdminSecret}},
			want:    map[string]any{"x-hasura-role": "admin"},
		},
		{
			name: "admin secret with role override",
			headers: http.Header{
				"X-Hasura-Admin-Secret": {testAdminSecret},
				"X-Hasura-Access-Key":   {"legacy credential"},
				"X-Hasura-Role":         {"user"},
				"X-Hasura-User-Id":      {`user'"\id`},
			},
			want: map[string]any{"x-hasura-role": "user", "x-hasura-user-id": `user'"\id`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := runMutationSessionRequest(t, router, tt.headers, `mutation {
				first: insert_session_probe_one(object:{note:"first"}) { seen_session }
				second: insert_session_probe_one(object:{note:"second"}) { seen_session }
			}`)

			want := map[string]any{"data": map[string]any{
				"first":  map[string]any{"seen_session": tt.want},
				"second": map[string]any{"seen_session": tt.want},
			}}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Fatalf("mutation response (-want +got): %s", diff)
			}
		})
	}

	t.Run("query on the same connection does not see either session", func(t *testing.T) {
		assertMutationSessionIsolation(t, router, token)
	})

	t.Run("trigger rejection rolls back earlier mutation fields", func(t *testing.T) {
		got := runMutationSessionRequest(
			t,
			router,
			http.Header{"Authorization": {"Bearer " + token}},
			`mutation {
				insert_session_probe_one(object:{note:"rolled back"}) { seen_session }
				update_session_probe(where:{id:{_eq:1}}, _set:{note:"changed"}) { affected_rows }
			}`,
		)
		assertMutationSessionTriggerRejection(t, got)

		var (
			note       string
			rolledBack int
		)
		if err := pool.QueryRow(t.Context(), `SELECT note,
		    (SELECT count(*) FROM session_probe WHERE note = 'rolled back')
		    FROM session_probe WHERE id = 1`).Scan(&note, &rolledBack); err != nil {
			t.Fatal(err)
		}

		if note != "seed" || rolledBack != 0 {
			t.Fatalf(
				"mutation did not roll back: seed note = %q, extra rows = %d",
				note,
				rolledBack,
			)
		}
	})
}

func assertMutationSessionIsolation(t *testing.T, router http.Handler, token string) {
	t.Helper()

	mutation := runMutationSessionRequest(
		t,
		router,
		http.Header{"X-Hasura-Admin-Secret": {testAdminSecret}},
		`mutation { insert_session_probe_one(object:{note:"committed"}) { backend_pid } }`,
	)
	data, _ := mutation["data"].(map[string]any)
	inserted, _ := data["insert_session_probe_one"].(map[string]any)

	backendPID, ok := inserted["backend_pid"].(float64)
	if !ok || mutation["errors"] != nil {
		t.Fatalf("expected the committed mutation's PostgreSQL backend PID: %v", mutation)
	}

	// The requests are serial. Assert reuse so an idle connection without a
	// prior mutation cannot make the isolation check pass by accident.
	got := runMutationSessionRequest(
		t,
		router,
		http.Header{"Authorization": {"Bearer " + token}},
		`query { session_state { backend_pid seen_session } }`,
	)

	want := map[string]any{"data": map[string]any{
		"session_state": []any{map[string]any{"backend_pid": backendPID, "seen_session": nil}},
	}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("expected no session on the mutation's connection (-want +got): %s", diff)
	}
}

func assertMutationSessionTriggerRejection(t *testing.T, response map[string]any) {
	t.Helper()

	errs, ok := response["errors"].([]any)
	if !ok || len(errs) != 1 || response["data"] != nil {
		t.Fatalf("expected one error and no data: %v", response)
	}

	first, _ := errs[0].(map[string]any)

	message, _ := first["message"].(string)
	if !strings.Contains(message, "user update rejected by session trigger") {
		t.Fatalf("expected the trigger to reject the mutation: %v", response)
	}
}

func mutationSessionMetadata(connString string) *metadata.Metadata {
	md := &metadata.Metadata{Databases: []metadata.DatabaseMetadata{{
		Name: "default",
		Kind: "postgres",
		Tables: []metadata.TableMetadata{{
			Table: metadata.TableSource{Schema: "public", Name: "session_probe"},
			SelectPermissions: []metadata.SelectPermission{{
				Role: "user", Permission: metadata.SelectPermissionConfig{
					Columns: []string{"id", "seen_session"}, Filter: map[string]any{},
				},
			}},
			InsertPermissions: []metadata.InsertPermission{{
				Role: "user", Permission: metadata.InsertPermissionConfig{
					Columns: []string{"note"}, Check: map[string]any{},
				},
			}},
			UpdatePermissions: []metadata.UpdatePermission{{
				Role: "user", Permission: metadata.UpdatePermissionConfig{
					Columns: []string{"note"}, Filter: map[string]any{}, Check: map[string]any{},
				},
			}},
		}, {
			Table: metadata.TableSource{Schema: "public", Name: "session_state"},
			SelectPermissions: []metadata.SelectPermission{{
				Role: "user", Permission: metadata.SelectPermissionConfig{
					Columns: []string{"backend_pid", "seen_session"}, Filter: map[string]any{},
				},
			}},
		}},
	}}}
	md.Databases[0].Configuration.ConnectionInfo.DatabaseURL = metadata.EnvString(connString)

	return md
}

func newMutationSessionJWT(t *testing.T) (*jwt.Authenticator, string) {
	t.Helper()

	const testSigningKey = "test-hmac-key-for-mutation-sessions"

	auth, err := jwt.NewAuthenticator(t.Context(), jwtconfig.Config{Secrets: []jwtconfig.Secret{
		{Type: jwtconfig.AlgorithmHS256, Key: testSigningKey},
	}}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(auth.Close)

	token := gojwt.NewWithClaims(gojwt.SigningMethodHS256, gojwt.MapClaims{
		"exp": gojwt.NewNumericDate(time.Now().Add(time.Hour)),
		jwtconfig.DefaultClaimsNamespace: map[string]any{
			"x-hasura-default-role":      "user",
			"x-hasura-allowed-roles":     []string{"user"},
			"X-Hasura-User-Id":           "jwt-user",
			"x-hasura-user-is-anonymous": "false",
		},
	})

	signed, err := token.SignedString([]byte(testSigningKey))
	if err != nil {
		t.Fatal(err)
	}

	return auth, signed
}

func runMutationSessionRequest(
	t *testing.T, router http.Handler, headers http.Header, query string,
) map[string]any {
	t.Helper()

	body, err := json.Marshal(controller.GraphQLRequest{Query: query})
	if err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		"/graphql",
		bytes.NewReader(body),
	)
	request.Header = headers.Clone()
	request.Header.Set("Content-Type", "application/json")

	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("HTTP %d: %s", response.Code, response.Body)
	}

	return readJSONBody(t, response)
}
