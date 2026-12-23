package gen

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/cli/cmd/cloud"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

func operations(doc *ast.SchemaDocument, rootType string) []string {
	var names []string
	if root := doc.Definitions.ForName(rootType); root != nil {
		for _, f := range root.Fields {
			names = append(names, f.Name)
		}
	}

	slices.Sort(names)

	return names
}

func checkFilterInputs(t *testing.T, doc *ast.SchemaDocument) {
	t.Helper()

	for _, def := range doc.Definitions {
		if def.Kind != ast.InputObject {
			continue
		}

		for _, field := range def.Fields {
			name := field.Type.Name()
			if (strings.HasSuffix(name, "_comparison_exp") || name == "jsonb_cast_exp") &&
				doc.Definitions.ForName(name) == nil {
				t.Errorf("%s.%s references missing filter input %s", def.Name, field.Name, name)
			}
		}
	}
}

func TestBuildFilter(t *testing.T) {
	t.Parallel()

	snapshot, err := cloud.LoadSnapshot()
	if err != nil {
		t.Fatal(err)
	}

	queries := []string{"app", "apps", "config", "organization", "organizations", "regions"}

	tests := []struct {
		name          string
		withMutations bool
		mutations     []string
	}{
		{
			name:          "read only",
			withMutations: false,
			mutations:     nil,
		},
		{
			name:          "with mutations",
			withMutations: true,
			mutations:     []string{"billingDeleteApp", "insertApp", "updateApp", "updateConfig"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result := resource(snapshot, tt.withMutations)

			suffix := ""
			if tt.withMutations {
				suffix = "-with-mutations"
			}

			path := "../../../mcp/resources/cloud_schema" + suffix + ".graphql"

			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}

			if string(data) != result {
				t.Errorf("stale %s: run cli/gen_nhost_schema.sh", path)
			}

			schema, err := parser.ParseSchema(&ast.Source{Name: path, Input: result})
			if err != nil {
				t.Fatal(err)
			}

			checkFilterInputs(t, schema)

			if diff := cmp.Diff(queries, operations(schema, snapshot.Query.Name)); diff != "" {
				t.Errorf("unexpected queries (-want +got):\n%s", diff)
			}

			if diff := cmp.Diff(
				tt.mutations,
				operations(schema, snapshot.Mutation.Name),
			); diff != "" {
				t.Errorf("unexpected mutations (-want +got):\n%s", diff)
			}
		})
	}
}
