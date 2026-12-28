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

// Propagate hidden options back to every input that can reach them. Walking
// reverse edges visits recursive inputs once, regardless of declaration order.
func restrictedTypes(role *graph.Schema, defs map[string]*ast.Definition) map[string]bool {
	pending := restrictedLeafTypes(role, defs)
	parents := make(map[string][]string)

	for _, input := range role.Inputs {
		if !completeInput(input, defs[input.Name]) {
			pending = append(pending, input.Name)
			continue
		}

		for _, f := range input.Fields {
			child := f.Type.BaseName()
			parents[child] = append(parents[child], input.Name)
		}
	}

	restricted := make(map[string]bool)
	for len(pending) > 0 {
		name := pending[0]
		pending = pending[1:]

		if restricted[name] {
			continue
		}

		restricted[name] = true
		pending = append(pending, parents[name]...)
	}

	return restricted
}

func restrictedLeafTypes(role *graph.Schema, defs map[string]*ast.Definition) []string {
	var restricted []string
	for _, t := range role.Enums {
		d := defs[t.Name]
		if d == nil || d.Kind != ast.Enum || len(t.Values) != len(d.EnumValues) ||
			slices.ContainsFunc(t.Values, func(v *graph.EnumValue) bool {
				return d.EnumValues.ForName(v.Name) == nil
			}) {
			restricted = append(restricted, t.Name)
		}
	}

	for _, t := range role.Unions {
		d := defs[t.Name]
		if d == nil || d.Kind != ast.Union || slices.ContainsFunc(d.Types, func(name string) bool {
			return !slices.Contains(t.Types, name)
		}) {
			restricted = append(restricted, t.Name)
		}
	}

	return restricted
}

func completeInput(input *graph.InputObjectType, d *ast.Definition) bool {
	if d == nil || d.Kind != ast.InputObject || len(input.Fields) != len(d.Fields) {
		return false
	}

	for _, f := range input.Fields {
		field := d.Fields.ForName(f.Name)
		if field == nil || !sameBaseType(f.Type, field.Type) {
			return false
		}
	}

	return true
}

// Introspection can truncate a deeply nested list before its named type.
func sameBaseType(role *graph.Type, upstream *ast.Type) bool {
	for upstream != nil && upstream.Elem != nil {
		upstream = upstream.Elem
	}

	return upstream != nil && upstream.NamedType != "" && role.BaseName() == upstream.NamedType
}

func inheritTypes(role, upstream *graph.Schema, defs map[string]*ast.Definition) {
	restricted := restrictedTypes(role, defs)
	for _, t := range role.Types {
		if d := defs[upstreamObjectName(t.Name, role, upstream)]; d != nil && d.Kind == ast.Object {
			t.Description = cmp.Or(t.Description, d.Description)
			inheritFields(t.Fields, d.Fields, restricted)
		}
	}

	for _, t := range role.Interfaces {
		if d := defs[t.Name]; d != nil && d.Kind == ast.Interface {
			t.Description = cmp.Or(t.Description, d.Description)
			inheritFields(t.Fields, d.Fields, restricted)
		}
	}

	for _, t := range role.Inputs {
		if d := defs[t.Name]; d != nil && d.Kind == ast.InputObject {
			inheritInput(t, d, restricted)
		}
	}

	inheritLeafTypes(role, defs, restricted)
}

func inheritInput(input *graph.InputObjectType, d *ast.Definition, restricted map[string]bool) {
	if !restricted[input.Name] {
		input.Description = cmp.Or(input.Description, d.Description)
	}

	for _, f := range input.Fields {
		field := d.Fields.ForName(f.Name)
		if field != nil && !restricted[f.Type.BaseName()] && sameBaseType(f.Type, field.Type) {
			f.Description = cmp.Or(f.Description, field.Description)
		}
	}
}

func inheritLeafTypes(
	role *graph.Schema,
	defs map[string]*ast.Definition,
	restricted map[string]bool,
) {
	for _, t := range role.Scalars {
		if d := defs[t.Name]; d != nil && d.Kind == ast.Scalar {
			t.Description = cmp.Or(t.Description, d.Description)
		}
	}

	for _, t := range role.Unions {
		if d := defs[t.Name]; d != nil && d.Kind == ast.Union && !restricted[t.Name] {
			t.Description = cmp.Or(t.Description, d.Description)
		}
	}

	for _, t := range role.Enums {
		if d := defs[t.Name]; d != nil && d.Kind == ast.Enum {
			if !restricted[t.Name] {
				t.Description = cmp.Or(t.Description, d.Description)
			}

			for _, v := range t.Values {
				if value := d.EnumValues.ForName(v.Name); value != nil {
					v.Description = cmp.Or(v.Description, value.Description)
				}
			}
		}
	}
}

func inheritFields(fields []*graph.Field, upstream ast.FieldList, restricted map[string]bool) {
	for _, f := range fields {
		field := upstream.ForName(f.Name)
		if field == nil {
			continue
		}

		// One restricted argument blocks the field text, but not its siblings' descriptions.
		allVisible := true
		for _, arg := range field.Arguments {
			i := slices.IndexFunc(f.Arguments, func(a *graph.Argument) bool {
				return a.Name == arg.Name && !restricted[a.Type.BaseName()] &&
					sameBaseType(a.Type, arg.Type)
			})
			if i < 0 {
				allVisible = false
				continue
			}

			a := f.Arguments[i]
			a.Description = cmp.Or(a.Description, arg.Description)
		}

		if allVisible && !restricted[f.Type.BaseName()] {
			f.Description = cmp.Or(f.Description, field.Description)
		}
	}
}
