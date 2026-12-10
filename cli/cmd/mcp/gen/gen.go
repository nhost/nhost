package gen

import (
	"context"
	"fmt"
	"strings"

	"github.com/nhost/nhost/cli/clienv"
	"github.com/nhost/nhost/cli/mcp/graphql"
	"github.com/urfave/cli/v3"
)

const (
	flagNhostGraphqlURL = "nhost-graphql-url"
	flagWithMutations   = "with-mutations"
)

func Command() *cli.Command {
	return &cli.Command{ //nolint:exhaustruct
		Name:  "gen",
		Usage: "Generate GraphQL schema for Nhost Cloud",
		Flags: []cli.Flag{
			&cli.StringFlag{ //nolint:exhaustruct
				Name:    flagNhostGraphqlURL,
				Usage:   "Nhost GraphQL URL",
				Hidden:  true,
				Value:   "https://otsispdzcwxyqzbfntmj.graphql.eu-central-1.nhost.run/v1",
				Sources: cli.EnvVars("NHOST_GRAPHQL_URL"),
			},
			&cli.BoolFlag{ //nolint:exhaustruct
				Name:    flagWithMutations,
				Usage:   "Include mutations in the generated schema",
				Value:   false,
				Sources: cli.EnvVars("WITH_MUTATIONS"),
			},
		},
		Action: action,
	}
}

func buildFilter(withMutations bool) graphql.Filter {
	filter := graphql.Filter{
		AllowQueries: []graphql.Queries{
			{Name: "organizations", DisableNesting: true},
			{Name: "organization", DisableNesting: true},
			{Name: "app", DisableNesting: true},
			{Name: "apps", DisableNesting: true},
			{Name: "regions", DisableNesting: true},
			{Name: "config", DisableNesting: false},
		},
		AllowMutations: []graphql.Queries{},
	}

	if withMutations {
		filter.AllowMutations = []graphql.Queries{
			{Name: "updateConfig", DisableNesting: false},
			{Name: "insertApp", DisableNesting: true},
			{Name: "billingDeleteApp", DisableNesting: true},
		}
	}

	return filter
}

// missingOperations returns the filtered operations that the introspected schema
// doesn't have. ParseSchema skips them silently, so a renamed operation or one
// hidden from the caller's role would otherwise vanish from the generated schema.
func missingOperations(
	introspection graphql.ResponseIntrospection,
	filter graphql.Filter,
) []string {
	schema := introspection.Data.Schema

	available := make(map[string]bool)
	for _, f := range schema.QueryType.Fields {
		available["query "+f.Name] = true
	}

	if schema.MutationType != nil {
		for _, f := range schema.MutationType.Fields {
			available["mutation "+f.Name] = true
		}
	}

	var missing []string

	for _, q := range filter.AllowQueries {
		if !available["query "+q.Name] {
			missing = append(missing, "query "+q.Name)
		}
	}

	for _, m := range filter.AllowMutations {
		if !available["mutation "+m.Name] {
			missing = append(missing, "mutation "+m.Name)
		}
	}

	return missing
}

func action(ctx context.Context, cmd *cli.Command) error {
	ce := clienv.FromCLI(cmd)

	interceptor, err := ce.NewCloudInterceptor(ctx)
	if err != nil {
		return cli.Exit(err.Error(), 1)
	}

	var introspection graphql.ResponseIntrospection
	if err := graphql.Query(
		ctx,
		cmd.String(flagNhostGraphqlURL),
		graphql.IntrospectionQuery,
		nil,
		&introspection,
		[]string{"*"},
		nil,
		interceptor,
	); err != nil {
		return cli.Exit(err.Error(), 1)
	}

	filter := buildFilter(cmd.Bool(flagWithMutations))
	if missing := missingOperations(introspection, filter); len(missing) > 0 {
		return cli.Exit(
			"operations not found in the Nhost Cloud schema: "+strings.Join(missing, ", "),
			1,
		)
	}

	schema := graphql.ParseSchema(introspection, filter)

	fmt.Print(schema) //nolint:forbidigo

	return nil
}
