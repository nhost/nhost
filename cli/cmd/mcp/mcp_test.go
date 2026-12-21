package mcp_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/nhost/nhost/cli/clienv"
	nhostmcp "github.com/nhost/nhost/cli/cmd/mcp"
	"github.com/nhost/nhost/cli/cmd/mcp/start"
	"github.com/nhost/nhost/cli/mcp/resources"

	"github.com/nhost/nhost/cli/mcp/tools/cloud"
	"github.com/nhost/nhost/cli/mcp/tools/docs"
	"github.com/nhost/nhost/cli/mcp/tools/project"
	"github.com/nhost/nhost/cli/mcp/tools/schemas"
	"github.com/urfave/cli/v3"
)

func TestStart(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("NHOST_PAT", "test-pat")

	// Build the MCP server by running the CLI command with a custom action
	// that calls BuildServer and captures the result.
	var mcpServer *mcp.ServerResult

	mcpCmd := nhostmcp.Command()

	flags, err := clienv.Flags()
	if err != nil {
		t.Fatalf("failed to get clienv flags: %v", err)
	}

	mcpCmd.Flags = append(mcpCmd.Flags, flags...)

	for _, sub := range mcpCmd.Commands {
		if sub.Name == "start" {
			sub.Action = func(ctx context.Context, cmd *cli.Command) error {
				s, err := start.BuildServer(ctx, cmd)
				if err != nil {
					return fmt.Errorf("problem building server: %w", err)
				}

				mcpClient, err := client.NewInProcessClient(s)
				if err != nil {
					t.Fatalf("failed to create in-process client: %v", err)
				}

				t.Cleanup(func() { mcpClient.Close() })

				runTests(t, mcpClient) //nolint:contextcheck

				return nil
			}
		}
	}

	if err := mcpCmd.Run(
		context.Background(),
		[]string{
			"main",
			"start",
			"--config-file=testdata/sample.toml",
		},
	); err != nil {
		t.Fatalf("failed to run mcp command: %v", err)
	}

	_ = mcpServer
}

func runTests(t *testing.T, mcpClient *client.Client) { //nolint:maintidx
	t.Helper()

	if err := mcpClient.Start(t.Context()); err != nil {
		t.Fatalf("failed to start mcp client: %v", err)
	}

	initRequest := mcp.InitializeRequest{}
	initRequest.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	initRequest.Params.ClientInfo = mcp.Implementation{
		Name:    "example-client",
		Version: "1.0.0",
	}

	res, err := mcpClient.Initialize(
		context.Background(),
		initRequest,
	)
	if err != nil {
		t.Fatalf("failed to initialize mcp client: %v", err)
	}

	testCloudDiscovery(t, mcpClient)

	if diff := cmp.Diff(
		res,
		//nolint:tagalign
		&mcp.InitializeResult{
			ProtocolVersion: "2026-07-28",
			Capabilities: mcp.ServerCapabilities{
				Elicitation:  nil,
				Experimental: nil,
				Logging:      nil,
				Prompts:      nil,
				Resources: &struct {
					Subscribe   bool "json:\"subscribe,omitempty\""
					ListChanged bool "json:\"listChanged,omitempty\""
				}{
					Subscribe:   false,
					ListChanged: false,
				},
				Sampling: nil,
				Tools: &struct {
					ListChanged bool "json:\"listChanged,omitempty\""
				}{
					ListChanged: true,
				},
			},
			ServerInfo: mcp.Implementation{
				Name:    "mcp",
				Version: "",
			},
			Instructions: start.ServerInstructions + `

Configured projects:
- local (local): Local development project running via the Nhost CLI
- asdasdasdasdasd (eu-central-1): Staging project for my awesome app
- qweqweqweqweqwe (us-east-1): Production project for my awesome app

The following resources are available:

- schema://nhost-cloud: Schema to interact with the Nhost Cloud. Projects are equivalent
to apps in the schema. IDs are typically uuids.
- schema://graphql-management: GraphQL's management schema for an Nhost project.
This tool is useful to properly understand how manage hasura metadata, migrations,
permissions, remote schemas, etc.
- schema://nhost.toml: Cuelang schema for the nhost.toml configuration file. Run nhost
config validate after making changes to your nhost.toml file to ensure it is valid.
`,
			Meta: nil,
		},
	); diff != "" {
		t.Errorf("ServerInfo mismatch (-want +got):\n%s", diff)
	}

	tools, err := mcpClient.ListTools(
		context.Background(),
		mcp.ListToolsRequest{},
	)
	if err != nil {
		t.Fatalf("failed to list tools: %v", err)
	}

	if diff := cmp.Diff(
		tools,

		&mcp.ListToolsResult{
			Tools: []mcp.Tool{
				{
					Name:        "cloud-graphql-query",
					Description: cloud.ToolGraphqlQueryInstructions,
					InputSchema: mcp.ToolInputSchema{
						Type: "object",
						Properties: map[string]any{
							"query": map[string]any{
								"description": "graphql query to perform",
								"type":        "string",
							},
							"variables": map[string]any{
								"description": "variables to use in the query",
								"type":        "string",
							},
						},
						Required: []string{"query"},
					},
					Annotations: mcp.ToolAnnotation{
						Title:           "Perform GraphQL Query on Nhost Cloud Platform",
						ReadOnlyHint:    new(false),
						DestructiveHint: new(true),
						IdempotentHint:  new(false),
						OpenWorldHint:   new(true),
					},
				},
				{
					Name:        "get-schema",
					Description: schemas.ToolGetGraphqlSchemaInstructions,
					InputSchema: mcp.ToolInputSchema{
						Type: "object",
						Properties: map[string]any{
							"role": map[string]any{
								"description": string(
									"role to use when executing queries. Keep in mind the schema depends on the role so if you retrieved the schema for a different role previously retrieve it for this role beforehand as it might differ",
								),
								"type": string("string"),
							},
							"subdomain": map[string]any{
								"description": string(
									"Project to get the GraphQL schema for. Required when service is `project`",
								),
								"enum": []any{
									string("local"),
									string("asdasdasdasdasd"),
									string("qweqweqweqweqwe"),
								},
								"type": string("string"),
							},
							"mutations": map[string]any{
								"description": string("list of mutations to fetch"),
								"type":        string("array"),
								"items":       map[string]any{"type": string("string")},
							},
							"queries": map[string]any{
								"description": string("list of queries to fetch"),
								"type":        string("array"),
								"items":       map[string]any{"type": string("string")},
							},
							"search": map[string]any{
								"type":        "string",
								"description": "Match all words in schema names and descriptions; use separately from selection",
							},
							"depth": map[string]any{
								"type":        "integer",
								"description": "Reference levels: 0 for signatures, 1 for direct types (default for selected operations)",
							},
							"service": map[string]any{
								"type":    "string",
								"default": "project",
								"enum":    []any{"project", "cloud"},
							},
							"summary": map[string]any{
								"default":     bool(true),
								"description": string("only return a summary of the schema"),
								"type":        string("boolean"),
							},
						},
						Required: []string{},
					},
					Annotations: mcp.ToolAnnotation{
						Title:           "Get GraphQL/API schema for various services",
						ReadOnlyHint:    new(true),
						DestructiveHint: new(false),
						IdempotentHint:  new(true),
						OpenWorldHint:   new(true),
					},
				},
				{
					Name:        "graphql-query",
					Description: project.ToolGraphqlQueryInstructions,
					InputSchema: mcp.ToolInputSchema{
						Type: "object",
						Properties: map[string]any{
							"query": map[string]any{
								"description": "graphql query to perform",
								"type":        "string",
							},
							"subdomain": map[string]any{
								"description": "Project to perform the GraphQL query against",
								"type":        "string",
								"enum": []any{
									string("local"),
									string("asdasdasdasdasd"),
									string("qweqweqweqweqwe"),
								},
							},
							"role": map[string]any{
								"description": "role to use when executing queries. Keep in mind the schema depends on the role so if you retrieved the schema for a different role previously retrieve it for this role beforehand as it might differ",
								"type":        "string",
							},
							"userId": map[string]any{
								"description": string(
									"Overrides X-Hasura-User-Id in the GraphQL query/mutation. Credentials must allow it (i.e. admin secret must be in use)",
								),
								"type": string("string"),
							},
							"variables": map[string]any{
								"description": "variables to use in the query",
								"type":        "string",
							},
						},
						Required: []string{"query", "subdomain", "role"},
					},
					Annotations: mcp.ToolAnnotation{
						Title:           "Perform GraphQL Query on Nhost Project running on Nhost Cloud",
						ReadOnlyHint:    new(false),
						DestructiveHint: new(true),
						IdempotentHint:  new(false),
						OpenWorldHint:   new(true),
					},
				},
				{
					Name:        "list",
					Description: docs.ToolListInstructions,
					InputSchema: mcp.ToolInputSchema{
						Type: "object",
						Properties: map[string]any{
							"grouped": map[string]any{
								"description": string(
									"Show pages organized by top-level section",
								),
								"type": string("boolean"),
							},
							"summary": map[string]any{
								"description": string(
									"Show page descriptions",
								),
								"type": string("boolean"),
							},
						},
						Required: []string{},
					},
					Annotations: mcp.ToolAnnotation{
						Title:           "List Nhost Docs",
						ReadOnlyHint:    new(true),
						IdempotentHint:  new(true),
						DestructiveHint: new(false),
						OpenWorldHint:   new(false),
					},
				},
				{
					Name:        "manage-graphql",
					Description: project.ToolManageGraphqlInstructions,
					InputSchema: mcp.ToolInputSchema{
						Type: "object",
						Properties: map[string]any{
							"body": map[string]any{
								"description": "The body for the HTTP request",
								"type":        "string",
							},
							"path": map[string]any{
								"description": "The path for the HTTP request",
								"type":        "string",
							},
							"subdomain": map[string]any{
								"description": "Project to perform the GraphQL management operation against",
								"type":        "string",
								"enum": []any{
									string("local"),
									string("asdasdasdasdasd"),
									string("qweqweqweqweqwe"),
								},
							},
						},
						Required: []string{"subdomain", "path", "body"},
					},
					Annotations: mcp.ToolAnnotation{
						Title:           "Manage GraphQL's Metadata on an Nhost Development Project",
						ReadOnlyHint:    new(false),
						DestructiveHint: new(true),
						IdempotentHint:  new(true),
						OpenWorldHint:   new(true),
					},
				},
				{
					Name:        "read_page",
					Description: docs.ToolReadPageInstructions,
					InputSchema: mcp.ToolInputSchema{
						Type: "object",
						Properties: map[string]any{
							"path": map[string]any{
								"description": string(
									"The documentation page path (e.g., /products/auth/overview or products/auth/overview)",
								),
								"type": string("string"),
							},
						},
						Required: []string{"path"},
					},
					Annotations: mcp.ToolAnnotation{
						Title:           "Read Nhost Documentation Page",
						ReadOnlyHint:    new(true),
						IdempotentHint:  new(true),
						DestructiveHint: new(false),
						OpenWorldHint:   new(false),
					},
				},
				{
					Name:        "search",
					Description: docs.ToolSearchInstructions,
					InputSchema: mcp.ToolInputSchema{
						Type: "object",
						Properties: map[string]any{
							"query": map[string]any{
								"description": string("The search query"),
								"type":        string("string"),
							},
							"limit": map[string]any{
								"description": string(
									"Maximum number of results to return (default: 10)",
								),
								"type": string("number"),
							},
						},
						Required: []string{"query"},
					},
					Annotations: mcp.ToolAnnotation{
						Title:           "Search Nhost Docs",
						ReadOnlyHint:    new(true),
						IdempotentHint:  new(true),
						DestructiveHint: new(false),
						OpenWorldHint:   new(false),
					},
				},
			},
		},
		cmpopts.SortSlices(func(a, b mcp.Tool) bool {
			return a.Name < b.Name
		}),
		cmpopts.IgnoreFields(mcp.PaginatedResult{}, "CacheableResult"),
		cmpopts.IgnoreFields(mcp.ToolInputSchema{}, "PropertyOrder"),
	); diff != "" {
		t.Errorf("ListToolsResult mismatch (-want +got):\n%s", diff)
	}

	resourceList, err := mcpClient.ListResources(
		context.Background(),
		mcp.ListResourcesRequest{},
	)
	if err != nil {
		t.Fatalf("failed to list resources: %v", err)
	}

	if diff := cmp.Diff(
		resourceList,

		&mcp.ListResourcesResult{
			Resources: []mcp.Resource{
				{
					Annotations: &mcp.Annotations{
						Audience: []mcp.Role{mcp.RoleAssistant},
						Priority: new(1.0),
					},
					URI:         "schema://graphql-management",
					Name:        "graphql-management",
					Description: resources.GraphqlManagementDescription,
					MIMEType:    "text/plain",
				},

				{
					Annotations: &mcp.Annotations{
						Audience: []mcp.Role{mcp.RoleAssistant},
						Priority: new(1.0),
					},
					URI:         "schema://nhost-cloud",
					Name:        "nhost-cloud",
					Description: resources.CloudDescription,
					MIMEType:    "text/plain",
				},
				{
					Annotations: &mcp.Annotations{
						Audience: []mcp.Role{mcp.RoleAssistant},
						Priority: new(1.0),
					},
					URI:         "schema://nhost.toml",
					Name:        "nhost.toml",
					Description: resources.NhostTomlResourceDescription,
					MIMEType:    "text/plain",
				},
			},
		},
		cmpopts.IgnoreFields(mcp.PaginatedResult{}, "CacheableResult"),
	); diff != "" {
		t.Errorf("ListResourcesResult mismatch (-want +got):\n%s", diff)
	}

	if res.Capabilities.Prompts != nil {
		prompts, err := mcpClient.ListPrompts(
			context.Background(),
			mcp.ListPromptsRequest{},
		)
		if err != nil {
			t.Fatalf("failed to list prompts: %v", err)
		}

		if diff := cmp.Diff(
			prompts,

			&mcp.ListPromptsResult{
				Prompts: []mcp.Prompt{},
			},
		); diff != "" {
			t.Errorf("ListPromptsResult mismatch (-want +got):\n%s", diff)
		}
	}
}

func testCloudDiscovery(t *testing.T, c *client.Client) {
	t.Helper()

	t.Run("unknown operation", func(t *testing.T) {
		req := mcp.CallToolRequest{}
		req.Params.Name = "get-schema"
		req.Params.Arguments = map[string]any{"service": "cloud", "queries": []string{"unknown"}}

		result, err := c.CallTool(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}

		if !result.IsError {
			t.Fatal("expected a tool error for an unknown query")
		}
	})

	cases := []struct {
		name          string
		args          map[string]any
		want, exclude string
	}{
		{
			"search",
			map[string]any{"service": "cloud", "search": "pause project"},
			"apps.desiredState",
			"_order_by.desiredState",
		},
		{
			"selection",
			map[string]any{"service": "cloud", "mutations": []string{"updateApp"}, "depth": 1},
			"desiredState: 6",
			"billingTransferApp(",
		},
		{
			"signatures",
			map[string]any{"service": "cloud", "queries": []string{"app"}, "depth": 0},
			"app(",
			"type apps {",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := mcp.CallToolRequest{}
			req.Params.Name = "get-schema"
			req.Params.Arguments = tc.args

			result, err := c.CallTool(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}

			if result.IsError || len(result.Content) == 0 {
				t.Fatalf("unexpected result: %v", result)
			}

			text, ok := result.Content[0].(mcp.TextContent)
			// Return JSON matches or SDL directly, not a second encoded MCP result.
			if !ok || strings.HasPrefix(text.Text, "{") || !strings.Contains(text.Text, tc.want) ||
				strings.Contains(text.Text, tc.exclude) {
				t.Fatalf("unexpected schema output: %.300s", text.Text)
			}
		})
	}
}
