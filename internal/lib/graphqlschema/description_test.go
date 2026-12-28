package graphqlschema_test

import (
	"testing"

	"github.com/nhost/nhost/internal/lib/graphqlschema"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

func TestRenderDescription(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		description string
	}{
		{
			name:        "plain text",
			description: "fetch data",
		},
		{
			name:        "trailing quote",
			description: `fetch data from the table: "apps"`,
		},
		{
			name:        "inner triple quotes",
			description: `say """hi""" now`,
		},
		{
			name:        "trailing triple quotes",
			description: `ends with """`,
		},
		{
			name:        "trailing backslash",
			description: `path\`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			response := graphqlschema.ResponseIntrospection{}
			response.Data.Schema.QueryType = graphqlschema.Type{
				Kind: graphqlschema.KindObject,
				Name: new("Query"),
				Fields: []graphqlschema.Field{
					{
						Name:        "field",
						Description: &tt.description,
						Type: graphqlschema.Type{
							Kind: graphqlschema.KindScalar,
							Name: new("String"),
						},
					},
				},
			}

			got, err := (graphqlschema.Options{Summary: new(false)}).Render(response)
			if err != nil {
				t.Fatal(err)
			}

			doc, err := parser.ParseSchema(&ast.Source{
				Name:    "schema.graphql",
				Input:   got,
				BuiltIn: false,
			})
			if err != nil {
				t.Fatalf("failed to parse rendered description: %v", err)
			}

			if parsed := doc.Definitions[0].Fields[0].Description; parsed != tt.description {
				t.Errorf("parsed description = %q, want %q", parsed, tt.description)
			}
		})
	}
}
