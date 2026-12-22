package schemas

import (
	"context"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/nhost/nhost/cli/mcp/config"
	"github.com/nhost/nhost/internal/lib/graphqlschema"
	"github.com/vektah/gqlparser/v2/ast"
)

const ToolGetSchemaName = "get-schema"

type Tool struct {
	cfg         *config.Config
	cloudSchema func() (*ast.Schema, error)
}

func NewTool(
	cfg *config.Config,
	cloudSchema func() (*ast.Schema, error),
) *Tool {
	return &Tool{cfg: cfg, cloudSchema: cloudSchema}
}

func (t *Tool) Register(mcpServer *server.MCPServer) {
	subdomain := []mcp.PropertyOption{
		mcp.Description(
			"Project to get the GraphQL schema for. Required when service is `project`",
		),
	}
	if names := t.cfg.Projects.Subdomains(); len(names) > 0 {
		subdomain = append(subdomain, mcp.Enum(names...))
	}

	queryTool := mcp.NewTool(
		ToolGetSchemaName,
		mcp.WithDescription(ToolGetGraphqlSchemaInstructions),
		mcp.WithToolAnnotation(
			mcp.ToolAnnotation{
				Title:           "Get GraphQL/API schema for various services",
				ReadOnlyHint:    new(true),
				DestructiveHint: new(false),
				IdempotentHint:  new(true),
				OpenWorldHint:   new(true),
			},
		),
		mcp.WithString(
			"role",
			mcp.Description(
				"Required when service is `project`. The schema depends on the role. Fetch it again if you change roles.",
			),
		),
		mcp.WithString("subdomain", subdomain...),
		mcp.WithString(
			"search",
			mcp.Description(
				"Match all words in schema names and descriptions; use separately from selection",
			),
		),
		mcp.WithInteger(
			"depth",
			mcp.Description(
				"Reference levels: 0 for signatures, 1 for direct types (default for selected operations). "+
					"Deeper types are named but not defined. Increase depth to include them.",
			),
		),
		mcp.WithString("service", mcp.Enum("project", "cloud"), mcp.DefaultString("project")),
		mcp.WithBoolean(
			"summary",
			mcp.Description("only return a summary of the schema"),
			mcp.DefaultBool(true),
		),
		mcp.WithArray(
			"queries",
			mcp.WithStringItems(),
			mcp.Description("list of queries to fetch"),
		),
		mcp.WithArray(
			"mutations",
			mcp.WithStringItems(),
			mcp.Description("list of mutations to fetch"),
		),
	)

	mcpServer.AddTool(queryTool, mcp.NewTypedToolHandler(t.handle))
}

type HandleRequest struct {
	graphqlschema.Options

	Role      string `json:"role,omitempty"`
	Subdomain string `json:"subdomain,omitempty"`
	Service   string `json:"service,omitempty"`
}

func (t *Tool) handle(
	ctx context.Context, _ mcp.CallToolRequest, args HandleRequest,
) (*mcp.CallToolResult, error) {
	// In the CLI, depth limits SDL but does not request it by itself.
	if args.Search == "" && args.Queries == nil && args.Mutations == nil &&
		(args.Summary == nil || *args.Summary) {
		args.Depth = nil
	}

	if args.Service == "cloud" {
		return t.handleCloud(args.Options)
	}

	if (args.Service != "" && args.Service != "project") || args.Role == "" ||
		args.Subdomain == "" {
		return mcp.NewToolResultError("project requires role and subdomain"), nil
	}

	schema, err := t.handleProjectGraphqlSchema(
		ctx, args.Role, args.Subdomain, args.Options,
	)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	return mcp.NewToolResultText(schema), nil
}

func (t *Tool) handleCloud(options graphqlschema.Options) (*mcp.CallToolResult, error) {
	if t.cfg.Cloud == nil {
		return mcp.NewToolResultError("Cloud is not configured"), nil
	}

	if !t.cfg.Cloud.EnableMutations && len(options.Mutations) > 0 {
		return mcp.NewToolResultError(
			"Cloud mutations are disabled. To enable them, set enable_mutations = true " +
				"in the [cloud] section of the MCP configuration file and restart the server.",
		), nil
	}

	snapshot, err := t.cloudSchema()
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	if !t.cfg.Cloud.EnableMutations {
		snapshot.Mutation = nil
	}

	schema, err := options.Inspect(snapshot)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	return mcp.NewToolResultText(schema), nil
}
