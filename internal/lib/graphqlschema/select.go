// Package graphqlschema renders and searches role-specific GraphQL schemas for the CLI and agent tools.
package graphqlschema

import (
	"bytes"
	"maps"
	"regexp"
	"slices"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/formatter"
)

// Select returns the named operations and types within depth references of them.
// Leaf types are always included. Definitions beyond the boundary remain referenced.
func Select(schema *ast.Schema, queries, mutations []string, depth uint) *ast.SchemaDocument {
	doc := &ast.SchemaDocument{}     //nolint:exhaustruct
	roots := &ast.SchemaDefinition{} //nolint:exhaustruct
	addSelectedRoot(doc, roots, schema.Query, queries, ast.Query)
	addSelectedRoot(doc, roots, schema.Mutation, mutations, ast.Mutation)
	doc.Schema = ast.SchemaDefinitionList{roots}
	doc.Definitions = append(
		doc.Definitions,
		reachableDefinitions(schema, doc.Definitions, depth)...)

	return doc
}

func addSelectedRoot(
	doc *ast.SchemaDocument, roots *ast.SchemaDefinition,
	root *ast.Definition, names []string, operation ast.Operation,
) {
	if root == nil || len(names) == 0 {
		return
	}

	roots.OperationTypes = append(
		roots.OperationTypes,
		&ast.OperationTypeDefinition{ //nolint:exhaustruct
			Operation: operation, Type: root.Name,
		},
	)

	selected := *root
	selected.Fields = ast.FieldList{}

	for _, field := range root.Fields {
		if slices.Contains(names, field.Name) {
			selected.Fields = append(selected.Fields, field)
		}
	}

	doc.Definitions = append(doc.Definitions, &selected)
}

type typeVisit struct {
	definition *ast.Definition
	level      uint
}

func reachableDefinitions(
	schema *ast.Schema,
	roots ast.DefinitionList,
	depth uint,
) ast.DefinitionList {
	queue := make([]typeVisit, 0, len(roots))
	seen := make(map[string]bool)
	definitions := make(map[string]*ast.Definition)

	for _, root := range roots {
		queue = append(queue, typeVisit{definition: root, level: 0})
		seen[root.Name] = true
	}

	// FIFO traversal visits each type at its lowest level, including through cycles.
	for i := 0; i < len(queue); i++ {
		visit := queue[i]
		for _, name := range referencedTypes(schema, visit.definition) {
			def := schema.Types[name]
			if def == nil || def.BuiltIn || seen[name] || def == schema.Query ||
				def == schema.Mutation ||
				def == schema.Subscription {
				continue
			}

			if def.IsLeafType() {
				definitions[name] = def
				seen[name] = true
			} else if visit.level < depth {
				definitions[name] = def
				seen[name] = true

				queue = append(queue, typeVisit{definition: def, level: visit.level + 1})
			}
		}
	}

	result := make(ast.DefinitionList, 0, len(definitions))
	for _, name := range slices.Sorted(maps.Keys(definitions)) {
		result = append(result, definitions[name])
	}

	return result
}

func referencedTypes(schema *ast.Schema, def *ast.Definition) []string {
	names := slices.Concat(def.Interfaces, def.Types)
	for _, field := range def.Fields {
		names = append(names, field.Type.Name())
		for _, arg := range field.Arguments {
			names = append(names, arg.Type.Name())
		}
	}

	if def.Kind == ast.Interface {
		for _, implementation := range schema.GetPossibleTypes(def) {
			names = append(names, implementation.Name)
		}
	}

	return names
}

// Format writes a selection as SDL, escaping descriptions as block strings.
func Format(doc *ast.SchemaDocument) []byte {
	var buf bytes.Buffer
	formatter.NewFormatter(&buf, formatter.WithIndent("  ")).FormatSchemaDocument(doc)

	return CleanSDL(buf.Bytes())
}

var blankIndent = regexp.MustCompile(`(?m)^[\t ]+$`)

// CleanSDL removes indentation left on blank lines in block descriptions by gqlparser.
func CleanSDL(sdl []byte) []byte { return blankIndent.ReplaceAll(sdl, nil) }
