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
				"role to use when executing queries. Keep in mind the schema depends on the role so if you retrieved the schema for a different role previously retrieve it for this role beforehand as it might differ", //nolint:lll
			),
		),
		mcp.WithString(
			"subdomain",
			mcp.Description(
				"Project to get the GraphQL schema for. Required when service is `project`",
			),
			mcp.Enum(t.cfg.Projects.Subdomains()...),
		),
		mcp.WithString(
			"search",
			mcp.Description(
				"Match all words in schema names and descriptions; use separately from selection",
			),
		),
		mcp.WithInteger(
			"depth",
			mcp.Description(
				"Reference levels: 0 for signatures, 1 for direct types (default for selected operations)",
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
	if args.Service == "cloud" {
		if t.cfg.Cloud == nil {
			return mcp.NewToolResultError("Cloud is not configured"), nil
		}

		snapshot, err := t.cloudSchema()
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		if !t.cfg.Cloud.EnableMutations {
			snapshot.Mutation = nil
		}

		schema, err := args.Inspect(snapshot)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		return mcp.NewToolResultText(schema), nil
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
