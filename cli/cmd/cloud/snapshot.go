package cloud

import (
	_ "embed"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/nhost/nhost/internal/lib/graphqlschema"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

// Regeneration needs an nhost login session or NHOST_PAT and pins the user role.
// The CLI's Nix check regenerates this snapshot and rejects any changes.
//go:generate go run ./internal/schemagen --output cloud_schema.graphql

//go:embed cloud_schema.graphql
var snapshot string

var errInvalidSelection = errors.New("invalid schema selection")

type schemaSummary struct {
	Query    []string `json:"query"`
	Mutation []string `json:"mutation"`
}

// LoadSnapshot loads a fresh copy of the bundled user-role Cloud API.
func LoadSnapshot() (*ast.Schema, error) {
	schema, err := gqlparser.LoadSchema(
		&ast.Source{Name: "cloud_schema.graphql", Input: snapshot, BuiltIn: false},
	)
	if err != nil {
		return nil, fmt.Errorf("loading bundled Cloud schema: %w", err)
	}

	return schema, nil
}

func summarize(schema *ast.Schema) schemaSummary {
	return schemaSummary{
		Query:    rootFieldNames(schema.Query),
		Mutation: rootFieldNames(schema.Mutation),
	}
}

func rootFieldNames(root *ast.Definition) []string {
	names := make([]string, 0, len(root.Fields))
	for _, field := range root.Fields {
		if !strings.HasPrefix(field.Name, "__") {
			names = append(names, field.Name)
		}
	}

	slices.Sort(names)

	return names
}

func subset(schema *ast.Schema, names []string, depth uint) (*ast.SchemaDocument, error) {
	queries, mutations, unknown := resolveRootFields(schema, names)
	if len(unknown) != 0 {
		problems := make([]string, len(unknown))
		for i, name := range unknown {
			problems[i] = fmt.Sprintf("unknown field %q", name)
		}

		return nil, fmt.Errorf("%w: %s", errInvalidSelection, strings.Join(problems, "; "))
	}

	return graphqlschema.Select(schema, queries, mutations, depth), nil
}

// resolveRootFields looks each name up as a query and as a mutation root field.
// A name that exists on both roots selects both. It returns the names found on
// neither root as unknown, sorted and without duplicates.
func resolveRootFields(schema *ast.Schema, names []string) ([]string, []string, []string) {
	var queries, mutations, unknown []string

	for _, name := range slices.Compact(slices.Sorted(slices.Values(names))) {
		inQuery := hasRootField(schema.Query, name)
		inMutation := hasRootField(schema.Mutation, name)

		if inQuery {
			queries = append(queries, name)
		}

		if inMutation {
			mutations = append(mutations, name)
		}

		if !inQuery && !inMutation {
			unknown = append(unknown, name)
		}
	}

	return queries, mutations, unknown
}

func hasRootField(root *ast.Definition, name string) bool {
	return !strings.HasPrefix(name, "__") && root.Fields.ForName(name) != nil
}
