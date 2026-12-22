package graphqlschema_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/internal/lib/graphqlschema"
)

func TestLookup(t *testing.T) {
	t.Parallel()

	const (
		roots = `{"__schema":{"queryType":{"fields":[
		{"name":"unrelated","type":{"kind":"OBJECT","name":"Other"}},
		{"name":"items","args":[{"name":"filter","type":{"kind":"INPUT_OBJECT","name":"Filter"}}],
		 "type":{"kind":"NON_NULL","ofType":{"kind":"LIST","ofType":{"kind":"OBJECT","name":"Item"}}}}
	]},"mutationType":null}}`
		direct = `{
		"t0":{"kind":"OBJECT","name":"Item","fields":[
			{"name":"parent","type":{"kind":"OBJECT","name":"Item"}},
			{"name":"name","args":[{"name":"lang","type":{"kind":"ENUM","name":"Language"}}],
			 "type":{"kind":"SCALAR","name":"String"}}
		]},
		"t1":{"kind":"INPUT_OBJECT","name":"Filter","inputFields":[
			{"name":"order","type":{"kind":"ENUM","name":"Order"},"defaultValue":"asc"}
		]}
	}`
		nested = `{
		"t0":{"kind":"ENUM","name":"Language","enumValues":[{"name":"EN"}]},
		"t1":{"kind":"ENUM","name":"Order","enumValues":[{"name":"asc"},{"name":"desc"}]}
	}`
		signatures = "type Query {\n  items(filter: Filter): [Item]!\n}\n\n"
		items      = "type Item {\n  parent: Item\n  name(lang: Language): String\n}\n\n" +
			"input Filter {\n  order: Order = asc\n}\n\n"
		enums = "enum Language {\n  EN\n}\n\nenum Order {\n  asc\n  desc\n}\n\n"
	)

	cases := []struct {
		name      string
		selection string
		responses []string
		want      string
	}{
		{
			name:      "default depth follows nested arguments and inputs without expanding cycles",
			selection: `{"queries":["items","items"]}`,
			responses: []string{roots, direct, nested},
			want:      signatures + items + enums,
		},
		{
			name:      "signature only skips type requests",
			selection: `{"queries":["items"],"depth":0}`,
			responses: []string{roots},
			want:      signatures,
		},
		{
			name:      "depth one includes direct input and return types only",
			selection: `{"queries":["items"],"depth":1}`,
			responses: []string{roots, direct},
			want:      signatures + items,
		},
		{
			name:      "named types skip root discovery and deduplicate references",
			selection: `{"types":["Item","Filter","Item"],"depth":5}`,
			responses: []string{direct, nested},
			want:      items + enums,
		},
		{
			name:      "missing names do not hide valid selections or trigger full discovery",
			selection: `{"queries":["missing","items"],"mutations":["save"],"depth":1}`,
			responses: []string{roots, direct},
			want: "# Unknown query \"missing\". Check the schema summary.\n" +
				"# Unknown mutation \"save\". Check the schema summary.\n" + signatures + items,
		},
		{
			name:      "unknown type",
			selection: `{"types":["Missing"]}`,
			responses: []string{`{"t0":null}`},
			want:      "# Unknown type \"Missing\". Check the referenced type name.\n",
		},
		{
			name:      "union members and implemented interfaces",
			selection: `{"types":["Result"],"depth":3}`,
			responses: []string{
				`{"t0":{"name":"Result","kind":"UNION","possibleTypes":[{"kind":"OBJECT","name":"Record"}]}}`,
				`{"t0":{"name":"Record","kind":"OBJECT","interfaces":[{"kind":"INTERFACE","name":"Node"}],
				  "fields":[{"name":"id","type":{"kind":"SCALAR","name":"ID"}}]}}`,
				`{"t0":{"name":"Node","kind":"INTERFACE","possibleTypes":[{"kind":"OBJECT","name":"Record"}],
				  "fields":[{"name":"id","type":{"kind":"SCALAR","name":"ID"}}]}}`,
			},
			want: "union Result = Record\n\ntype Record implements Node {\n  id: ID\n}\n\n" +
				"interface Node {\n  id: ID\n}\n\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var selection graphqlschema.Selection
			if err := json.Unmarshal([]byte(tc.selection), &selection); err != nil {
				t.Fatal(err)
			}

			calls := 0

			got, err := selection.Lookup(func(query string, vars map[string]any, dst any) error {
				if calls >= len(tc.responses) || strings.Contains(query, "types {") {
					t.Fatalf("unexpected introspection: %s", query)
				}

				data := tc.responses[calls]
				calls++

				if strings.Contains(query, "__type(") {
					checkTypeBatch(t, data, vars)
				}

				if err := json.Unmarshal([]byte(data), dst); err != nil {
					t.Fatal(err)
				}

				return nil
			})
			if err != nil {
				t.Fatal(err)
			}

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("schema mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func checkTypeBatch(t *testing.T, data string, vars map[string]any) {
	t.Helper()

	var aliases map[string]json.RawMessage
	if err := json.Unmarshal([]byte(data), &aliases); err != nil {
		t.Fatal(err)
	}

	if len(vars) != len(aliases) {
		t.Fatalf("unexpected batch: %v", vars)
	}
}

func TestLookupLimit(t *testing.T) {
	t.Parallel()

	var selection graphqlschema.Selection

	selection.Types = []string{"Wide"}

	fields := make([]string, 40)
	for i := range fields {
		fields[i] = fmt.Sprintf(`{"name":"f%d","type":{"kind":"OBJECT","name":"Child%d"}}`, i, i)
	}

	var sizes []int

	const wide = `{"t0":{"kind":"OBJECT","name":"Wide","fields":[%s]}}`

	got, err := selection.Lookup(func(_ string, vars map[string]any, dst any) error {
		sizes = append(sizes, len(vars))
		body := fmt.Sprintf(wide, strings.Join(fields, ","))

		if len(sizes) > 1 {
			children := make([]string, len(vars))
			for i := range children {
				children[i] = fmt.Sprintf(`"t%d":{"kind":"SCALAR","name":"Child%d"}`, i, i)
			}

			body = "{" + strings.Join(children, ",") + "}"
		}

		if err := json.Unmarshal([]byte(body), dst); err != nil {
			t.Fatal(err)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if diff := cmp.Diff([]int{1, 15}, sizes); diff != "" {
		t.Errorf("batch sizes (-want +got):\n%s", diff)
	}

	if strings.Count(got, "scalar Child") != 15 {
		t.Errorf("expected 15 child definitions, got %s", got)
	}

	if !strings.Contains(got, "Type limit reached") {
		t.Error("expected a hint to request more types by name")
	}
}

func TestLookupFetchError(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		args string
	}{
		{name: "roots", args: `{"queries":["items"]}`},
		{name: "types", args: `{"types":["Item"]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var selection graphqlschema.Selection
			if err := json.Unmarshal([]byte(tc.args), &selection); err != nil {
				t.Fatal(err)
			}

			_, err := selection.Lookup(
				func(string, map[string]any, any) error { return context.Canceled },
			)
			if !errors.Is(err, context.Canceled) {
				t.Errorf("expected fetch error, got %v", err)
			}
		})
	}
}
