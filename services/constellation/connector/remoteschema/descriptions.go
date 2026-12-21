package remoteschema

import (
	"cmp"
	"slices"

	"github.com/nhost/nhost/services/constellation/graph"
	"github.com/vektah/gqlparser/v2/ast"
)

// Permissions define the entire shape, including hidden preset arguments. Only
// copy text onto existing coordinates; never add a node from the admin schema.
func inheritDescriptions(roles map[string]*graph.Schema, upstream *graph.Schema) {
	if len(roles) == 0 {
		return
	}

	defs := make(map[string]*ast.Definition)
	for _, def := range upstream.ToAST().Definitions {
		defs[def.Name] = def
	}

	for _, role := range roles {
		inheritTypes(role, upstream, defs)
	}
}

// A role can name its roots independently of upstream. Never fall back to a
// same-named object if the upstream schema lacks the corresponding operation.
func upstreamObjectName(name string, role, upstream *graph.Schema) string {
	var root *string
	switch {
	case role.QueryType != nil && name == *role.QueryType:
		root = upstream.QueryType
	case role.MutationType != nil && name == *role.MutationType:
		root = upstream.MutationType
	case role.SubscriptionType != nil && name == *role.SubscriptionType:
		root = upstream.SubscriptionType
	default:
		return name
	}

	if root == nil {
		return ""
	}

	return *root
}

func inheritTypes(role, upstream *graph.Schema, defs map[string]*ast.Definition) {
	for _, t := range role.Types {
		if d := defs[upstreamObjectName(t.Name, role, upstream)]; d != nil && d.Kind == ast.Object {
			t.Description = cmp.Or(t.Description, d.Description)
			inheritFields(t.Fields, d.Fields)
		}
	}

	for _, t := range role.Interfaces {
		if d := defs[t.Name]; d != nil && d.Kind == ast.Interface {
			t.Description = cmp.Or(t.Description, d.Description)
			inheritFields(t.Fields, d.Fields)
		}
	}

	for _, t := range role.Inputs {
		if d := defs[t.Name]; d != nil && d.Kind == ast.InputObject {
			t.Description = cmp.Or(t.Description, d.Description)
			for _, f := range t.Fields {
				if field := d.Fields.ForName(f.Name); field != nil {
					f.Description = cmp.Or(f.Description, field.Description)
				}
			}
		}
	}

	inheritLeafTypes(role, defs)
}

func inheritLeafTypes(role *graph.Schema, defs map[string]*ast.Definition) {
	for _, t := range role.Scalars {
		if d := defs[t.Name]; d != nil && d.Kind == ast.Scalar {
			t.Description = cmp.Or(t.Description, d.Description)
		}
	}

	for _, t := range role.Unions {
		if d := defs[t.Name]; d != nil && d.Kind == ast.Union {
			t.Description = cmp.Or(t.Description, d.Description)
		}
	}

	for _, t := range role.Enums {
		if d := defs[t.Name]; d != nil && d.Kind == ast.Enum {
			t.Description = cmp.Or(t.Description, d.Description)
			for _, v := range t.Values {
				if value := d.EnumValues.ForName(v.Name); value != nil {
					v.Description = cmp.Or(v.Description, value.Description)
				}
			}
		}
	}
}

func inheritFields(fields []*graph.Field, upstream ast.FieldList) {
	for _, f := range fields {
		field := upstream.ForName(f.Name)
		if field == nil {
			continue
		}

		// A stale role argument can mask a hidden upstream argument in a count comparison.
		allVisible := true
		for _, arg := range field.Arguments {
			i := slices.IndexFunc(
				f.Arguments,
				func(a *graph.Argument) bool { return a.Name == arg.Name },
			)
			if i < 0 {
				allVisible = false
				continue
			}

			a := f.Arguments[i]
			a.Description = cmp.Or(a.Description, arg.Description)
		}

		if allVisible {
			f.Description = cmp.Or(f.Description, field.Description)
		}
	}
}
