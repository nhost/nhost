package queries

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries/arguments"
	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries/core"
)

func (t *table) buildQueryAggregateSQL(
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

	b := getBuilder()

	params, _, err := t.writeQueryAggregateSQL(
		b,
		field,
		fragments,
		variables,
		role,
		sessionVariables,
		roots,
		[]any{},
		1,
		alias,
		t.tableFromClause(),
		t.tableSourceRef(),
		errorFieldName(field),
	)
	if err != nil {
		putBuilder(b)

		return core.SQLOperation{}, fmt.Errorf("failed to build query_aggregate SQL: %w", err)
	}

	sql := b.String()
	putBuilder(b)

	return core.SQLOperation{
		Name:          alias,
		SQL:           sql,
		Parameters:    params,
		StreamCursors: nil,
		Sequential:    nil,
		Insert:        nil,
	}, nil
}

// writeQueryAggregateSQL emits the SQL for aggregate queries (CTE + outer
// json_build_object) into b. fromClause specifies the FROM source (table or
// function call); sourceRef specifies how to reference columns in WHERE clauses.
func (t *table) writeQueryAggregateSQL( //nolint:cyclop,funlen
	b *strings.Builder,
	field *ast.Field,
	fragments ast.FragmentDefinitionList,
	variables map[string]any,
	role string,
	sessionVariables map[string]any,
	roots map[string]core.Operation,
	params []any,
	paramIndex int,
	outputAlias string,
	fromClause string,
	sourceRef string,
	argumentPath string,
	queryModifiers ...queryModifierFunc,
) ([]any, int, error) {
	outerTypenames, aggregateFields, nodesFields, err := t.astToAggregateSelection(
		field, fragments, variables, role, argumentPath,
	)
	if err != nil {
		return nil, 0, err
	}

	whereClause, modifiers, distinctOn, err := arguments.ParseQuery(
		t,
		field.Arguments,
		variables,
		role,
		sessionVariables,
		sourceRef,
	)
	if err != nil {
		err = annotateQueryValidationError(err, argumentPath)

		return nil, 0, fmt.Errorf(
			"parsing query arguments for %s.%s: %w", t.schemaName, t.tableName, err,
		)
	}

	// Apply query modifiers (e.g., for relationship joins)
	for _, qm := range queryModifiers {
		whereClause, modifiers = qm(whereClause, modifiers)
	}

	baseAlias := "_root.base"

	// Build CTE for base table query
	b.WriteString(`WITH "`)
	b.WriteString(baseAlias)
	b.WriteString(`" `)
	b.WriteString(t.dialect.MaterializedCTE())
	b.WriteString(" (SELECT ")

	if distinctOn != nil {
		distinctOn.WriteSQL(b)
		b.WriteString(" ")
	}

	b.WriteString("* FROM ")
	b.WriteString(fromClause)

	if len(whereClause) > 0 {
		b.WriteString(" WHERE ")

		params, paramIndex, err = whereClause.WriteCondition(b, sourceRef, params, paramIndex)
		if err != nil {
			return nil, 0, fmt.Errorf("error building where clause: %w", err)
		}
	}

	if t.hasRowLevelPermissions(role) {
		if len(whereClause) > 0 {
			b.WriteString(" AND ")
		} else {
			b.WriteString(" WHERE ")
		}

		params, paramIndex, err = t.writeRowLevelPermissions(
			b, params, paramIndex, role, sessionVariables, sourceRef,
		)
		if err != nil {
			return nil, 0, fmt.Errorf("error building row level permissions: %w", err)
		}
	}

	// Add modifiers (ORDER BY, LIMIT, OFFSET)
	for _, m := range modifiers {
		b.WriteString(" ")

		params, paramIndex, err = m.WriteSQL(b, params, paramIndex)
		if err != nil {
			return nil, 0, fmt.Errorf("error building query modifier: %w", err)
		}
	}

	b.WriteString(") ")

	operands, expanded := expandedAggregateOperands(aggregateFields, t)

	aggregateSource := baseAlias
	if len(operands) > 0 {
		aggregateSource = "_root.expanded"

		var noGroupWindow groupedLimitOffset

		params, paramIndex, err = t.writeExpandedAggregateCTE(
			b, baseAlias, aggregateSource, "", noGroupWindow, operands, expanded,
			variables, sessionVariables, params, paramIndex,
		)
		if err != nil {
			return nil, 0, err
		}
	}

	// Build the outer SELECT with json_build_object
	b.WriteString("SELECT ")
	b.WriteString(t.dialect.JSONBuildObject())
	b.WriteByte('(')

	firstOuter := true

	for i := range outerTypenames {
		if !firstOuter {
			b.WriteString(", ")
		}

		outerTypenames[i].Write(b)

		firstOuter = false
	}

	hasOuterFields := !firstOuter

	hasOuterFields, params, paramIndex, err = t.writeAggregateFieldSelections(
		b, aggregateFields, aggregateSource, hasOuterFields,
		variables, sessionVariables, params, paramIndex, expanded,
	)
	if err != nil {
		return nil, 0, err
	}

	nodesLimitSQL := t.aggregateNodesLimitSQL(role, modifiers, distinctOn, len(operands) > 0)

	for i := range nodesFields {
		params, paramIndex, err = t.writeAggregateNodes(
			b,
			fragments,
			variables,
			role,
			sessionVariables,
			roots,
			params,
			paramIndex,
			distinctOn,
			nodesFields[i].responseName,
			nodesFields[i].field,
			aggregateSource,
			argumentPath,
			hasOuterFields,
			nodesLimitSQL,
		)
		if err != nil {
			return nil, 0, err
		}

		hasOuterFields = true
	}

	b.WriteString(`) AS "`)
	b.WriteString(outputAlias)
	b.WriteByte('"')

	return params, paramIndex, nil
}

func (t *table) writeAggregateFieldSelections(
	b *strings.Builder,
	aggregateFields []aggregateFieldSelection,
	baseAlias string,
	hasPrecedingFields bool,
	variables, sessionVariables map[string]any,
	params []any, paramIndex int,
	expanded map[*ast.Field]string,
) (bool, []any, int, error) {
	hasOuterFields := hasPrecedingFields

	for i := range aggregateFields {
		if len(aggregateFields[i].selections) == 0 {
			continue
		}

		if hasOuterFields {
			b.WriteString(", ")
		}

		hasOuterFields = true

		b.WriteByte('\'')
		b.WriteString(aggregateFields[i].responseName)
		b.WriteString("', (SELECT ")
		b.WriteString(t.dialect.JSONBuildObject())
		b.WriteByte('(')

		for j, agg := range aggregateFields[i].selections {
			if j > 0 {
				b.WriteString(", ")
			}

			if fn, ok := agg.(*aggregateFunctionSelection); ok {
				var err error

				params, paramIndex, err = fn.writeBound(
					b,
					`"`+baseAlias+`"`,
					t,
					variables,
					sessionVariables,
					false,
					"",
					params,
					paramIndex,
					expanded,
				)
				if err != nil {
					return false, nil, 0, err
				}
			} else {
				agg.Write(b)
			}
		}

		b.WriteString(`) FROM "`)
		b.WriteString(baseAlias)
		b.WriteString(`")`)
	}

	return hasOuterFields, params, paramIndex, nil
}

// aggregateNodesLimitSQL skips a redundant limit. When SETOF operands expand
// the base rows, a nonzero user limit only bounds the input to that expansion.
func (t *table) aggregateNodesLimitSQL(
	role string,
	modifiers []arguments.QueryModifier,
	distinctOn *arguments.DistinctOn,
	expanded bool,
) string {
	maxRows, ok := t.permissions.SelectLimit(role)
	if !ok {
		return ""
	}

	var orderBy *arguments.OrderBy
	for _, modifier := range modifiers {
		switch m := modifier.(type) {
		case *arguments.OrderBy:
			orderBy = m
		case *arguments.Limit:
			if m.Value == 0 || (!expanded && m.Value <= maxRows) {
				return ""
			}
		}
	}

	return distinctNodesOrderBy(distinctOn, orderBy) + " LIMIT " + strconv.Itoa(maxRows)
}

func (t *table) writeAggregateNodes(
	b *strings.Builder,
	fragments ast.FragmentDefinitionList,
	variables map[string]any,
	role string,
	sessionVariables map[string]any,
	roots map[string]core.Operation,
	params []any,
	paramIndex int,
	distinctOn *arguments.DistinctOn,
	responseName string,
	nodesField *ast.Field,
	baseAlias string,
	argumentPath string,
	hasPrecedingFields bool,
	nodesLimitSQL string,
) ([]any, int, error) {
	if hasPrecedingFields {
		b.WriteString(", ")
	}

	nodesOrder := distinctNodesOrderBy(distinctOn, nil)

	jsonAggExpr := t.dialect.JSONAggQuotedAlias("_root")
	if nodesOrder != "" {
		jsonAggExpr = t.dialect.JSONAggRawExpr(`"_root"` + nodesOrder)
	}

	b.WriteByte('\'')
	b.WriteString(responseName)
	b.WriteString("', (SELECT coalesce(")
	b.WriteString(jsonAggExpr)
	b.WriteString(", '[]') FROM (")

	var err error

	nodesArgumentPath := childArgumentPath(argumentPath, nodesField)

	// Build nodes selection using buildQuerySQL but referencing the CTE
	if distinctOn != nil && len(distinctOn.Columns) > 0 {
		// With distinct_on, we need to expose the distinct columns for ordering
		params, paramIndex, err = t.buildNodesWithDistinctOn(
			b, nodesField, fragments, variables, role, sessionVariables,
			roots, params, paramIndex, baseAlias, nodesArgumentPath, distinctOn,
		)
	} else {
		// Without distinct_on, just build normal nodes
		params, paramIndex, err = t.buildNodesFromCTE(
			b, nodesField, fragments, variables, role, sessionVariables,
			roots, params, paramIndex, baseAlias, nodesArgumentPath,
		)
	}

	if err != nil {
		return nil, 0, err
	}

	b.WriteString(nodesLimitSQL)
	b.WriteString(") AS \"_root\")")

	return params, paramIndex, nil
}

// For the cap, ParseQuery guarantees that the leading order_by terms cover
// the distinct columns, possibly in a different order. Later terms already
// broke ties in the base CTE. For JSON output, nil preserves the existing
// ascending order of the distinct columns.
func distinctNodesOrderBy(distinctOn *arguments.DistinctOn, orderBy *arguments.OrderBy) string {
	if distinctOn == nil || len(distinctOn.Columns) == 0 {
		return ""
	}

	var b strings.Builder

	b.WriteString(" ORDER BY ")

	for i, col := range distinctOn.Columns {
		if i > 0 {
			b.WriteString(", ")
		}

		direction := core.OrderAscNullsLast
		if orderBy != nil {
			col = orderBy.Items[i].Column
			direction = orderBy.Items[i].Direction
		}

		core.WriteQuotedIdentifier(&b, "_root.pg."+col)
		b.WriteByte(' ')
		b.WriteString(direction.SQL())
	}

	return b.String()
}

// buildNodesFromCTE builds the nodes selection by querying from an existing CTE.
func (t *table) buildNodesFromCTE(
	b *strings.Builder,
	nodesField *ast.Field,
	fragments ast.FragmentDefinitionList,
	variables map[string]any,
	role string,
	sessionVariables map[string]any,
	roots map[string]core.Operation,
	params []any,
	paramIndex int,
	cteAlias string,
	argumentPath string,
) ([]any, int, error) {
	// Note: Remote relationships in aggregate nodes are not supported and are ignored
	columns, relationships, err := t.astToQuerySelection(nodesField, fragments, role)
	if err != nil {
		return nil, 0, err
	}

	// Build JSON row: SELECT row_to_json/json_object(...) AS "_root"
	b.WriteString("SELECT ")
	t.dialect.WriteJSONRowPrefix(b)

	first, params, paramIndex, err := t.writeQueryNodeColumns(
		b, columns, cteAlias, variables, sessionVariables, params, paramIndex,
		argumentPath,
	)
	if err != nil {
		return nil, 0, fmt.Errorf("building computed aggregate nodes: %w", err)
	}

	if t.dialect.SupportsLateral() {
		return t.buildNodesRelationshipsLateral(
			b, relationships, fragments, variables, role, sessionVariables,
			roots, params, paramIndex, cteAlias, argumentPath, first,
		)
	}

	return t.buildNodesRelationshipsSubquery(
		b, relationships, fragments, variables, role, sessionVariables,
		roots, params, paramIndex, cteAlias, argumentPath, first,
	)
}

// writeNodeColumnSelections writes column selections for node queries and returns
// whether the first column has been written (false means no columns were written).
func (t *table) writeNodeColumnSelections(
	b *strings.Builder,
	columns []columnSelection,
	cteAlias string,
) bool {
	first := true

	for _, colSel := range columns {
		if !first {
			b.WriteString(", ")
		}

		if colSel.literal != "" {
			t.dialect.WriteJSONRowColumn(b, colSel.alias, "'"+colSel.literal+"'")
		} else {
			expr := core.QuoteIdentifier(
				cteAlias,
			) + "." + core.QuoteIdentifier(
				colSel.column.SQLName,
			)
			t.dialect.WriteJSONRowColumn(
				b, colSel.alias, t.outputColumnExpression(expr, colSel.column),
			)
		}

		first = false
	}

	return !first
}

// buildNodesRelationshipsLateral builds relationships using PostgreSQL LATERAL joins.
func (t *table) buildNodesRelationshipsLateral(
	b *strings.Builder,
	relationships []relationshipSelection,
	fragments ast.FragmentDefinitionList,
	variables map[string]any,
	role string,
	sessionVariables map[string]any,
	roots map[string]core.Operation,
	params []any,
	paramIndex int,
	cteAlias string,
	argumentPath string,
	hasColumns bool,
) ([]any, int, error) {
	for _, relSel := range relationships {
		if hasColumns {
			b.WriteString(", ")
		}

		relAlias := sqlAlias("_root.r.", relSel.alias)
		t.dialect.WriteJSONRowColumn(b, relSel.alias,
			`"`+relAlias+`"."`+relSel.alias+`"`)

		hasColumns = true
	}

	t.dialect.WriteJSONRowSuffix(b, "_root")

	b.WriteString(` FROM "`)
	b.WriteString(cteAlias)
	b.WriteByte('"')

	var err error

	for _, relSel := range relationships {
		relAlias := sqlAlias("_root.r.", relSel.alias)

		b.WriteString(" LEFT OUTER JOIN LATERAL (")

		params, paramIndex, err = relSel.buildSelectionSQL(
			b, relSel.field, fragments, variables, role, sessionVariables,
			roots, params, paramIndex, cteAlias, relAlias, argumentPath,
		)
		if err != nil {
			return nil, 0, fmt.Errorf("error building relationship %s: %w", relSel.alias, err)
		}

		b.WriteString(`) AS "`)
		b.WriteString(relAlias)
		b.WriteString(`" ON ('true')`)
	}

	return params, paramIndex, nil
}

// buildNodesRelationshipsSubquery builds relationships using SQLite correlated subqueries.
func (t *table) buildNodesRelationshipsSubquery(
	b *strings.Builder,
	relationships []relationshipSelection,
	fragments ast.FragmentDefinitionList,
	variables map[string]any,
	role string,
	sessionVariables map[string]any,
	roots map[string]core.Operation,
	params []any,
	paramIndex int,
	cteAlias string,
	argumentPath string,
	hasColumns bool,
) ([]any, int, error) {
	var err error

	for _, relSel := range relationships {
		if hasColumns {
			b.WriteString(", ")
		}

		relAlias := sqlAlias("_root.r.", relSel.alias)

		b.WriteByte('\'')
		b.WriteString(relSel.alias)
		b.WriteString("', (")

		params, paramIndex, err = relSel.buildSelectionSQL(
			b, relSel.field, fragments, variables, role, sessionVariables,
			roots, params, paramIndex, cteAlias, relAlias, argumentPath,
		)
		if err != nil {
			return nil, 0, fmt.Errorf("error building relationship %s: %w", relSel.alias, err)
		}

		b.WriteString(")")

		hasColumns = true
	}

	t.dialect.WriteJSONRowSuffix(b, "_root")

	b.WriteString(` FROM "`)
	b.WriteString(cteAlias)
	b.WriteByte('"')

	return params, paramIndex, nil
}

// buildNodesWithDistinctOn builds the nodes selection with distinct_on columns exposed.
func (t *table) buildNodesWithDistinctOn( //nolint:funlen
	b *strings.Builder,
	nodesField *ast.Field,
	fragments ast.FragmentDefinitionList,
	variables map[string]any,
	role string,
	sessionVariables map[string]any,
	roots map[string]core.Operation,
	params []any,
	paramIndex int,
	cteAlias string,
	argumentPath string,
	distinctOn *arguments.DistinctOn,
) ([]any, int, error) {
	columns, relationships, err := t.astToQuerySelection(nodesField, fragments, role)
	if err != nil {
		return nil, 0, err
	}

	// Build JSON row: SELECT row_to_json/json_object(...) AS "_root", distinct columns
	b.WriteString("SELECT ")
	t.dialect.WriteJSONRowPrefix(b)

	hasColumns, params, paramIndex, err := t.writeQueryNodeColumns(
		b, columns, cteAlias, variables, sessionVariables, params, paramIndex,
		argumentPath,
	)
	if err != nil {
		return nil, 0, fmt.Errorf("building computed aggregate nodes: %w", err)
	}

	// Relationships (DISTINCT ON is PostgreSQL-only, so always use LATERAL here)
	for _, relSel := range relationships {
		if hasColumns {
			b.WriteString(", ")
		}

		relAlias := sqlAlias("_root.r.", relSel.alias)
		t.dialect.WriteJSONRowColumn(b, relSel.alias,
			`"`+relAlias+`"."`+relSel.alias+`"`)

		hasColumns = true
	}

	t.dialect.WriteJSONRowSuffix(b, "_root")

	// Expose distinct_on columns for ordering in json_agg
	for _, col := range distinctOn.Columns {
		b.WriteString(", ")
		core.WriteQualifiedColumn(b, core.QuoteIdentifier(cteAlias), col)
		b.WriteString(" AS ")
		core.WriteQuotedIdentifier(b, "_root.pg."+col)
	}

	// FROM clause - reference the CTE
	b.WriteString(` FROM "`)
	b.WriteString(cteAlias)
	b.WriteByte('"')

	// LEFT OUTER JOIN LATERAL for each nested relationship
	for _, relSel := range relationships {
		relAlias := sqlAlias("_root.r.", relSel.alias)

		b.WriteString(" LEFT OUTER JOIN LATERAL (")

		params, paramIndex, err = relSel.buildSelectionSQL(
			b, relSel.field, fragments, variables, role, sessionVariables,
			roots, params, paramIndex, cteAlias, relAlias, argumentPath,
		)
		if err != nil {
			return nil, 0, fmt.Errorf("error building relationship %s: %w", relSel.alias, err)
		}

		b.WriteString(`) AS "`)
		b.WriteString(relAlias)
		b.WriteString(`" ON ('true')`)
	}

	return params, paramIndex, nil
}
