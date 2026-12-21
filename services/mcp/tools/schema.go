package tools

import (
	"context"

	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
	"github.com/nhost/nhost/cli/mcp/graphql"
	"github.com/nhost/nhost/internal/lib/graphqlschema"
)

const (
	ToolGetSchemaName = "get-schema"
	//nolint:lll
	DefaultSchemaInstructions = `Get the GraphQL schema for the configured endpoint. List operations by default. Search by intent or select queries and mutations for SDL. Set summary to false without filters for full SDL.`
)

type GetSchemaRequest = graphqlschema.Options

func (t *Tool) RegisterSchema(mcpServer *mcpserver.MCPServer) {
	description := t.schemaInstructions
	if description == "" {
		description = DefaultSchemaInstructions
	}

	schemaTool := mcp.NewTool(
		ToolGetSchemaName,
		mcp.WithDescription(description),
		mcp.WithToolAnnotation(
			mcp.ToolAnnotation{
				Title:           "Get GraphQL Schema",
				ReadOnlyHint:    new(true),
				DestructiveHint: new(false),
				IdempotentHint:  new(true),
				OpenWorldHint:   new(true),
			},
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
		mcp.WithBoolean(
			"summary",
			mcp.Description("only return a summary of the schema"),
			mcp.DefaultBool(true),
		),
		mcp.WithArray(
			"queries",
			mcp.WithStringItems(),
			mcp.Description("list of query names to include in the schema"),
		),
		mcp.WithArray(
			"mutations",
			mcp.WithStringItems(),
			mcp.Description("list of mutation names to include in the schema"),
		),
	)
	mcpServer.AddTool(schemaTool, mcp.NewTypedToolHandler(t.handleGetSchema))
}

func (t *Tool) handleGetSchema(
	ctx context.Context, _ mcp.CallToolRequest, args GetSchemaRequest,
) (*mcp.CallToolResult, error) {
	var introspection graphqlschema.ResponseIntrospection
	if err := graphql.Query(
		ctx,
		t.graphqlEndpoint,
		args.Query(),
		nil,
		&introspection,
		[]string{"*"},
		nil,
		authorizationInterceptor,
	); err != nil {
		return mcp.NewToolResultErrorFromErr("failed to query GraphQL schema", err), nil
	}

	schema, err := args.Render(introspection)
	if err != nil {
		return mcp.NewToolResultErrorFromErr("failed to inspect schema", err), nil
	}

	return mcp.NewToolResultText(schema), nil
}
