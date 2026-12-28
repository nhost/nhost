package tool_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/ai/agents/tool"
)

func TestGraphQLGetSchemaSelection(t *testing.T) {
	t.Parallel()

	const (
		roots = `{"data":{"__schema":{
		"queryType":{"fields":[
			{"name":"unrelated","type":{"kind":"OBJECT","name":"Other"}},
			{"name":"entry","args":[{"name":"id","type":{"kind":"NON_NULL","ofType":{"kind":"SCALAR","name":"ID"}}}],
			 "type":{"kind":"OBJECT","name":"Entry"}}
		]},
		"mutationType":{"fields":[{"name":"save","type":{"kind":"OBJECT","name":"Entry"}}]}
	}}}`
		types = `{"data":{"t0":{"name":"Entry","kind":"OBJECT","fields":[
		{"name":"label","type":{"kind":"SCALAR","name":"String"}}
	]}}}`
		want = "type Query {\n  entry(id: ID!): Entry\n}\n\n" +
			"type Mutation {\n  save: Entry\n}\n\n" +
			"type Entry {\n  label: String\n}\n\n"
	)

	cases := []struct {
		name string
		args string
	}{
		{name: "default", args: `{"queries":["entry"],"mutations":["save"]}`},
		{
			name: "provider supplies summary default",
			args: `{"summary":true,"queries":["entry"],"mutations":["save"]}`,
		},
		{name: "MCP style", args: `{"summary":false,"queries":["entry"],"mutations":["save"]}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			srv := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Header.Get("Authorization") != "Bearer test" ||
						r.Header.Get("X-Hasura-Role") != "user" {
						t.Error("missing caller headers")
					}

					var req struct {
						Query     string         `json:"query"`
						Variables map[string]any `json:"variables"`
					}

					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						t.Error(err)
						return
					}

					response := roots
					vars := map[string]any{"queries": true, "mutations": true}

					switch {
					case strings.Contains(req.Query, "types {"),
						strings.Contains(req.Query, "mutation "):
						t.Error("expected targeted introspection only")
					case strings.Contains(req.Query, "t0: __type(name: $t0)"):
						response = types
						vars = map[string]any{"t0": "Entry"}
					case !strings.Contains(req.Query, "__schema"):
						t.Error("unexpected query")
					}

					if diff := cmp.Diff(vars, req.Variables); diff != "" {
						t.Errorf("variables (-want +got):\n%s", diff)
					}

					if _, err := io.WriteString(w, response); err != nil {
						t.Error(err)
					}
				}),
			)
			defer srv.Close()

			schema := tool.NewGraphQLGetSchema(tool.GraphQLConfig{
				URL:     srv.URL,
				Headers: http.Header{"Authorization": {"Bearer test"}, "X-Hasura-Role": {"user"}},
			})

			got, err := schema.Execute(t.Context(), tc.args, slog.Default())
			if err != nil {
				t.Fatal(err)
			}

			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("schema (-want +got):\n%s", diff)
			}
		})
	}
}

func TestGraphQLGetSchemaInvalidSelection(t *testing.T) {
	t.Parallel()

	const (
		missing = "pass at least one name in queries, mutations or types, or send {} for a summary."
		depth   = "set depth to a value between 1 and 5."
		bare    = "use bare names like Item or users, not [Item]! or users(limit: 5)."
	)

	cases := []struct {
		name string
		args string
		want string
	}{
		{name: "empty", args: `{"queries":[],"summary":false}`, want: missing},
		{
			name: "empty lists with summary default",
			args: `{"summary":true,"queries":[],"mutations":[],"types":[]}`,
			want: missing,
		},
		{name: "depth alone", args: `{"depth":1}`, want: missing},
		{name: "zero depth for types", args: `{"types":["Entry"],"depth":0}`, want: depth},
		{
			name: "search with selection",
			args: `{"search":"entry","types":["Entry"]}`,
			want: "use search separately from queries, mutations, types and depth.",
		},
		{name: "excessive depth", args: `{"types":["Entry"],"depth":6}`, want: depth},
		{name: "not a field name", args: `{"mutations":["save(id: 1)"]}`, want: bare},
		{name: "wrapped type", args: `{"types":["[Entry]!"]}`, want: bare},
		{
			name: "too many names",
			args: `{"queries":["entry"],"types":[` + strings.Repeat(`"T",`, 15) + `"T"]}`,
			want: "pass at most 16 names total across queries, mutations and types.",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			schema := tool.NewGraphQLGetSchema(tool.GraphQLConfig{URL: "", Headers: nil})

			got, err := schema.Execute(t.Context(), tc.args, slog.Default())
			if err != nil {
				t.Fatalf("expected guidance before any request, got %v", err)
			}

			if diff := cmp.Diff("# Invalid selection: "+tc.want+"\n", got); diff != "" {
				t.Errorf("guidance (-want +got):\n%s", diff)
			}
		})
	}
}
