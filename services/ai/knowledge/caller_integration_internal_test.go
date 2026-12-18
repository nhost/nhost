//go:build integration

package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/gqlgo/gqlgenc/clientv2"
	"github.com/nhost/nhost/services/ai/hasura"
	"github.com/nhost/nhost/services/ai/knowledge/knowledgetest"
)

const callerQuery = `query Caller($min: Int!) {
  rows: knowledge_caller_rows(where: {id: {_gte: $min}}, order_by: {id: asc}) { id }
}`

type callerRow struct {
	ID int `json:"id"`
}

type callerData struct {
	Rows []callerRow `json:"rows"`
}

//nolint:paralleltest,tparallel // Serialize fixture lifetimes, but run callers concurrently on one client.
func TestKnowledgeCaller(t *testing.T) {
	f := knowledgetest.New(t)
	own, shared := f.Source+"_own", f.Source+"_shared"
	setupCallerRows(t, f, own, shared)

	client, err := newGraphQLClient(knowledgetest.GraphQLURL)
	if err != nil {
		t.Fatal(err)
	}

	alice := f.JWT(t, "alice", own, shared)
	switched := alice.Clone()
	switched.Set("X-Hasura-Role", shared)

	denied := alice.Clone()
	denied.Set("X-Hasura-Role", "admin")

	impersonated := f.AdminHeaders()
	impersonated.Set("X-Hasura-Role", own)
	impersonated.Set("X-Hasura-User-Id", "bob")

	tests := []struct {
		name     string
		headers  http.Header
		want     []callerRow
		wantCode string
		cancel   bool
	}{
		{name: "anonymous", headers: http.Header{}, want: []callerRow{{1}}},
		{name: "default JWT role", headers: alice, want: []callerRow{{2}}},
		{name: "another user", headers: f.JWT(t, "bob", own), want: []callerRow{{3}}},
		{name: "switch role", headers: switched, want: []callerRow{{4}}},
		{name: "admin", headers: f.AdminHeaders(), want: []callerRow{{1}, {2}, {3}, {4}}},
		{name: "impersonate", headers: impersonated, want: []callerRow{{3}}},
		{name: "forbidden role", headers: denied, wantCode: "access-denied"},
		{
			name:     "invalid token",
			headers:  http.Header{"Authorization": {"Bearer invalid"}},
			wantCode: "invalid-jwt",
		},
		{name: "canceled", headers: alice, cancel: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			if tt.cancel {
				cancel()
			}

			var direct struct {
				Data callerData `json:"data"`
			}

			variables := map[string]any{"min": 1}
			directErr := directCaller(tt.headers).RawQuery(ctx, callerQuery, variables, &direct)

			data, err := client.execute(ctx, tt.headers, callerQuery, variables)
			switch {
			case tt.cancel:
				if !errors.Is(directErr, context.Canceled) || !errors.Is(err, context.Canceled) ||
					data != nil {
					t.Fatalf(
						"cancellation: direct error %T, Knowledge error %v, got data = %t",
						directErr,
						err,
						data != nil,
					)
				}
			case tt.wantCode != "":
				gqlErr, ok := errors.AsType[*hasura.GraphqlError](directErr)
				if !ok || len(gqlErr.Errors) != 1 ||
					gqlErr.Errors[0].Extensions.Code != tt.wantCode {
					t.Fatalf(
						"expected direct GraphQL error code %q, got %T",
						tt.wantCode,
						directErr,
					)
				}

				if !errors.Is(err, errCredentials) || data != nil {
					t.Fatalf("rejected credentials: err = %v, got data = %t", err, data != nil)
				}
			default:
				if directErr != nil || err != nil {
					t.Fatalf("direct error %T, Knowledge error %v", directErr, err)
				}

				if diff := cmp.Diff(tt.want, direct.Data.Rows); diff != "" {
					t.Fatalf("direct GraphQL rows (-want +got):\n%s", diff)
				}

				var got callerData
				if err := json.Unmarshal(data, &got); err != nil {
					t.Fatal("invalid GraphQL row data")
				}

				if diff := cmp.Diff(direct.Data, got); diff != "" {
					t.Errorf("caller parity (-direct +Knowledge):\n%s", diff)
				}
			}
		})
	}
}

func setupCallerRows(t *testing.T, f *knowledgetest.Fixture, own, shared string) {
	t.Helper()

	if _, err := f.DB.ExecContext(t.Context(), `
CREATE TABLE knowledge_caller_rows (id integer PRIMARY KEY, owner text);
INSERT INTO knowledge_caller_rows VALUES (1, NULL), (2, 'alice'), (3, 'bob'), (4, NULL);`); err != nil {
		t.Fatalf("creating caller rows: %v", err)
	}

	table := map[string]string{"schema": "public", "name": "knowledge_caller_rows"}
	f.Metadata(t, "pg_track_table", map[string]any{"source": f.Source, "table": table})

	for role, filter := range map[string]any{
		"public": map[string]any{"id": map[string]int{"_eq": 1}},
		own:      map[string]any{"owner": map[string]string{"_eq": "X-Hasura-User-Id"}},
		shared:   map[string]any{"id": map[string]int{"_eq": 4}},
	} {
		f.Metadata(t, "pg_create_select_permission", map[string]any{
			"source": f.Source, "table": table, "role": role,
			"permission": map[string]any{"columns": []string{"id"}, "filter": filter},
		})
	}
}

// Use the original headers, independent of the forwarding helper.
func directCaller(headers http.Header) *hasura.Client {
	client := &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	return hasura.NewClient(client, knowledgetest.GraphQLURL, nil, func(
		ctx context.Context, req *http.Request, info *clientv2.GQLRequestInfo,
		result any, next clientv2.RequestInterceptorFunc,
	) error {
		for k, values := range headers {
			for _, value := range values {
				req.Header.Add(k, value)
			}
		}

		return next(ctx, req, info, result)
	})
}
