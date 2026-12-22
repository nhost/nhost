package gen

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/nhost/nhost/cli/clienv"
	"github.com/nhost/nhost/cli/cmd/cloud"
	"github.com/nhost/nhost/cli/mcp/graphql"
	"github.com/nhost/nhost/internal/lib/graphqlschema"
	"github.com/urfave/cli/v3"
	"github.com/vektah/gqlparser/v2/ast"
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
			&cli.BoolFlag{ //nolint:exhaustruct
				Name:  "bundled",
				Usage: "Generate from the bundled user-role Cloud schema without a login",
			},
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

// Keep the resource focused on common operations. get-schema can inspect any
// available operation. Configuration requires deeply nested input definitions.
func resource(schema *ast.Schema, withMutations bool) string {
	queries := []string{"organizations", "organization", "app", "apps", "regions", "config"}

	var mutations, configMutations []string
	if withMutations {
		mutations = []string{"updateConfig", "insertApp", "billingDeleteApp", "updateApp"}
		configMutations = []string{"updateConfig"}
	}

	doc := graphqlschema.Select(schema, queries, mutations, 1)

	config := graphqlschema.Select(schema, []string{"config"}, configMutations, math.MaxUint)
	for _, def := range config.Definitions {
		if doc.Definitions.ForName(def.Name) == nil {
			doc.Definitions = append(doc.Definitions, def)
		}
	}

	addFilterInputs(schema, doc)

	return string(graphqlschema.Format(doc))
}

// Keep the operators for each exposed filter without expanding relationships.
// Visit appended inputs too: jsonb comparisons reference a cast input.
func addFilterInputs(schema *ast.Schema, doc *ast.SchemaDocument) {
	for i := 0; i < len(doc.Definitions); i++ {
		def := doc.Definitions[i]
		if def.Kind != ast.InputObject {
			continue
		}

		for _, field := range def.Fields {
			name := field.Type.Name()
			if !strings.HasSuffix(name, "_comparison_exp") &&
				!strings.HasSuffix(name, "_cast_exp") {
				continue
			}

			if input := schema.Types[name]; input != nil && doc.Definitions.ForName(name) == nil {
				doc.Definitions = append(doc.Definitions, input)
			}
		}
	}
}

func action(ctx context.Context, cmd *cli.Command) error {
	if cmd.Bool("bundled") {
		schema, err := cloud.LoadSnapshot()
		if err != nil {
			return cli.Exit(err.Error(), 1)
		}

		fmt.Print(resource(schema, cmd.Bool(flagWithMutations))) //nolint:forbidigo

		return nil
	}

	ce := clienv.FromCLI(cmd)

	interceptor, err := ce.NewCloudInterceptor(ctx)
	if err != nil {
		return cli.Exit(err.Error(), 1)
	}

	var introspection graphqlschema.ResponseIntrospection
	if err := graphql.Query(
		ctx,
		cmd.String(flagNhostGraphqlURL),
		graphqlschema.IntrospectionQuery,
		nil,
		&introspection,
		[]string{"*"},
		nil,
		interceptor,
	); err != nil {
		return cli.Exit(err.Error(), 1)
	}

	schema := resource(introspection.Data.Schema.AST(), cmd.Bool(flagWithMutations))
	fmt.Print(schema) //nolint:forbidigo

	return nil
}
