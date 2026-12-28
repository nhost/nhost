package graphqlschema_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/nhost/nhost/internal/lib/graphqlschema"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

const introspection = `{"data":{"__schema":{
 "queryType":{"name":"Query","kind":"OBJECT","description":"Browse inventory","fields":[
  {"name":"item","description":"Get an item","args":[{"name":"filter","description":"Selection rules","type":{"name":"Filter","kind":"INPUT_OBJECT"}}],"type":{"name":"Item","kind":"OBJECT"}}]},
 "mutationType":{"name":"Mutation","kind":"OBJECT","fields":[{"name":"remove","description":"Delete permanently","type":{"name":"String","kind":"SCALAR"}}]},
 "types":[
  {"name":"Item","kind":"OBJECT","description":"Inventory entry","fields":[{"name":"next","type":{"name":"Other","kind":"OBJECT"}}]},
  {"name":"Other","kind":"OBJECT","fields":[{"name":"item","type":{"name":"Item","kind":"OBJECT"}}]},
  {"name":"Filter","kind":"INPUT_OBJECT","description":"Item search","inputFields":[{"name":"state","description":"Desired availability","type":{"name":"Status","kind":"ENUM"},"defaultValue":"READY"}]},
  {"name":"Status","kind":"ENUM","description":"Stock status","enumValues":[{"name":"READY","description":"Available now"}]}
 ]}}}`

func TestDiscover(t *testing.T) {
	t.Parallel()

	var response graphqlschema.ResponseIntrospection
	if err := json.Unmarshal([]byte(introspection), &response); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		options graphqlschema.Options
		want    []string
		exclude string
		invalid bool
	}{
		{name: "summary", want: []string{`"query"`, `"remove"`}, exclude: "inventory"},
		{
			name:    "direct types",
			options: graphqlschema.Options{Queries: []string{"item"}},
			want: []string{
				"Browse inventory",
				"Get an item",
				"Selection rules",
				"Inventory entry",
				"Item search",
				"Desired availability",
				"Stock status",
				"Available now",
				"state: Status = READY",
			},
			exclude: "type Other",
		},
		{
			name:    "cycle",
			options: graphqlschema.Options{Queries: []string{"item"}, Depth: new(uint(2))},
			want:    []string{"type Other"},
			exclude: "Mutation",
		},
		{
			name:    "name and description",
			options: graphqlschema.Options{Search: "item RULES"},
			want:    []string{"query.item(filter:)", "Selection rules"},
			exclude: "remove",
		},
		{
			name:    "enum",
			options: graphqlschema.Options{Search: "available"},
			want:    []string{"Status.READY"},
		},
		{
			name:    "no matches",
			options: graphqlschema.Options{Search: "missing"},
			want:    []string{"[]"},
		},
		{
			name:    "wrong root",
			options: graphqlschema.Options{Mutations: []string{"item"}},
			invalid: true,
		},
		{
			name:    "ambiguous",
			options: graphqlschema.Options{Search: "item", Depth: new(uint(1))},
			invalid: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result, err := tt.options.Render(response)
			if (err != nil) != tt.invalid {
				t.Fatalf("unexpected result %q, err %v", result, err)
			}

			for _, want := range tt.want {
				if !strings.Contains(result, want) {
					t.Errorf("missing %q in %s", want, result)
				}
			}

			if tt.exclude != "" && strings.Contains(result, tt.exclude) {
				t.Errorf("unexpected %q in %s", tt.exclude, result)
			}
		})
	}
}

func TestReadOnlySearch(t *testing.T) {
	t.Parallel()

	schema := gqlparser.MustLoadSchema(
		&ast.Source{
			Input: `type Query { version: String } type Mutation { delete: Receipt } type Receipt { deleted: ID }`,
		},
	)
	schema.Mutation = nil

	result, err := graphqlschema.Search(schema, "delete")
	if err != nil || result != "[]" {
		t.Fatalf("disabled mutations: %q, %v", result, err)
	}
}
