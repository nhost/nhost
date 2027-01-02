package controller_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/constellation/controller"
	"github.com/nhost/nhost/services/constellation/internal/lib/testdb"
	"github.com/nhost/nhost/services/constellation/metadata"
)

//nolint:paralleltest // Sequential cases share a testdb pool to stay within the connection budget.
func TestTrackedFunctionArgumentScalarsHTTP(t *testing.T) {
	pool := testdb.NewPostgres(t, functionScalarDDL)
	url := metadata.EnvString(pool.Config().ConnConfig.ConnString())
	t.Run("local", func(t *testing.T) {
		router := functionScalarRouter(t, localScalarMetadata(t, url))
		testScalarQueries(t, router)
		t.Run("introspection", func(t *testing.T) { testScalarIntrospection(t, router) })
		t.Run("subscriptions", func(t *testing.T) { testScalarSubscriptions(t, router) })
	})
	t.Run("remote", func(t *testing.T) { testSharedScalarFunctions(t, url) })
}

const functionScalarDDL = `
	CREATE TABLE public.function_rows (label text PRIMARY KEY);
	INSERT INTO public.function_rows VALUES ('matched'), ('other');
	CREATE TABLE public._int4 (label text PRIMARY KEY);
	INSERT INTO public._int4 VALUES ('table row');
	CREATE DOMAIN public."function label" AS text;
	CREATE FUNCTION public.match_function_rows(
		p_reasons text[], p_ids uuid[], p_cutoff timestamp with time zone,
		p_weight double precision, p_numbers integer[], p_label public."function label",
		hasura_session json, p_minimum real DEFAULT 1.5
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
	CREATE FUNCTION echo_labels(v text[]) RETURNS SETOF function_rows LANGUAGE sql STABLE AS $$
		SELECT unnest(v)
	$$;
	CREATE FUNCTION mutate_labels(v text[]) RETURNS SETOF function_rows LANGUAGE sql VOLATILE AS $$
		SELECT upper(unnest(v))
	$$;
	CREATE TYPE __p AS ENUM ('reserved');
	CREATE FUNCTION echo_reserved(v __p) RETURNS SETOF function_rows LANGUAGE sql STABLE AS $$ SELECT v::text $$;
	CREATE TYPE "Boolean" AS ENUM ('custom');
	CREATE FUNCTION echo_flag(v "Boolean") RETURNS SETOF function_rows LANGUAGE sql STABLE AS $$ SELECT v::text $$;
	CREATE TABLE _text (id int PRIMARY KEY);
	INSERT INTO _text VALUES (1);
	CREATE TYPE "my-int" AS ENUM ('first');
	CREATE TYPE "my int" AS ENUM ('second');
	CREATE FUNCTION hyphen(v "my-int") RETURNS SETOF function_rows LANGUAGE sql STABLE AS $$ SELECT v::text $$;
	CREATE FUNCTION space(v "my int") RETURNS SETOF function_rows LANGUAGE sql STABLE AS $$ SELECT v::text $$;
	CREATE FUNCTION decorate(r function_rows, v "my-int") RETURNS text LANGUAGE sql STABLE AS $$
		SELECT r.label || ':' || v::text
	$$;
	CREATE TYPE "stätus" AS ENUM ('open','closed');
	CREATE TABLE tickets (state "stätus" NOT NULL);
	INSERT INTO tickets VALUES ('open');
	CREATE FUNCTION matches(r tickets, v "stätus") RETURNS boolean LANGUAGE sql STABLE AS $$
		SELECT r.state = v
	$$;
`

func localScalarMetadata(t *testing.T, url metadata.EnvString) *metadata.Metadata {
	t.Helper()

	md, err := metadata.FromHasuraJSON([]byte(`{
		"version":3,
		"sources":[{
			"name":"db","kind":"postgres",
			"configuration":{"connection_info":{"database_url":"placeholder"}},
			"tables":[
				{"table":{"schema":"public","name":"function_rows"}},
				{"table":{"schema":"public","name":"_int4"}},
				{"table":{"schema":"public","name":"tickets"},"computed_fields":[
					{"name":"matches","definition":{"function":{"schema":"public","name":"matches"}}}
				]}
			],
			"functions":[
				{"function":{"schema":"public","name":"echo_labels"}},
				{"function":{"schema":"public","name":"mutate_labels"}},
				{"function":{"schema":"public","name":"echo_reserved"}},
				{"function":{"schema":"public","name":"hyphen"}},
				{"function":{"schema":"public","name":"space"}},
				{
					"function":{"schema":"public","name":"match_function_rows"},
					"configuration":{"session_argument":"hasura_session"}
				}
			]
		}]
	}`))
	if err != nil {
		t.Fatal(err)
	}

	md.Databases[0].Configuration.ConnectionInfo.DatabaseURL = url

	return md
}

func functionScalarRouter(t *testing.T, md *metadata.Metadata) http.Handler {
	t.Helper()

	ctrl, err := newComputedController(t, md, false)
	if err != nil {
		t.Fatal(err)
	}

	if issues := ctrl.Inconsistencies(); len(issues) > 0 {
		t.Fatalf("schema inconsistencies: %v", issues)
	}

	return newTestRouter(t, ctrl)
}

func scalarResponse(t *testing.T, router http.Handler, request controller.GraphQLRequest) []byte {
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

	return recorder.Body.Bytes()
}

func assertScalarResponse(
	t *testing.T,
	router http.Handler,
	request controller.GraphQLRequest,
	response string,
) {
	t.Helper()

	var got map[string]any
	if err := json.Unmarshal(scalarResponse(t, router, request), &got); err != nil {
		t.Fatal(err)
	}

	var want map[string]any
	if err := json.Unmarshal([]byte(response), &want); err != nil {
		t.Fatal(err)
	}

	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("GraphQL response mismatch (-want +got):\n%s", diff)
	}
}

func testScalarIntrospection(t *testing.T, router http.Handler) {
	t.Helper()
	assertScalarResponse(t, router, controller.GraphQLRequest{Query: `{
		__type(name:"match_function_rows_args") {
			inputFields { name type { kind name ofType { kind name } } }
		}
	}`}, `{"data":{"__type":{"inputFields":[
		{"name":"p_reasons","type":{"kind":"NON_NULL","name":null,"ofType":{"kind":"SCALAR","name":"_text"}}},
		{"name":"p_ids","type":{"kind":"NON_NULL","name":null,"ofType":{"kind":"SCALAR","name":"_uuid"}}},
		{"name":"p_cutoff","type":{"kind":"NON_NULL","name":null,"ofType":{"kind":"SCALAR","name":"timestamptz"}}},
		{"name":"p_weight","type":{"kind":"NON_NULL","name":null,"ofType":{"kind":"SCALAR","name":"float8"}}},
		{"name":"p_numbers","type":{"kind":"NON_NULL","name":null,"ofType":{"kind":"SCALAR","name":"pg__int4"}}},
		{"name":"p_label","type":{"kind":"NON_NULL","name":null,"ofType":{"kind":"SCALAR","name":"pg_function_label"}}},
		{"name":"p_minimum","type":{"kind":"SCALAR","name":"real"}}
	]}}}`)

	body := scalarResponse(
		t,
		router,
		controller.GraphQLRequest{Query: `{__schema{types{kind name}}}`},
	)

	var response struct {
		Data struct {
			Schema struct{ Types []struct{ Kind, Name string } } `json:"__schema"`
		}
	}
	if err := json.Unmarshal(body, &response); err != nil {
		t.Fatal(err)
	}

	legal := regexp.MustCompile(`^[_a-zA-Z][_a-zA-Z0-9]*$`)

	var found bool
	for _, typ := range response.Data.Schema.Types {
		if typ.Kind != "SCALAR" {
			continue
		}

		if !legal.MatchString(typ.Name) || strings.HasPrefix(typ.Name, "__") {
			t.Errorf("illegal scalar %q", typ.Name)
		}

		if typ.Name == "_text" {
			found = true
		}
	}

	if !found {
		t.Fatalf("missing _text scalar: %s", body)
	}
}

func testScalarQueries(t *testing.T, router http.Handler) {
	t.Helper()
	t.Run("declared variables and session", func(t *testing.T) {
		assertScalarResponse(t, router, controller.GraphQLRequest{
			Query: `query(
				$reasons:_text!, $ids:_uuid!, $cutoff:timestamptz!, $weight:float8!,
				$numbers:pg__int4!, $label:pg_function_label!, $v:real!
			) {
				match_function_rows(args:{
					p_reasons:$reasons,p_ids:$ids,p_cutoff:$cutoff,p_weight:$weight,
					p_numbers:$numbers,p_label:$label,p_minimum:$v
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
				"v":       2.5,
			},
		}, `{"data":{"match_function_rows":[{"label":"matched"}],"_int4":[{"label":"table row"}]}}`)
	})

	tests := []struct {
		name, query string
		variables   map[string]any
		want        string
	}{
		{
			"inline",
			`{echo_labels(args:{v:["b","a"]},order_by:{label:asc}){label}}`,
			nil,
			`{"data":{"echo_labels":[{"label":"a"},{"label":"b"}]}}`,
		},
		{
			"whole args",
			`query($args:echo_labels_args!){echo_labels(args:$args){label}}`,
			map[string]any{"args": map[string]any{"v": []string{"whole"}}},
			`{"data":{"echo_labels":[{"label":"whole"}]}}`,
		},
		{
			"mutation",
			`mutation($v:_text!){mutate_labels(args:{v:$v}){label}}`,
			map[string]any{"v": []string{"changed"}},
			`{"data":{"mutate_labels":[{"label":"CHANGED"}]}}`,
		},
		{
			"reserved",
			`query($v:pg___p!){echo_reserved(args:{v:$v}){label}}`,
			map[string]any{"v": "reserved"},
			`{"data":{"echo_reserved":[{"label":"reserved"}]}}`,
		},
		{
			"shared name",
			`query($x:pg_my_int!,$y:pg_my_int!){hyphen(args:{v:$x}){label} space(args:{v:$y}){label}}`,
			map[string]any{"x": "first", "y": "second"},
			`{"data":{"hyphen":[{"label":"first"}],"space":[{"label":"second"}]}}`,
		},
		{
			"unicode",
			`query($v:pg_st_tus!){
				tickets{state matches(args:{v:$v})}
				__type(name:"tickets"){fields{name type{name ofType{name}}}}
			}`,
			map[string]any{"v": "open"},
			`{"data":{"tickets":[{"state":"open","matches":true}],"__type":{"fields":[
				{"name":"state","type":{"name":null,"ofType":{"name":"pg_st_tus"}}},
				{"name":"matches","type":{"name":"Boolean"}}
			]}}}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertScalarResponse(
				t,
				router,
				controller.GraphQLRequest{Query: tt.query, Variables: tt.variables},
				tt.want,
			)
		})
	}
}
