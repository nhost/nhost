package controller_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/constellation/controller"
	"github.com/nhost/nhost/services/constellation/internal/lib/testdb"
	"github.com/nhost/nhost/services/constellation/metadata"
)

//nolint:paralleltest // The fixture and controller each open a PostgreSQL pool.
func TestTrackedFunctionArgumentScalarsHTTP(t *testing.T) {
	pool := testdb.NewPostgres(t, `
		CREATE TABLE public.function_rows (label text PRIMARY KEY);
		INSERT INTO public.function_rows VALUES ('matched'), ('other');
		CREATE TABLE public._int4 (label text PRIMARY KEY);
		INSERT INTO public._int4 VALUES ('table row');
		CREATE DOMAIN public."function label" AS text;
		CREATE FUNCTION public.match_function_rows(
			p_reasons text[], p_ids uuid[], p_cutoff timestamp with time zone,
			p_weight double precision, p_numbers integer[], p_label public."function label",
			hasura_session json, p_minimum real DEFAULT 2.5
		) RETURNS SETOF public.function_rows LANGUAGE sql STABLE AS $$
			SELECT label FROM public.function_rows
			WHERE label = ANY(p_reasons)
				AND '00000000-0000-0000-0000-000000000001'::uuid = ANY(p_ids)
				AND p_cutoff = timestamptz '2026-01-01 00:00:00+00'
				AND p_weight = 4.25
				AND 7 = ANY(p_numbers)
				AND label = p_label
				AND p_minimum = 2.5
				AND hasura_session ->> 'x-hasura-user-id' = 'fixture-user';
		$$;
	`)

	md, err := metadata.FromHasuraJSON([]byte(`{
		"version":3,
		"sources":[{
			"name":"db","kind":"postgres",
			"configuration":{"connection_info":{"database_url":"placeholder"}},
			"tables":[
				{"table":{"schema":"public","name":"function_rows"}},
				{"table":{"schema":"public","name":"_int4"}}
			],
			"functions":[{
				"function":{"schema":"public","name":"match_function_rows"},
				"configuration":{"session_argument":"hasura_session"}
			}]
		}]
	}`))
	if err != nil {
		t.Fatal(err)
	}

	md.Databases[0].Configuration.ConnectionInfo.DatabaseURL = metadata.EnvString(
		pool.Config().ConnConfig.ConnString(),
	)

	ctrl, err := newComputedController(t, md, false)
	if err != nil {
		t.Fatal(err)
	}

	router := newTestRouter(t, ctrl)
	assertResponse := func(request controller.GraphQLRequest, response string) {
		t.Helper()

		payload, err := json.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}

		req := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodPost,
			"/graphql",
			bytes.NewReader(payload),
		)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Hasura-Admin-Secret", testAdminSecret)
		req.Header.Set("X-Hasura-User-Id", "fixture-user")

		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, req)

		if recorder.Code != http.StatusOK {
			t.Fatalf("HTTP %d: %s", recorder.Code, recorder.Body.String())
		}

		var want map[string]any
		if err := json.Unmarshal([]byte(response), &want); err != nil {
			t.Fatal(err)
		}

		if diff := cmp.Diff(want, readJSONBody(t, recorder)); diff != "" {
			t.Fatalf("GraphQL response mismatch (-want +got):\n%s", diff)
		}
	}

	assertResponse(controller.GraphQLRequest{Query: `{
		__type(name:"match_function_rows_args") {
			inputFields { name type { kind name ofType { kind name } } }
		}
	}`}, `{"data":{"__type":{"inputFields":[
		{"name":"p_reasons","type":{"kind":"NON_NULL","name":null,"ofType":{"kind":"SCALAR","name":"_text"}}},
		{"name":"p_ids","type":{"kind":"NON_NULL","name":null,"ofType":{"kind":"SCALAR","name":"_uuid"}}},
		{"name":"p_cutoff","type":{"kind":"NON_NULL","name":null,"ofType":{"kind":"SCALAR","name":"timestamptz"}}},
		{"name":"p_weight","type":{"kind":"NON_NULL","name":null,"ofType":{"kind":"SCALAR","name":"float8"}}},
		{"name":"p_numbers","type":{"kind":"NON_NULL","name":null,"ofType":{"kind":"SCALAR","name":"String"}}},
		{"name":"p_label","type":{"kind":"NON_NULL","name":null,"ofType":{"kind":"SCALAR","name":"String"}}},
		{"name":"p_minimum","type":{"kind":"SCALAR","name":"real"}}
	]}}}`)

	assertResponse(controller.GraphQLRequest{
		Query: `query(
			$reasons:_text!, $ids:_uuid!, $cutoff:timestamptz!, $weight:float8!, $numbers:String!, $label:String!
		) {
			match_function_rows(args:{
				p_reasons:$reasons,p_ids:$ids,p_cutoff:$cutoff,p_weight:$weight,p_numbers:$numbers,p_label:$label
			}) { label }
			_int4 { label }
		}`,
		Variables: map[string]any{
			"reasons": "{matched}",
			"ids":     "{00000000-0000-0000-0000-000000000001}",
			"cutoff":  "2026-01-01T00:00:00Z",
			"weight":  4.25,
			"numbers": "{7}",
			"label":   "matched",
		},
	}, `{"data":{"match_function_rows":[{"label":"matched"}],"_int4":[{"label":"table row"}]}}`)
}
