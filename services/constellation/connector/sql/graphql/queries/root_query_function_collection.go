package queries

import (
	"fmt"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries/core"
)

// buildQueryFunctionCollectionSQL builds the SQL for a function select query.
func (t *table) buildQueryFunctionCollectionSQL(
	fn *function,
	field *ast.Field,
	fragments ast.FragmentDefinitionList,
	variables map[string]any,
	role string,
	sessionVariables map[string]any,
	roots map[string]core.Operation,
) (core.SQLOperation, error) {
	alias := field.Alias
	if alias == "" {
		alias = field.Name
	}

	fnArgs, err := fn.parseFunctionArguments(field.Arguments, variables)
	if err != nil {
		return core.SQLOperation{}, fmt.Errorf("failed to parse function arguments: %w", err)
	}

	fnCall, err := fn.buildFunctionFromClause(fnArgs, sessionVariables, []any{}, 1)
	if err != nil {
		return core.SQLOperation{}, fmt.Errorf("failed to build function FROM clause: %w", err)
	}

	b := getBuilder()
	defer putBuilder(b)

	params, _, err := t.writeQueryCollectionSQLFromSource(
		b,
		field,
		fragments,
		variables,
		role,
		sessionVariables,
		roots,
		fnCall.params,
		fnCall.paramIndex,
		"_root",
		alias,
		fnCall.fromClause,
		fnCall.sourceRef,
		errorFieldName(field),
		t.selectLimitModifiers(role),
	)
	if err != nil {
		return core.SQLOperation{}, fmt.Errorf("failed to build function query SQL: %w", err)
	}

	return core.SQLOperation{
		Name:          alias,
		SQL:           b.String(),
		Parameters:    params,
		StreamCursors: nil,
		Sequential:    nil,
		Insert:        nil,
	}, nil
}
