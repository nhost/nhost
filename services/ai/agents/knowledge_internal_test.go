package agents

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nhost/nhost/services/ai/agents/provider"
	"github.com/nhost/nhost/services/ai/agents/tool"
	"github.com/nhost/nhost/services/ai/knowledge"
)

func TestKnowledgeRegistryProtection(t *testing.T) {
	t.Parallel()

	const server = "https://example.test/mcp"

	unconfirmed := func(context.Context, string) (string, error) { return "", knowledge.ErrMutationUnconfirmed }
	ops := knowledge.Operations{
		Search:        unconfirmed,
		Read:          unconfirmed,
		Create:        unconfirmed,
		Update:        unconfirmed,
		Delete:        unconfirmed,
		UpdateContent: true,
	}
	registry := tool.NewRegistry()

	builtins := tool.NewKnowledge(ops)

	names := make([]string, 0, len(builtins))
	for _, builtin := range builtins {
		name := builtin.Definition().Name
		mustRegister(t, registry, builtin)

		if !isKnowledgeTool(name) || isKnowledgeTool(tool.MCPToolName(server, name)) {
			t.Fatalf("incorrect private payload classification: %s", name)
		}

		registry.SetRequiresApproval(name)
		names = append(names, name)
	}

	if len(names) != 5 {
		t.Fatal("expected all five tools")
	}

	applyMCPApprovalConfig(
		registry,
		map[string][]string{server: names},
		[]tool.MCPServerConfig{
			{
				URL: server,
				ToolOverrides: map[string]tool.MCPToolOverride{
					tool.MemoryCreate: {RequireApproval: false},
				},
			},
		},
	)

	if !registry.RequiresApproval(tool.MemoryCreate) {
		t.Fatal("MCP override cleared the memory approval flag")
	}

	result := executeTool(
		t.Context(),
		provider.ToolCall{Name: tool.MemoryCreate},
		registry,
		slog.Default(),
	)
	if result.status != statusInterrupted || !strings.Contains(result.Content, "outcome unknown") {
		t.Fatal("ambiguous write appeared to have failed definitively")
	}
}

func TestKnowledgeRegistryDiscovery(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, config string
		requests     int32
		tools        int
	}{
		{"absent", "", 1, 0},
		{"empty", `{}`, 1, 0},
		{"unavailable preserves web fetch", `{"web_fetch":{}}`, 1, 1},
		{"unavailable preserves graphql", `{"graphql":{"require_approval_queries":true}}`, 1, 3},
		{"malformed", `{`, 0, 0},
		{"null", `null`, 0, 0},
		{"malformed settings", `{"graphql":false}`, 0, 0},
		{"null flag", `{"graphql":{"require_approval_queries":null}}`, 0, 0},
		{"non-boolean", `{"graphql":{"require_approval_mutations":"yes"}}`, 0, 0},
		{
			"duplicate",
			`{"graphql":{"require_approval_queries":true,"require_approval_queries":false}}`,
			0,
			0,
		},
		{"unexpected flag", `{"graphql":{"require_approval_mutation":true}}`, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var attempts atomic.Int32

			endpoint := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					attempts.Add(1)

					if _, err := io.WriteString(
						w,
						`{"errors":[{"message":"private-result"}]}`,
					); err != nil {
						t.Error(err)
					}
				}),
			)
			t.Cleanup(endpoint.Close)

			s, err := knowledge.NewService(endpoint.URL, nil, nil)
			if err != nil {
				t.Fatal(err)
			}

			svc := &Service{tools: ToolConfig{Knowledge: s}}
			agent := testAgent()
			agent.ToolsConfig = []byte(tt.config)

			var logs strings.Builder

			registry, _ := svc.buildToolRegistry(
				t.Context(),
				newTurn("session", agent, nil),
				slog.New(slog.NewTextHandler(&logs, nil)),
				nil,
			)
			if attempts.Load() != tt.requests || registry.Len() != tt.tools ||
				registry.Len() == 3 && !registry.RequiresApproval("graphql_query") {
				t.Fatalf(
					"unexpected discovery or registry: %d attempts, %d tools",
					attempts.Load(),
					registry.Len(),
				)
			}

			assertNoKnowledgePayload(t, logs.String())
		})
	}
}
