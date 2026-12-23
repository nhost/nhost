package composer

import (
	"strings"

	"github.com/nhost/nhost/services/constellation/connector/sql/pgtypes"
	"github.com/nhost/nhost/services/constellation/graph"
)

// publishedScalarNames maps every scalar with an illegal GraphQL name, such as
// "text[]", to the name to publish. The illegal name identifies the type until
// then, so merging is unaffected. The published name gets a pg_ prefix while any
// role of any connector uses it for another kind of type, so all roles share one
// name.
func publishedScalarNames(roleSchemas map[string]map[string]*graph.Schema) map[string]string {
	names := make(map[string]string)

	for _, schemas := range roleSchemas {
		for _, schema := range schemas {
			for _, scalar := range schema.Scalars {
				name := pgtypes.GraphQLName(scalar.Name)
				if name == scalar.Name || names[scalar.Name] != "" {
					continue
				}

				for scalarNameTaken(name, roleSchemas) {
					name = "pg_" + name
				}

				names[scalar.Name] = name
			}
		}
	}

	return names
}

func scalarNameTaken(name string, roleSchemas map[string]map[string]*graph.Schema) bool {
	// The fallback query root appends underscores until its name is free.
	if strings.TrimRight(name, "_") == "query_root" {
		return true
	}

	switch name {
	case "Int", "Float", "String", "Boolean", "ID", "Query", "Mutation", "Subscription",
		"mutation_root", "subscription_root":
		return true
	}

	for _, schemas := range roleSchemas {
		for _, schema := range schemas {
			if conflictsWithScalar(schema, name) {
				return true
			}
		}
	}

	return false
}
