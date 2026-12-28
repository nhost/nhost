package graphqlschema

import (
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

// AST converts the role's introspection result without requiring a second
// schema load. Some endpoints omit built-ins or truncate deeply wrapped types.
func (s *Schema) AST() *ast.Schema {
	schema := &ast.Schema{ //nolint:exhaustruct // SDL has no parser positions or source comments.
		Types:         make(map[string]*ast.Definition),
		PossibleTypes: make(map[string][]*ast.Definition),
	}
	for i := range s.Types {
		typ := &s.Types[i]
		if typ.Name == nil || strings.HasPrefix(*typ.Name, "__") {
			continue
		}

		def := definition(typ)
		schema.Types[def.Name] = def
	}

	for _, typ := range s.Types {
		if typ.Kind != KindInterface {
			continue
		}

		for _, impl := range typ.PossibleTypes {
			if d := schema.Types[value(impl.Name)]; d != nil {
				schema.AddPossibleType(value(typ.Name), d)
			}
		}
	}

	schema.Query = definition(&s.QueryType)

	schema.Types[schema.Query.Name] = schema.Query
	if s.MutationType != nil {
		schema.Mutation = definition(s.MutationType)
		schema.Types[schema.Mutation.Name] = schema.Mutation
	}

	return schema
}

func value(s *string) string {
	if s == nil {
		return ""
	}

	return *s
}

func typeRef(t *Type) *ast.Type {
	if t == nil {
		return ast.NamedType("Unknown", nil)
	}

	if t.Kind == KindNonNull {
		ref := typeRef(t.OfType)
		ref.NonNull = true

		return ref
	}

	if t.Kind == KindList {
		return ast.ListType(typeRef(t.OfType), nil)
	}

	if value(t.Name) == "" {
		return ast.NamedType("Unknown", nil)
	}

	return ast.NamedType(*t.Name, nil)
}

func defaultLiteral(s *string) *ast.Value {
	if s == nil {
		return nil
	}
	// Introspection supplies an SDL literal, including quotes and list delimiters.
	// As in the CLI snapshot generator, ask the formatter to emit it verbatim.
	return &ast.Value{Raw: *s, Kind: ast.EnumValue} //nolint:exhaustruct
}

func definition(t *Type) *ast.Definition {
	d := &ast.Definition{ //nolint:exhaustruct // SDL has no parser positions or source comments.
		Kind:        ast.DefinitionKind(t.Kind),
		Name:        value(t.Name),
		Description: value(t.Description),
	}
	for _, iface := range t.Interfaces {
		d.Interfaces = append(d.Interfaces, value(iface.Name))
	}

	if t.Kind == KindUnion {
		for _, member := range t.PossibleTypes {
			d.Types = append(d.Types, value(member.Name))
		}
	}

	for _, v := range t.EnumValues {
		d.EnumValues = append(
			d.EnumValues,
			&ast.EnumValueDefinition{ //nolint:exhaustruct // Introspection has no source positions.
				Name:        v.Name,
				Description: value(v.Description),
			},
		)
	}

	for _, f := range t.Fields {
		field := &ast.FieldDefinition{ //nolint:exhaustruct // SDL has no parser positions or source comments.
			Name:        f.Name,
			Type:        typeRef(&f.Type),
			Description: value(f.Description),
		}
		for _, arg := range f.Args {
			field.Arguments = append(field.Arguments, &ast.ArgumentDefinition{ //nolint:exhaustruct
				Name:         arg.Name,
				Type:         typeRef(&arg.Type),
				Description:  value(arg.Description),
				DefaultValue: defaultLiteral(arg.DefaultValue),
			})
		}

		d.Fields = append(d.Fields, field)
	}

	for _, input := range t.InputFields {
		d.Fields = append(d.Fields, &ast.FieldDefinition{ //nolint:exhaustruct
			Name:         input.Name,
			Type:         typeRef(&input.Type),
			Description:  value(input.Description),
			DefaultValue: defaultLiteral(input.DefaultValue),
		})
	}

	return d
}
