package schemas

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/nhost/nhost/cli/mcp/graphql"
	"github.com/nhost/nhost/internal/lib/graphqlschema"
	"github.com/nhost/nhost/internal/lib/nhostclient"
)

const (
	ToolGetGraphqlSchemaName         = "project-get-graphql-schema"
	ToolGetGraphqlSchemaInstructions = "List operations, search by intent, or select queries and mutations for SDL. " +
		"Use service cloud for the bundled Cloud API or project for live project introspection."
)

var (
	ErrNotFound           = errors.New("not found")
	ErrInvalidRequestBody = errors.New("invalid request body")
)

type GetGraphqlSchemaRequest struct {
	Role             string `json:"role"`
	ProjectSubdomain string `json:"projectSubdomain"`
}

func (t *Tool) handleProjectGraphqlSchema(
	ctx context.Context,
	role string,
	subdomain string,
	options graphqlschema.Options,
) (string, error) {
	project, err := t.cfg.Projects.Get(subdomain)
	if err != nil {
		return "", fmt.Errorf("failed to get project by subdomain: %w", err)
	}

	authInterceptor, err := project.GetAuthInterceptor()
	if err != nil {
		return "", fmt.Errorf("failed to get auth interceptor: %w", err)
	}

	interceptors := []func(ctx context.Context, req *http.Request) error{
		authInterceptor,
		nhostclient.WithRole(role),
	}

	var introspection graphqlschema.ResponseIntrospection
	if err := graphql.Query(
		ctx,
		project.GetGraphqlURL(),
		options.Query(),
		nil,
		&introspection,
		[]string{"*"},
		nil,
		interceptors...,
	); err != nil {
		return "", fmt.Errorf("failed to query GraphQL schema: %w", err)
	}

	schema, err := options.Render(introspection)
	if err != nil {
		return "", fmt.Errorf("inspecting project schema: %w", err)
	}

	return schema, nil
}
