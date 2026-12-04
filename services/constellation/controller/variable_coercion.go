package controller

import (
	"fmt"
	"reflect"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/validator"
)

func coerceVariables(
	schema *ast.Schema,
	operation *ast.OperationDefinition,
	variables map[string]any,
) (map[string]any, error) {
	if operation == nil || (len(variables) == 0 && len(operation.VariableDefinitions) == 0) {
		return variables, nil
	}

	local := make(map[string]any, len(variables))
	for _, definition := range operation.VariableDefinitions {
		if value, present := variables[definition.Variable]; present {
			local[definition.Variable] = normalizeVariableInput(
				schema, definition.Type, reflect.ValueOf(value),
			)
		}
	}

	validated, err := validator.VariableValues(schema, operation, local)
	if err != nil {
		return nil, fmt.Errorf("coercing variables: %w", err)
	}

	return validated, nil
}

// normalizeVariableInput preserves typed nil containers as GraphQL null before
// gqlparser can turn them into empty lists or objects. It leaves opaque scalar
// payloads untouched and delegates coercion and validation to gqlparser.
//

func normalizeVariableInput(schema *ast.Schema, typ *ast.Type, value reflect.Value) any {
	if !value.IsValid() {
		return nil
	}

	definition := schema.Types[typ.NamedType]
	if typ.Elem == nil && (definition == nil || definition.Kind != ast.InputObject) {
		return value.Interface()
	}

	kind := value.Kind()
	switch {
	case kind == reflect.Interface || kind == reflect.Pointer:
		return normalizeVariableInput(schema, typ, value.Elem())
	case kind == reflect.Slice && typ.Elem != nil:
		if value.IsNil() {
			return nil
		}

		return normalizeVariableList(schema, typ.Elem, value)
	case typ.Elem != nil:
		// Follow singleton list types to find any nested input object.
		return normalizeVariableInput(schema, typ.Elem, value)
	case kind == reflect.Map && value.Type().Key().Kind() == reflect.String:
		if value.IsNil() {
			return nil
		}

		return normalizeVariableObject(schema, definition, value)
	default:
		return value.Interface()
	}
}

func normalizeVariableList(schema *ast.Schema, elem *ast.Type, value reflect.Value) []any {
	local := make([]any, value.Len())
	for i := range local {
		local[i] = normalizeVariableInput(schema, elem, value.Index(i))
	}

	return local
}

func normalizeVariableObject(
	schema *ast.Schema, definition *ast.Definition, value reflect.Value,
) map[string]any {
	local := make(map[string]any, value.Len())
	fields := value.MapRange()

	for fields.Next() {
		name := fields.Key().String()
		field := fields.Value()

		if fieldDefinition := definition.Fields.ForName(name); fieldDefinition != nil {
			local[name] = normalizeVariableInput(schema, fieldDefinition.Type, field)
		} else {
			local[name] = field.Interface()
		}
	}

	return local
}
