package schemas

import (
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/nhost/nhost/cli/mcp/config"
	"github.com/nhost/nhost/internal/lib/graphqlschema"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

func TestCloudAccess(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		cloud    *config.Cloud
		options  graphqlschema.Options
		want     string
		rejected bool
	}{
		{name: "disabled", rejected: true, want: "Cloud is not configured"},
		{name: "read only summary", cloud: &config.Cloud{}, want: `"projects"`},
		{
			name:    "read only search",
			cloud:   &config.Cloud{},
			options: graphqlschema.Options{Search: "delete"},
			want:    `[]`,
		},
		{
			name:     "read only selection",
			cloud:    &config.Cloud{},
			options:  graphqlschema.Options{Mutations: []string{"deleteProject"}},
			want:     "enable_mutations",
			rejected: true,
		},
		{
			name:     "unknown mutation",
			cloud:    &config.Cloud{EnableMutations: true},
			options:  graphqlschema.Options{Mutations: []string{"unknown"}},
			want:     `unknown mutation "unknown"`,
			rejected: true,
		},
		{
			name:    "enabled",
			cloud:   &config.Cloud{EnableMutations: true},
			options: graphqlschema.Options{Mutations: []string{"deleteProject"}},
			want:    "deleteProject",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tool := NewTool(&config.Config{Cloud: tt.cloud}, func() (*ast.Schema, error) {
				if tt.cloud == nil {
					t.Fatal("disabled Cloud must not load the snapshot")
				}

				return gqlparser.MustLoadSchema(
					&ast.Source{
						Input: `type Query {projects: [String]} type Mutation {deleteProject: Boolean}`,
					},
				), nil
			})

			result, err := tool.handle(
				t.Context(),
				mcp.CallToolRequest{},
				HandleRequest{Service: "cloud", Options: tt.options},
			)
			if err != nil || result.IsError != tt.rejected {
				t.Fatalf("unexpected result %v, error %v", result, err)
			}

			text, ok := result.Content[0].(mcp.TextContent)
			if !ok || !strings.Contains(text.Text, tt.want) ||
				(tt.cloud != nil && !tt.cloud.EnableMutations && strings.Contains(text.Text, "deleteProject")) {
				t.Errorf("unexpected result %q", text.Text)
			}
		})
	}
}
