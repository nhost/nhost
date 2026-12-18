package embeddings

import (
	"strings"

	"github.com/nhost/nhost/services/ai/hasura"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

const (
	operationTokens = 4096
	maxInputs       = 64
)

// Input identifies a physical scalar selected by the worker. Alias is the key
// in the JSON sent to the embedding model, not a caller-visible field name.
type Input struct {
	Name, Alias, Scalar string
}

// Projection resolves a worker's direct inputs, excluding the primary key
// (always serialized as "id"). Unsupported jobs continue to run normally.
func Projection(source hasura.EmbeddingSource) []Input {
	switch source.Columns[source.Key] {
	case "uuid", "String", "Int", "bigint":
	default:
		return nil
	}

	root, vars := operation(source.Query, ast.Query)
	if root == nil || root.Name != source.List || len(vars) != 0 ||
		!staticArguments(root.Arguments) ||
		len(root.SelectionSet) > maxInputs ||
		!validUpdate(source) {
		return nil
	}

	return directInputs(source, root.SelectionSet)
}

func directInputs(source hasura.EmbeddingSource, selections ast.SelectionSet) []Input {
	var inputs []Input

	aliases, names := map[string]bool{}, map[string]bool{}
	for _, selection := range selections {
		field, ok := selection.(*ast.Field)
		if !ok || !direct(field) || names[field.Name] || aliases[field.Alias] ||
			(field.Alias == "id") != (field.Name == source.Key) {
			return nil
		}

		names[field.Name], aliases[field.Alias] = true, true
		if field.Name == source.Key {
			continue
		}

		scalar := source.Columns[field.Name]
		if scalar == "" || scalar == "vector" {
			return nil
		}

		// The lexer returns substrings. Don't retain a worker operation (and
		// possibly private literal filters) through its field names.
		inputs = append(inputs, Input{
			Name: strings.Clone(field.Name), Alias: strings.Clone(field.Alias), Scalar: scalar,
		})
	}

	if !aliases["id"] {
		return nil
	}

	return inputs
}

func operation(text string, kind ast.Operation) (*ast.Field, ast.VariableDefinitionList) {
	doc, err := parser.ParseQueryWithTokenLimit(
		&ast.Source{Name: "", Input: text, BuiltIn: false},
		operationTokens,
	)
	if err != nil || len(doc.Fragments) != 0 || len(doc.Operations) != 1 {
		return nil, nil
	}

	op := doc.Operations[0]
	if op.Operation != kind || len(op.Directives) != 0 || len(op.SelectionSet) != 1 {
		return nil, nil
	}

	root, ok := op.SelectionSet[0].(*ast.Field)
	if !ok || len(root.Directives) != 0 || len(root.SelectionSet) == 0 {
		return nil, nil
	}

	return root, op.VariableDefinitions
}

// The worker supplies no query variables. Only recognize ordinary list
// arguments and discard them: a job's pending-row predicate is not a grant.
func staticArguments(args ast.ArgumentList) bool {
	seen := make(map[string]bool, len(args))
	for _, arg := range args {
		switch arg.Name {
		case "where", "order_by", "distinct_on", "limit", "offset":
		default:
			return false
		}

		if seen[arg.Name] || !literal(arg.Value) {
			return false
		}

		seen[arg.Name] = true
	}

	return true
}

func literal(value *ast.Value) bool {
	for _, child := range value.Children {
		if !literal(child.Value) {
			return false
		}
	}

	return value.Kind != ast.Variable
}

func direct(field *ast.Field) bool {
	return len(field.SelectionSet) == 0 && len(field.Arguments) == 0 && len(field.Directives) == 0
}

func variable(value *ast.Value, name string) bool {
	return value != nil && value.Kind == ast.Variable && value.Raw == name
}

func onlyField(v *ast.Value, name string) *ast.Value {
	if v == nil || v.Kind != ast.ObjectValue || len(v.Children) != 1 {
		return nil
	}

	return v.Children.ForName(name)
}

// A projection only describes this vector if the worker actually writes
// $embeddings to it and targets exactly the row whose key was read as id.
func validUpdate(source hasura.EmbeddingSource) bool {
	const pair = 2

	root, vars := operation(source.Mutation, ast.Mutation)
	if root == nil || len(vars) != pair || len(root.Arguments) != pair ||
		source.Update == source.UpdateByPK {
		return false
	}

	id, vector := vars.ForName("id"), vars.ForName("embeddings")
	if id == nil || id.Type.NamedType != source.Columns[source.Key] ||
		vector == nil || vector.Type.NamedType != "vector" {
		return false
	}

	set := root.Arguments.ForName("_set")
	if set == nil || !setsVector(set.Value, source) {
		return false
	}

	return targetsKey(root, source, id.Type.NonNull)
}

func setsVector(set *ast.Value, source hasura.EmbeddingSource) bool {
	if set.Kind != ast.ObjectValue || !variable(set.Children.ForName(source.Vector), "embeddings") {
		return false
	}

	if len(set.Children) == 1 {
		return true
	}

	// Some jobs also clear the conventional stale bit explicitly.
	const withStale = 2

	flag := set.Children.ForName(source.Outdated)

	return len(set.Children) == withStale && flag != nil && flag.Kind == ast.BooleanValue &&
		flag.Raw == "false"
}

func targetsKey(root *ast.Field, source hasura.EmbeddingSource, required bool) bool {
	switch root.Name {
	case source.UpdateByPK:
		pk := root.Arguments.ForName("pk_columns")
		return pk != nil && required && variable(onlyField(pk.Value, source.Key), "id")
	case source.Update:
		where := root.Arguments.ForName("where")
		return where != nil && variable(onlyField(onlyField(where.Value, source.Key), "_eq"), "id")
	default:
		return false
	}
}
