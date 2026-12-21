package remoteschema

import (
	"cmp"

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
		inheritTypes(role, defs)
	}
}

func inheritTypes(role *graph.Schema, defs map[string]*ast.Definition) {
	for _, t := range role.Types {
		if d := defs[t.Name]; d != nil && d.Kind == ast.Object {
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
		// A field with restricted arguments may describe a hidden option. In
		// that case only use explicit role-specific text on the field itself.
		if len(f.Arguments) == len(field.Arguments) {
			f.Description = cmp.Or(f.Description, field.Description)
		}

		for _, a := range f.Arguments {
			if arg := field.Arguments.ForName(a.Name); arg != nil {
				a.Description = cmp.Or(a.Description, arg.Description)
			}
		}
	}
}
