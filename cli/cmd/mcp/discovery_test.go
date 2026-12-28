package mcp_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/nhost/nhost/cli/mcp/tools/schemas"
	"github.com/nhost/nhost/internal/lib/graphqlschema"
)

func schemaClient(t *testing.T, config string) *client.Client {
	t.Helper()

	path := filepath.Join(t.TempDir(), "mcp.toml")
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}

	c, _ := startClient(t, path)

	return c
}

func getSchema(t *testing.T, c *client.Client, args map[string]any, wantError bool) string {
	t.Helper()

	req := mcp.CallToolRequest{}
	req.Params.Name = schemas.ToolGetSchemaName
	req.Params.Arguments = args

	result, err := c.CallTool(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}

	if result.IsError != wantError || len(result.Content) != 1 {
		t.Fatalf("unexpected get-schema result: %v", result)
	}

	text, ok := result.Content[0].(mcp.TextContent)
	if !ok {
		t.Fatalf("expected text, got %T", result.Content[0])
	}

	return text.Text
}

func testCloudOnly(t *testing.T) {
	t.Helper()

	c := schemaClient(t, "[cloud]\n")

	tools, err := c.ListTools(t.Context(), mcp.ListToolsRequest{})
	if err != nil {
		t.Fatal(err)
	}

	for _, tool := range tools.Tools {
		if tool.Name != schemas.ToolGetSchemaName {
			continue
		}

		subdomain, ok := tool.InputSchema.Properties["subdomain"].(map[string]any)
		if !ok || subdomain["type"] != "string" {
			t.Fatalf("expected string subdomain, got %v", subdomain)
		}

		if _, exists := subdomain["enum"]; exists {
			t.Errorf("unexpected enum for empty project list: %v", subdomain)
		}

		args := map[string]any{"service": "cloud", "summary": true, "depth": 1}

		result := getSchema(t, c, args, false)
		if !strings.Contains(result, `"app"`) || !json.Valid([]byte(result)) {
			t.Errorf("expected Cloud summary, got %.200s", result)
		}

		return
	}

	t.Fatal("get-schema not registered")
}

func projectEndpoint(t *testing.T, wantQuery string) string {
	t.Helper()

	const response = `{"data":{"__schema":{
		"queryType":{"kind":"OBJECT","name":"Query","fields":[
			{"name":"todos","type":{"kind":"OBJECT","name":"Todo"}}]},
		"types":[{"kind":"OBJECT","name":"Todo","fields":[
			{"name":"title","description":"Task label","type":{"kind":"SCALAR","name":"String"}}]}]
	}}}`

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if wantQuery == "" {
			t.Error("invalid arguments must not reach the project")
		}

		if role := r.Header.Get("X-Hasura-Role"); role != "user" {
			t.Errorf("expected user role, got %q", role)
		}

		var request struct {
			Query string `json:"query"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}

		if request.Query != wantQuery {
			t.Errorf("unexpected introspection query: %.80s", request.Query)
		}

		if _, err := w.Write([]byte(response)); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)

	return server.URL
}

func testProjectDiscovery(t *testing.T) {
	t.Helper()

	tests := []struct {
		name      string
		args      map[string]any
		query     string
		want      string
		exclude   string
		wantError bool
	}{
		{
			name:  "default summary",
			args:  map[string]any{"role": "user", "subdomain": "local"},
			query: graphqlschema.SummaryIntrospectionQuery,
			want:  `"todos"`,
		},
		{
			name:  "depth alone keeps the summary",
			args:  map[string]any{"role": "user", "subdomain": "local", "depth": 1},
			query: graphqlschema.SummaryIntrospectionQuery,
			want:  `"todos"`,
		},
		{
			name: "depth limits all operations when summary is false",
			args: map[string]any{
				"role":      "user",
				"subdomain": "local",
				"summary":   false,
				"depth":     0,
			},
			query:   graphqlschema.IntrospectionQuery,
			want:    "todos: Todo",
			exclude: "type Todo",
		},
		{
			name: "search descriptions",
			args: map[string]any{
				"service":   "project",
				"role":      "user",
				"subdomain": "local",
				"search":    "label",
			},
			query: graphqlschema.IntrospectionQuery,
			want:  "Todo.title",
		},
		{
			name: "direct types",
			args: map[string]any{
				"role":      "user",
				"subdomain": "local",
				"queries":   []string{"todos"},
			},
			query: graphqlschema.IntrospectionQuery,
			want:  "Task label",
		},
		{
			name: "signatures",
			args: map[string]any{
				"role":      "user",
				"subdomain": "local",
				"queries":   []string{"todos"},
				"depth":     0,
			},
			query:   graphqlschema.IntrospectionQuery,
			want:    "todos: Todo",
			exclude: "type Todo",
		},
		{
			name: "unknown operation",
			args: map[string]any{
				"role":      "user",
				"subdomain": "local",
				"queries":   []string{"missing"},
			},
			query:     graphqlschema.IntrospectionQuery,
			want:      `unknown query "missing"`,
			wantError: true,
		},
		{
			name:      "missing role",
			args:      map[string]any{"subdomain": "local"},
			want:      "project requires role and subdomain",
			wantError: true,
		},
		{
			name:      "missing subdomain",
			args:      map[string]any{"role": "user"},
			want:      "project requires role and subdomain",
			wantError: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := schemaClient(t, fmt.Sprintf(`[[projects]]
subdomain = "local"
region = "local"
graphql_url = %q
admin_secret = "test"
`, projectEndpoint(t, tt.query)))

			got := getSchema(t, c, tt.args, tt.wantError)
			if !strings.Contains(got, tt.want) ||
				(tt.exclude != "" && strings.Contains(got, tt.exclude)) {
				t.Errorf("unexpected get-schema output: %.300s", got)
			}
		})
	}
}
