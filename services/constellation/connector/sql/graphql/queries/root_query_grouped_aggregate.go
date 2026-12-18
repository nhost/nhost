package queries

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries/arguments"
	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries/core"
	groupedaggdispatch "github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries/groupedaggregate"
	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries/where"
)

// Compile-time assertion that *table satisfies the Builder interface
// dispatched from the side-channel grouped-aggregate package.
var _ groupedaggdispatch.Builder = (*table)(nil)

const (
	groupedAggregateKeysAlias       = "__cs_grp_keys"
	groupedAggregateKeyCol          = groupedaggdispatch.ResultJoinKeyField
	groupedAggregateBaseAlias       = "_root.base"
	groupedAggregateWindowedAlias   = "_root.windowed"
	groupedAggregateWindowKeysAlias = "_root.keys"
	groupedAggregateJoinKeyAlias    = "__cs_join_key"
	groupedAggregateRowNumberCol    = "__cs_rn"
	groupedAggregateNodeNumberCol   = "__cs_node_rn"
	groupedAggregateExpandedAlias   = "_root.expanded"
	groupedAggregateOrderAlias      = "_root.order"
	groupedAggregateOrderPresent    = "__cs_present"
)

// ErrGroupedAggregateDistinctOnUnsupported is returned when a cross-database
// aggregate relationship is queried with distinct_on against a dialect that
// does not support DISTINCT ON (SQLite). The schema only advertises distinct_on
// on aggregate fields when the source supports it, so this is a defensive guard
// rather than a reachable path under normal schema generation.
var ErrGroupedAggregateDistinctOnUnsupported = errors.New(
	"distinct_on is not supported on cross-database aggregate relationships for this database",
)

// ErrGroupedAggregateRelationshipOrderBy is returned when an order_by on a
// cross-database aggregate relationship references a nested relationship (e.g.
// `order_by: { department: { name: asc } }`). Such terms render correlated
// subqueries against the target table ref, which cannot be threaded into both
// the grouped DISTINCT ON tiebreak and the per-group json_agg ordering used
// here. Scalar-column ordering (the common case) is fully supported.
var ErrGroupedAggregateRelationshipOrderBy = errors.New(
	"order_by on nested relationships is not supported on cross-database aggregate relationships",
)

// errGroupedAggregateNestedRelationships is returned when an aggregate's
// nodes selection includes a relationship field, which is not yet supported
// for cross-database aggregates.
var errGroupedAggregateNestedRelationships = errors.New(
	"nested relationships inside cross-database aggregate nodes are not supported",
)

// errGroupedAggregateReservedResponseName is returned when a grouped aggregate
// selection uses the internal join-key transport field as a GraphQL response
// name. The parser drops that field after keying the grouped result map, so the
// builder must reserve it to avoid silently discarding user-selected data.
var errGroupedAggregateReservedResponseName = errors.New(
	"grouped aggregate response name is reserved",
)

// ErrAmbiguousGroupedAggregateJoinColumn rejects a mapping that names different
// physical columns in GraphQL and SQL. The grouped aggregate retains SQL-name
// semantics, but cannot safely use a different column from the one authorized
// by the computed-key target GraphQL-field select gate.
var ErrAmbiguousGroupedAggregateJoinColumn = errors.New("ambiguous grouped aggregate join column")

// groupedLimitOffset carries the user's per-group window and any additional
// permission bound on nodes. The presence flags distinguish zero from omission.
// nodeNumberColumn numbers the rows that SETOF operands emit, because copies
// of one base row share its rowNumberColumn value.
type groupedLimitOffset struct {
	limit            int
	offset           int
	nodesCap         int
	rowNumberColumn  string
	nodeNumberColumn string
	hasLimit         bool
	hasOffset        bool
	hasNodesCap      bool
}

// active reports whether the user supplied a limit or offset.
func (lo groupedLimitOffset) active() bool {
	return lo.hasLimit || lo.hasOffset
}

// effectiveOffset returns the offset to skip per group (0 when none was given).
func (lo groupedLimitOffset) effectiveOffset() int {
	if lo.hasOffset {
		return lo.offset
	}

	return 0
}

// end bounds one-based row numbers after the offset without wrapping around
// when a metadata cap is close to the maximum supported integer.
func (lo groupedLimitOffset) end(limit int) int {
	offset := lo.effectiveOffset()

	return offset + min(limit, math.MaxInt-offset)
}

// BuildGroupedAggregateSQL builds a grouped aggregate SQL statement that
// returns one aggregate row per parent join key. Used by cross-database
// array-aggregate relationship resolution to batch-fetch aggregates across
// many parent rows in a single round-trip.
//
// The returned SQL emits one JSON object per join key. Each object contains
// the reserved internal join key plus the requested aggregate/nodes response
// names (aliases when present, otherwise "aggregate" / "nodes"). One row is
// emitted for every value in in.JoinValues, including those with no matching
// target rows (count is 0, and nodes selections are []).
func (t *table) BuildGroupedAggregateSQL(
	in groupedaggdispatch.BuildInput,
) (core.SQLOperation, error) {
	joinCol, err := t.groupedAggregateJoinColumn(in.JoinColumnSQLName)
	if err != nil {
		return core.SQLOperation{}, err
	}

	alias := in.Field.Alias
	if alias == "" {
		alias = in.Field.Name
	}

	outerTypenames, aggregateFields, nodesFields, err := t.astToAggregateSelection(
		in.Field,
		in.Fragments,
		in.Variables,
		in.Role,
		groupedAggregateArgumentPath(in),
	)
	if err != nil {
		return core.SQLOperation{}, err
	}

	if err := validateGroupedAggregateResponseNames(
		outerTypenames, aggregateFields, nodesFields,
	); err != nil {
		return core.SQLOperation{}, err
	}

	whereClause, distinctOn, orderBy, limitOffset, err := t.parseGroupedAggregateArguments(in)
	if err != nil {
		return core.SQLOperation{}, err
	}

	operands, expanded := expandedAggregateOperands(aggregateFields, t)

	sel := groupedAggregateSelection{
		outerTypenames:  outerTypenames,
		aggregateFields: aggregateFields,
		nodesFields:     nodesFields,
		whereClause:     whereClause,
		distinctOn:      distinctOn,
		orderBy:         orderBy,
		limitOffset: t.groupedAggregateWindow(
			limitOffset, in.Role, len(nodesFields) > 0, len(operands) > 0,
		),
		operands: operands,
		expanded: expanded,
	}

	sql, params, err := t.writeGroupedAggregateStatement(in, joinCol, alias, sel)
	if err != nil {
		return core.SQLOperation{}, err
	}

	return core.SQLOperation{
		Name:          alias,
		SQL:           sql,
		Parameters:    params,
		StreamCursors: nil,
		Sequential:    nil,
		Insert:        nil,
	}, nil
}

// groupedAggregateWindow adds the role's nodes cap to the client's window. Like
// the local path, the cap counts emitted nodes: with SETOF operands, a client
// limit at or below the cap still lets each base row emit several nodes.
func (t *table) groupedAggregateWindow(
	window groupedLimitOffset, role string, hasNodes, expanded bool,
) groupedLimitOffset {
	if hasNodes {
		maxRows, ok := t.permissions.SelectLimit(role)
		if ok && (!window.hasLimit || maxRows < window.limit || (expanded && window.limit > 0)) {
			window.nodesCap = maxRows
			window.hasNodesCap = true
		}
	}

	if window.active() || window.hasNodesCap {
		// The window reprojects every physical column. Choose a fresh name
		// so its consumers always see row_number(), not a physical column.
		window.rowNumberColumn = t.freshGroupedColumnName(groupedAggregateRowNumberCol)
	}

	if window.hasNodesCap && expanded {
		window.nodeNumberColumn = t.freshGroupedColumnName(groupedAggregateNodeNumberCol)
	}

	return window
}

// freshGroupedColumnName extends name until no physical column uses it.
func (t *table) freshGroupedColumnName(name string) string {
	for t.columnFromSQLName(name) != nil {
		name += "_"
	}

	return name
}

// groupedAggregateJoinColumn preserves unambiguous SQL-name mappings. The
// computed-key gate authorizes a GraphQL field of the target role, so a name
// resolving to a different SQL column must never reach the aggregate writer.
func (t *table) groupedAggregateJoinColumn(name string) (*core.Column, error) {
	joinCol := t.columnFromSQLName(name)

	graphqlCol := t.columnFromGraphqlName(name)
	if joinCol != nil && graphqlCol != nil && joinCol.SQLName != graphqlCol.SQLName {
		return nil, fmt.Errorf(
			"%w: %q on table %s.%s",
			ErrAmbiguousGroupedAggregateJoinColumn, name, t.schemaName, t.tableName,
		)
	}

	if joinCol == nil {
		return nil, fmt.Errorf(
			"%w: %q on table %s.%s",
			errUnknownJoinColumn, name, t.schemaName, t.tableName,
		)
	}

	return joinCol, nil
}

// groupedAggregateSelection bundles the parsed selection and arguments of a
// grouped-aggregate query so they can be threaded through the SQL-assembly
// helper without an unwieldy parameter list.
type groupedAggregateSelection struct {
	outerTypenames  []typenameSelection
	aggregateFields []aggregateFieldSelection
	nodesFields     []aggregateNodesSelection
	whereClause     where.Clause
	distinctOn      *arguments.DistinctOn
	orderBy         *arguments.OrderBy
	limitOffset     groupedLimitOffset
	operands        []aggregateColumnSelection
	expanded        map[*ast.Field]string
}

func validateGroupedAggregateResponseNames(
	outerTypenames []typenameSelection,
	aggregateFields []aggregateFieldSelection,
	nodesFields []aggregateNodesSelection,
) error {
	for i := range outerTypenames {
		if err := validateGroupedAggregateResponseName(
			"__typename", outerTypenames[i].alias,
		); err != nil {
			return err
		}
	}

	for i := range aggregateFields {
		if err := validateGroupedAggregateResponseName(
			"aggregate", aggregateFields[i].responseName,
		); err != nil {
			return err
		}
	}

	for i := range nodesFields {
		if err := validateGroupedAggregateResponseName(
			"nodes", nodesFields[i].responseName,
		); err != nil {
			return err
		}
	}

	return nil
}

func validateGroupedAggregateResponseName(fieldName string, responseName string) error {
	if responseName != groupedaggdispatch.ResultJoinKeyField {
		return nil
	}

	return fmt.Errorf(
		"%w: %q is reserved for grouped aggregate join keys; alias %s differently",
		errGroupedAggregateReservedResponseName,
		responseName,
		fieldName,
	)
}

// writeGroupedAggregateStatement assembles the full grouped-aggregate SQL: the
// base CTE, an optional per-group window CTE (for pagination or a nodes cap),
// and the outer aggregate/nodes SELECT. It returns the rendered SQL and its
// bound parameters.
func (t *table) writeGroupedAggregateStatement(
	in groupedaggdispatch.BuildInput,
	joinCol *core.Column,
	alias string,
	sel groupedAggregateSelection,
) (string, []any, error) {
	b := getBuilder()
	defer putBuilder(b)

	params := []any{}
	paramIndex := 1

	params, paramIndex, err := t.writeGroupedAggregateCTE(
		b, params, paramIndex,
		in.Role, in.SessionVariables, joinCol, in.JoinValues,
		sel.whereClause, sel.distinctOn, sel.orderBy,
	)
	if err != nil {
		return "", nil, err
	}

	// Number rows for either bound, but only the user's window filters the
	// shared source. A permission cap filters nodes in the outer SELECT.
	sourceAlias := groupedAggregateBaseAlias
	if sel.limitOffset.rowNumberColumn != "" {
		t.writeGroupedAggregateWindowCTE(b, sel.orderBy, sel.limitOffset.rowNumberColumn)

		sourceAlias = groupedAggregateWindowedAlias
	}

	if len(sel.operands) > 0 {
		params, paramIndex, err = t.writeExpandedAggregateCTE(
			b, sourceAlias, groupedAggregateExpandedAlias, joinCol.SQLName, sel.limitOffset,
			sel.operands, sel.expanded, in.Variables, in.SessionVariables, params, paramIndex,
		)
		if err != nil {
			return "", nil, err
		}

		sourceAlias = groupedAggregateExpandedAlias
	}

	params, err = t.writeGroupedAggregateOuter(
		b, params, paramIndex,
		in, sel.outerTypenames, sel.aggregateFields, sel.nodesFields, joinCol, alias,
		sel.distinctOn, sel.orderBy, sourceAlias, sel.limitOffset, sel.expanded,
	)
	if err != nil {
		return "", nil, err
	}

	return b.String(), params, nil
}

// parseGroupedAggregateArguments parses the GraphQL query arguments for a
// grouped-aggregate selection. where, distinct_on, scalar-column order_by, and
// limit/offset are all applied per group (partitioned by the parent join key)
// so the result matches the root aggregate path for the same arguments.
// limit/offset are returned as a groupedLimitOffset and rendered as a per-group
// window by writeGroupedAggregateWindowCTE. Relationship-term order_by and
// distinct_on on a non-DISTINCT-ON dialect are rejected (see the sentinels
// above).
func (t *table) parseGroupedAggregateArguments(
	in groupedaggdispatch.BuildInput,
) (where.Clause, *arguments.DistinctOn, *arguments.OrderBy, groupedLimitOffset, error) {
	var limitOffset groupedLimitOffset

	whereClause, modifiers, distinctOn, err := arguments.ParseQuery(
		t, in.Field.Arguments, in.Variables, in.Role, in.SessionVariables, t.tableSourceRef(),
	)
	if err != nil {
		err = annotateQueryValidationError(err, groupedAggregateArgumentPath(in))

		return nil, nil, nil, limitOffset, fmt.Errorf(
			"parsing query arguments for %s.%s: %w", t.schemaName, t.tableName, err,
		)
	}

	if distinctOn != nil && !t.dialect.SupportsDistinctOn() {
		return nil, nil, nil, limitOffset, ErrGroupedAggregateDistinctOnUnsupported
	}

	var orderBy *arguments.OrderBy

	for _, m := range modifiers {
		switch mod := m.(type) {
		case *arguments.Limit:
			limitOffset.limit = mod.Value
			limitOffset.hasLimit = true
		case *arguments.Offset:
			limitOffset.offset = mod.Value
			limitOffset.hasOffset = true
		case *arguments.OrderBy:
			// Materialize computed scalar and table aggregate order terms in
			// the base CTE so windowing and nodes use the same expression.
			// Ordinary relationship terms cannot be materialized here.
			for i := range mod.Items {
				if mod.Items[i].ComputedExpression() != nil {
					alias := "__cs_computed_order_" + strconv.Itoa(i)
					for t.columnFromSQLName(alias) != nil {
						alias += "_"
					}

					mod.Items[i].Column = alias
				} else if mod.Items[i].Column == "" {
					return nil, nil, nil, limitOffset, ErrGroupedAggregateRelationshipOrderBy
				}
			}

			if len(mod.Items) > 0 {
				orderBy = mod
			}
		}
	}

	return whereClause, distinctOn, orderBy, limitOffset, nil
}

func groupedAggregateArgumentPath(in groupedaggdispatch.BuildInput) string {
	if in.ArgumentPath != "" {
		return in.ArgumentPath
	}

	return errorFieldName(in.Field)
}

// writeGroupedAggregateCTE writes the base CTE that LEFT JOINs the target
// table against an unnest of the parent join keys. User WHERE clause and
// row-level permissions are placed in the ON clause so that empty groups
// (parent keys with no matching target rows) are preserved.
func (t *table) writeGroupedAggregateCTE( //nolint:funlen
	b *strings.Builder,
	params []any, paramIndex int,
	role string, sessionVariables map[string]any,
	joinCol *core.Column, joinValues []any,
	whereClause where.Clause,
	distinctOn *arguments.DistinctOn,
	orderBy *arguments.OrderBy,
) ([]any, int, error) {
	tableRef := t.tableSourceRef()

	b.WriteString(`WITH "`)
	b.WriteString(groupedAggregateBaseAlias)
	b.WriteString(`" `)
	b.WriteString(t.dialect.MaterializedCTE())
	b.WriteString(` (SELECT `)

	if distinctOn != nil {
		t.writeGroupedDistinctOn(b, distinctOn)
		b.WriteByte(' ')
	}

	b.WriteString(tableRef)
	b.WriteString(`.*, "`)
	b.WriteString(groupedAggregateKeysAlias)
	b.WriteString(`"."`)
	b.WriteString(groupedAggregateKeyCol)
	b.WriteString(`" AS "`)
	b.WriteString(groupedAggregateJoinKeyAlias)
	b.WriteByte('"')

	params, paramIndex, setofOrder, err := writeGroupedComputedOrderColumns(
		b, tableRef, joinCol.SQLName, orderBy, sessionVariables, params, paramIndex,
	)
	if err != nil {
		return nil, 0, err
	}

	b.WriteString(" FROM ")

	params, paramIndex = t.dialect.WriteGroupKeysFrom(
		b,
		groupedAggregateKeysAlias,
		groupedAggregateKeyCol,
		joinCol.SQLType,
		joinValues,
		params,
		paramIndex,
	)

	b.WriteString(` LEFT JOIN `)
	b.WriteString(tableRef)
	b.WriteString(` ON `)
	core.WriteQualifiedColumn(b, tableRef, joinCol.SQLName)
	b.WriteString(` = "`)
	b.WriteString(groupedAggregateKeysAlias)
	b.WriteString(`"."`)
	b.WriteString(groupedAggregateKeyCol)
	b.WriteString(`"`)

	if len(whereClause) > 0 {
		b.WriteString(" AND ")

		params, paramIndex, err = whereClause.WriteCondition(b, tableRef, params, paramIndex)
		if err != nil {
			return nil, 0, fmt.Errorf("error building where clause: %w", err)
		}
	}

	if t.hasRowLevelPermissions(role) {
		b.WriteString(" AND ")

		params, paramIndex, err = t.writeRowLevelPermissions(
			b, params, paramIndex, role, sessionVariables, tableRef,
		)
		if err != nil {
			return nil, 0, fmt.Errorf("error building row level permissions: %w", err)
		}
	}

	if setofOrder {
		params, paramIndex, err = writeGroupedSetofOrderJoin(
			b, tableRef, joinCol.SQLName, orderBy, sessionVariables, params, paramIndex,
		)
		if err != nil {
			return nil, 0, err
		}
	}

	// A CTE ORDER BY is only meaningful when distinct_on is present: it selects
	// which row each (join_key, distinct_on) group keeps. The GROUP BY in the
	// outer query discards the CTE row order otherwise, so order_by-only node
	// ordering is applied in the json_agg of writeGroupedAggregateNodes instead.
	if distinctOn != nil {
		writeGroupedDistinctOrderBy(b, orderBy)
	}

	b.WriteString(") ")

	return params, paramIndex, nil
}

// groupedSetofOrder identifies scalar SETOF functions; table aggregate order
// expressions are scalar subqueries even when their FROM function returns rows.
func groupedSetofOrder(item arguments.OrderByItem) (*computedInput, bool) {
	input, ok := item.ComputedExpression().(*computedInput)

	return input, ok && input.computed.function.ReturnSet
}

func writeGroupedComputedOrderColumns(
	b *strings.Builder, tableRef, joinCol string,
	orderBy *arguments.OrderBy, sessionVariables map[string]any,
	params []any, paramIndex int,
) ([]any, int, bool, error) {
	if orderBy == nil {
		return params, paramIndex, false, nil
	}

	setofOrder := false
	for _, item := range orderBy.Items {
		computed := item.ComputedExpression()
		if computed == nil {
			continue
		}

		b.WriteString(", ")

		// PostgreSQL forbids SRFs inside CASE: evaluate those in a guarded
		// lateral source instead of the base CTE's target list.
		if _, ok := groupedSetofOrder(item); ok {
			setofOrder = true

			core.WriteQualifiedColumn(b, `"`+groupedAggregateOrderAlias+`"`, item.Column)
		} else {
			b.WriteString("CASE WHEN ")
			core.WriteQualifiedColumn(b, tableRef, joinCol)
			b.WriteString(" IS NOT NULL THEN ")

			var err error

			params, paramIndex, err = computed.WriteExpression(
				b, tableRef, sessionVariables, params, paramIndex,
			)
			if err != nil {
				return nil, 0, false, fmt.Errorf("writing grouped computed order: %w", err)
			}

			b.WriteString(" END")
		}

		b.WriteString(" AS ")
		core.WriteQuotedIdentifier(b, item.Column)
	}

	return params, paramIndex, setofOrder, nil
}

// writeGroupedSetofOrderJoin preserves synthetic keys and omits real rows when
// an SRF yields no values. A presence marker distinguishes a returned NULL
// value from the LEFT JOIN's no-result row. Multiple SRFs in the same SELECT
// target list advance in lockstep as in the ordinary root path.
func writeGroupedSetofOrderJoin(
	b *strings.Builder, tableRef, joinCol string,
	orderBy *arguments.OrderBy, sessionVariables map[string]any,
	params []any, paramIndex int,
) ([]any, int, error) {
	b.WriteString(" LEFT JOIN LATERAL (SELECT ")

	first := true
	for _, item := range orderBy.Items {
		input, ok := groupedSetofOrder(item)
		if !ok {
			continue
		}

		if !first {
			b.WriteString(", ")
		}

		var err error

		params, paramIndex, err = input.WriteExpression(
			b, tableRef, sessionVariables, params, paramIndex,
		)
		if err != nil {
			return nil, 0, fmt.Errorf("writing grouped computed order: %w", err)
		}

		b.WriteString(" AS ")
		core.WriteQuotedIdentifier(b, item.Column)

		first = false
	}

	b.WriteString(", 1 AS ")
	core.WriteQuotedIdentifier(b, groupedAggregateOrderPresent)
	b.WriteString(" WHERE ")
	core.WriteQualifiedColumn(b, tableRef, joinCol)
	b.WriteString(" IS NOT NULL) AS ")
	core.WriteQuotedIdentifier(b, groupedAggregateOrderAlias)
	b.WriteString(" ON true WHERE ")
	core.WriteQualifiedColumn(b, tableRef, joinCol)
	b.WriteString(" IS NULL OR ")
	core.WriteQualifiedColumn(b, `"`+groupedAggregateOrderAlias+`"`, groupedAggregateOrderPresent)
	b.WriteString(" IS NOT NULL")

	return params, paramIndex, nil
}

// writeGroupedAggregateWindowCTE appends a second CTE that numbers each base-CTE
// row within its parent group:
//
//	, "_root.windowed" AS [MATERIALIZED] (
//	    SELECT *, row_number() OVER (
//	        PARTITION BY "__cs_join_key" ORDER BY <effective order_by, fallback join key>
//	    ) AS "__cs_rn"
//	    FROM "_root.base"
//	)
//
// The window numbering must run over the post-DISTINCT-ON rows (PostgreSQL
// computes DISTINCT ON in the base CTE, then this CTE numbers what survives), so
// the windowing lives in a separate CTE rather than the base SELECT. The actual
// per-group window predicate (on "__cs_rn") is applied by the outer query's
// LEFT JOIN ON clause, because a window-function output column cannot be
// referenced in the same SELECT that computes it. The outer aggregate/nodes then
// read the user-windowed rows, while a permission cap can additionally filter
// the nodes array without dropping rows from the shared source.
//
// This CTE itself appends no parameters; its consumers bind the window and
// nodes bounds where they apply.
func (t *table) writeGroupedAggregateWindowCTE(
	b *strings.Builder,
	orderBy *arguments.OrderBy,
	rowNumberColumn string,
) {
	b.WriteString(`, "`)
	b.WriteString(groupedAggregateWindowedAlias)
	b.WriteString(`" `)
	b.WriteString(t.dialect.MaterializedCTE())
	// "_root.base".* (qualified) re-exposes every base-CTE column to the outer
	// query alongside the row number; the alias qualifier keeps it unambiguous.
	b.WriteString(` (SELECT "`)
	b.WriteString(groupedAggregateBaseAlias)
	b.WriteString(`".*, row_number() OVER (PARTITION BY `)
	core.WriteQuotedIdentifier(b, groupedAggregateJoinKeyAlias)
	b.WriteString(" ORDER BY ")
	writeGroupedWindowOrderBy(b, orderBy)
	b.WriteString(`) AS "`)
	b.WriteString(rowNumberColumn)
	b.WriteString(`" FROM "`)
	b.WriteString(groupedAggregateBaseAlias)
	b.WriteString(`") `)
}

// writeGroupedWindowOrderBy writes the ORDER BY inside the row_number() window.
// It uses the user's order_by columns (qualified to the base CTE alias) when
// present, otherwise falls back to the join key so row_number() is deterministic
// SQL. Like Hasura, the intra-group order without an explicit order_by is not
// guaranteed; the fallback only guarantees a stable, valid window expression.
func writeGroupedWindowOrderBy(b *strings.Builder, orderBy *arguments.OrderBy) {
	baseRef := `"` + groupedAggregateBaseAlias + `"`

	if orderBy == nil {
		core.WriteQualifiedColumn(b, baseRef, groupedAggregateJoinKeyAlias)

		return
	}

	for i := range orderBy.Items {
		if i > 0 {
			b.WriteString(", ")
		}

		core.WriteQualifiedColumn(b, baseRef, orderBy.Items[i].Column)
		b.WriteByte(' ')
		b.WriteString(orderBy.Items[i].Direction.SQL())
	}
}

// writeGroupedWindowedFrom writes the FROM clause used when a per-group
// limit/offset is active. The requested join-key set must survive the window
// even when it removes every row of a group (limit: 0, or an offset past the
// group size), because Hasura still emits that group with count 0 / nodes []
// — verified against the live cross-database aggregate relationship. So instead
// of filtering rows out of the GROUP BY input (which would drop whole groups),
// the windowed rows are LEFT JOINed back onto the distinct key set and the
// window predicate lives in the JOIN's ON clause:
//
//	FROM (SELECT DISTINCT "__cs_join_key" FROM "_root.windowed") AS "_root.keys"
//	LEFT JOIN "_root.windowed"
//	  ON "_root.keys"."__cs_join_key" = "_root.windowed"."__cs_join_key"
//	  AND "_root.windowed"."<join_col>" IS NOT NULL
//	  AND "__cs_rn" > <offset> [AND "__cs_rn" <= <offset>+<limit>]
//
// "_root.windowed" never drops rows (it only numbers them), so its distinct
// "__cs_join_key" set is exactly the requested join keys — including the
// synthesized empty-group rows, whose join key column carries the real key and
// whose target columns are NULL. Out-of-window rows simply fail the ON clause,
// so their target columns read NULL in the outer SELECT: COUNT(<join_col>) and
// the nodes FILTER (WHERE <join_col> IS NOT NULL) then yield 0 / [] for that
// group while the group itself is preserved. Offset-only requests omit the
// upper bound (no limit); limit-only requests use offset 0. limit/offset are
// bound via dialect.Placeholder so user values never enter the SQL string.
func (t *table) writeGroupedWindowedFrom(
	b *strings.Builder,
	params []any, paramIndex int,
	joinCol *core.Column,
	limitOffset groupedLimitOffset,
) ([]any, int) {
	offset := limitOffset.effectiveOffset()

	keysRef := `"` + groupedAggregateWindowKeysAlias + `"`
	windowedRef := `"` + groupedAggregateWindowedAlias + `"`

	b.WriteString(`(SELECT DISTINCT `)
	core.WriteQuotedIdentifier(b, groupedAggregateJoinKeyAlias)
	b.WriteString(` FROM `)
	b.WriteString(windowedRef)
	b.WriteString(`) AS `)
	b.WriteString(keysRef)
	b.WriteString(` LEFT JOIN `)
	b.WriteString(windowedRef)
	b.WriteString(` ON `)
	core.WriteQualifiedColumn(b, keysRef, groupedAggregateJoinKeyAlias)
	b.WriteString(` = `)
	core.WriteQualifiedColumn(b, windowedRef, groupedAggregateJoinKeyAlias)
	b.WriteString(` AND `)
	core.WriteQualifiedColumn(b, windowedRef, joinCol.SQLName)
	b.WriteString(` IS NOT NULL AND `)
	core.WriteQuotedIdentifier(b, limitOffset.rowNumberColumn)
	b.WriteString(" > ")
	b.WriteString(t.dialect.Placeholder(paramIndex))

	params = append(params, offset)
	paramIndex++

	if limitOffset.hasLimit {
		b.WriteString(` AND `)
		core.WriteQuotedIdentifier(b, limitOffset.rowNumberColumn)
		b.WriteString(" <= ")
		b.WriteString(t.dialect.Placeholder(paramIndex))

		params = append(params, limitOffset.end(limitOffset.limit))
		paramIndex++
	}

	return params, paramIndex
}

// writeGroupedDistinctOn writes a DISTINCT ON clause partitioned by the parent
// join key: DISTINCT ON ("__cs_join_key", <distinct cols>). Prefixing the join
// key makes the distinct apply per group, so each parent row's aggregate sees
// only the rows distinct on the requested columns within that group — matching
// the root aggregate path, which distincts the whole (ungrouped) table.
func (t *table) writeGroupedDistinctOn(b *strings.Builder, distinctOn *arguments.DistinctOn) {
	b.WriteString("DISTINCT ON (")
	core.WriteQuotedIdentifier(b, groupedAggregateJoinKeyAlias)

	for _, col := range distinctOn.Columns {
		b.WriteString(", ")
		core.WriteQuotedIdentifier(b, col)
	}

	b.WriteByte(')')
}

// writeGroupedDistinctOrderBy writes the CTE ORDER BY used to resolve the
// DISTINCT ON tiebreak: ORDER BY "__cs_join_key"[, <order_by terms>]. The join
// key leads so DISTINCT ON groups per parent row; the user's order_by terms
// follow verbatim. PostgreSQL requires the DISTINCT ON columns to be a prefix
// of the ORDER BY, so a user order_by whose leading columns differ from
// distinct_on raises the same "DISTINCT ON expressions must match initial
// ORDER BY expressions" error the root aggregate path raises for that input.
//
// No params are threaded: parseGroupedAggregateArguments rejects relationship
// order_by terms, so only scalar columns (which append no parameters) reach
// here.
func writeGroupedDistinctOrderBy(b *strings.Builder, orderBy *arguments.OrderBy) {
	b.WriteString(` ORDER BY `)
	core.WriteQuotedIdentifier(b, groupedAggregateJoinKeyAlias)

	if orderBy == nil {
		return
	}

	for i := range orderBy.Items {
		b.WriteString(", ")
		core.WriteQuotedIdentifier(b, orderBy.Items[i].Column)
		b.WriteByte(' ')
		b.WriteString(orderBy.Items[i].Direction.SQL())
	}
}

// writeGroupedAggregateOuter writes:
//
//	SELECT coalesce(<json_agg>(per_group), '[]') AS "<outputAlias>"
//	FROM (
//	    SELECT <per_group_json_build_object> AS per_group
//	    FROM <source>
//	    GROUP BY <join key>
//	) AS _groups
//
// sourceAlias is the base CTE ("_root.base") for the common case, or the
// windowed CTE ("_root.windowed") when pagination or a nodes cap applies. With
// just a cap, the windowed CTE is read directly and the join key remains the
// bare "__cs_join_key". When limitOffset is active <source> becomes the windowed rows
// LEFT JOINed back onto the distinct join-key set (see writeGroupedWindowedFrom)
// so every requested group survives even when its window is empty; the join key
// is then qualified to the key-set alias because it is exposed on both sides of
// that join.
//
// The single-row, single-column result preserves the existing one-row-per-
// operation contract of Driver.ExecuteOperations: the value is a JSON array
// of group objects, each shaped with the reserved internal join key plus the
// requested GraphQL response names.
//
//nolint:funlen,cyclop // Group-key retention, windowing and expansion share this boundary.
func (t *table) writeGroupedAggregateOuter(
	b *strings.Builder,
	params []any,
	paramIndex int,
	in groupedaggdispatch.BuildInput,
	outerTypenames []typenameSelection,
	aggregateFields []aggregateFieldSelection,
	nodesFields []aggregateNodesSelection,
	joinCol *core.Column,
	outputAlias string,
	distinctOn *arguments.DistinctOn,
	orderBy *arguments.OrderBy,
	sourceAlias string,
	limitOffset groupedLimitOffset,
	expanded map[*ast.Field]string,
) ([]any, error) {
	// The join key is unambiguous (single source) in the common case but exposed
	// on both sides of the windowed LEFT JOIN, so qualify it to the key-set alias
	// there to keep the json output and GROUP BY referencing one column.
	joinKeyRef := ""
	if limitOffset.active() || len(expanded) > 0 {
		joinKeyRef = `"` + groupedAggregateWindowKeysAlias + `"`
	}

	b.WriteString(`SELECT coalesce(`)
	b.WriteString(t.dialect.JSONAggQuotedAlias("per_group"))
	b.WriteString(", ")
	b.WriteString(t.dialect.EmptyJSONArray())
	b.WriteString(`) AS "`)
	b.WriteString(outputAlias)
	b.WriteString(`" FROM (SELECT `)
	b.WriteString(t.dialect.JSONBuildObject())
	b.WriteByte('(')
	b.WriteByte('\'')
	b.WriteString(groupedAggregateKeyCol)
	b.WriteString(`', `)
	core.WriteQualifiedColumn(b, joinKeyRef, groupedAggregateJoinKeyAlias)

	for i := range outerTypenames {
		b.WriteString(", ")
		outerTypenames[i].Write(b)
	}

	for i := range aggregateFields {
		if len(aggregateFields[i].selections) == 0 {
			continue
		}

		b.WriteString(", '")
		b.WriteString(aggregateFields[i].responseName)
		b.WriteString("', ")
		b.WriteString(t.dialect.JSONBuildObject())
		b.WriteByte('(')

		for j, agg := range aggregateFields[i].selections {
			if j > 0 {
				b.WriteString(", ")
			}

			var err error

			params, paramIndex, err = t.writeGroupedAggregateSelection(
				b, agg, joinCol, sourceAlias,
				in.Variables, in.SessionVariables, params, paramIndex, expanded,
			)
			if err != nil {
				return nil, err
			}
		}

		b.WriteByte(')')
	}

	argumentPath := in.ArgumentPath
	if argumentPath == "" && in.Field != nil {
		argumentPath = errorFieldName(in.Field)
	}

	for i := range nodesFields {
		if err := t.writeGroupedAggregateNodes(
			b, nodesFields[i].responseName, nodesFields[i].field,
			in.Fragments, joinCol, distinctOn, orderBy, sourceAlias,
			in.Variables, in.SessionVariables, in.Role, &params, &paramIndex,
			childArgumentPath(argumentPath, nodesFields[i].field), limitOffset,
		); err != nil {
			return nil, err
		}
	}

	b.WriteString(`) AS "per_group" FROM `)

	// When a per-group limit/offset is active, LEFT JOIN the row-number-windowed
	// rows back onto the distinct join-key set so groups whose entire window is
	// filtered out (limit: 0, or an offset past the group size) still emit count
	// 0 / nodes []. With just a cap, the window retains all base groups and
	// their synthetic empty rows, so no additional join is needed.
	switch {
	case len(expanded) > 0:
		b.WriteString(`(SELECT DISTINCT "`)
		b.WriteString(groupedAggregateJoinKeyAlias)
		b.WriteString(`" FROM "`)
		b.WriteString(groupedAggregateBaseAlias)
		b.WriteString(`") AS "`)
		b.WriteString(groupedAggregateWindowKeysAlias)
		b.WriteString(`" LEFT JOIN "`)
		b.WriteString(sourceAlias)
		b.WriteString(`" ON `)
		core.WriteQualifiedColumn(b, joinKeyRef, groupedAggregateJoinKeyAlias)
		b.WriteString(` = `)
		core.WriteQualifiedColumn(b, `"`+sourceAlias+`"`, groupedAggregateJoinKeyAlias)
	case limitOffset.active():
		params, _ = t.writeGroupedWindowedFrom(b, params, paramIndex, joinCol, limitOffset)
	default:
		b.WriteByte('"')
		b.WriteString(sourceAlias)
		b.WriteByte('"')
	}

	b.WriteString(` GROUP BY `)
	core.WriteQualifiedColumn(b, joinKeyRef, groupedAggregateJoinKeyAlias)
	b.WriteString(`) AS "_groups"`)

	return params, nil
}

// writeGroupedAggregateSelection writes a single aggregate sub-selection. A
// bare count(*) is substituted with COUNT(<join_col>) so empty groups (rows
// synthesized by the LEFT JOIN with no matching target) count as zero. A
// column-scoped or distinct count is rendered against the source CTE alias:
// COUNT(col) already ignores the NULL columns of a synthesized empty-group row,
// so it naturally yields 0 there. Function aggregates are qualified to the same
// source CTE so the windowed limit/offset path cannot resolve columns from the
// wrong side of its LEFT JOIN. sourceAlias is the base CTE, or the windowed CTE
// when a per-group limit/offset applies.
func (t *table) writeGroupedAggregateSelection(
	b *strings.Builder, agg aggregateQuerySelection, joinCol *core.Column, sourceAlias string,
	variables, sessionVariables map[string]any, params []any, paramIndex int,
	expanded map[*ast.Field]string,
) ([]any, int, error) {
	if cs, ok := agg.(*countSelection); ok {
		if len(cs.columns) == 0 {
			b.WriteByte('\'')
			b.WriteString(cs.responseName)
			b.WriteString("', COUNT(")
			core.WriteQualifiedColumn(b, `"`+sourceAlias+`"`, joinCol.SQLName)
			b.WriteByte(')')

			return params, paramIndex, nil
		}

		cs.writeFiltered(b, `"`+sourceAlias+`"`, joinCol)

		return params, paramIndex, nil
	}

	if fs, ok := agg.(*aggregateFunctionSelection); ok {
		return fs.writeBound(
			b,
			`"`+sourceAlias+`"`,
			t,
			variables,
			sessionVariables,
			true,
			joinCol.SQLName,
			params,
			paramIndex,
			expanded,
		)
	}

	agg.Write(b)

	return params, paramIndex, nil
}

// writeGroupedAggregateNodes writes the nodes response entry: a json_agg of an
// inline row-to-json expression, FILTERed by join_col IS NOT NULL so empty
// groups produce [] rather than an array containing a single all-null row.
// A permission cap adds a row-number bound to this FILTER only.
//
// Node ordering is applied inside the json_agg (the GROUP BY discards the source
// CTE row order): by the user's order_by columns when present, otherwise by the
// distinct_on columns when distinct_on is present (matching the root aggregate
// path, which orders distinct_on nodes by the distinct columns).
//
// Ordinary nested relationships still need LATERAL joins that do not compose
// with this GROUP BY. Table computed fields can use a correlated scalar
// subquery inside each aggregate-row JSON expression instead.
//
//nolint:funlen // Grouped node serialization keeps the column and computed table JSON expressions together.
func (t *table) writeGroupedAggregateNodes(
	b *strings.Builder,
	responseName string,
	nodesField *ast.Field,
	fragments ast.FragmentDefinitionList,
	joinCol *core.Column,
	distinctOn *arguments.DistinctOn,
	orderBy *arguments.OrderBy,
	sourceAlias string,
	variables, sessionVariables map[string]any,
	role string,
	params *[]any,
	paramIndex *int,
	argumentPath string,
	limitOffset groupedLimitOffset,
) error {
	columns, relationships, err := t.astToQuerySelection(nodesField, fragments, role)
	if err != nil {
		return err
	}

	for _, rel := range relationships {
		if rel.computed == nil {
			return errGroupedAggregateNestedRelationships
		}
	}

	b.WriteString(", '")
	b.WriteString(responseName)
	b.WriteString("', coalesce(")

	var rowB strings.Builder

	t.dialect.WriteJSONRowPrefix(&rowB)

	first, nextParams, nextIndex, err := t.writeQueryNodeColumns(
		&rowB, columns, sourceAlias, variables, sessionVariables, *params, *paramIndex,
		argumentPath,
	)
	if err != nil {
		return fmt.Errorf("building computed grouped nodes: %w", err)
	}

	*params, *paramIndex = nextParams, nextIndex

	for _, rel := range relationships {
		if first {
			rowB.WriteString(", ")
		}

		var relSQL strings.Builder

		*params, *paramIndex, err = rel.buildSelectionSQL(
			&relSQL, rel.field, fragments, variables, role, sessionVariables,
			nil, *params, *paramIndex, sourceAlias,
			sqlAlias(sourceAlias, ".r.", rel.alias), argumentPath,
		)
		if err != nil {
			return fmt.Errorf("building grouped computed table %s: %w", rel.alias, err)
		}

		t.dialect.WriteJSONRowColumn(&rowB, rel.alias, "("+relSQL.String()+")")

		first = true
	}

	t.dialect.WriteJSONRowSuffixNoAlias(&rowB)
	t.writeGroupedNodesOrderBy(&rowB, distinctOn, orderBy, sourceAlias)

	b.WriteString(t.dialect.JSONAggRawExpr(rowB.String()))
	b.WriteString(` FILTER (WHERE `)
	core.WriteQualifiedColumn(b, `"`+sourceAlias+`"`, joinCol.SQLName)
	b.WriteString(" IS NOT NULL")

	if limitOffset.hasNodesCap {
		column, bound := limitOffset.rowNumberColumn, limitOffset.end(limitOffset.nodesCap)
		if limitOffset.nodeNumberColumn != "" {
			// The expanded source already starts after the client's offset.
			column, bound = limitOffset.nodeNumberColumn, limitOffset.nodesCap
		}

		b.WriteString(" AND ")
		core.WriteQualifiedColumn(b, `"`+sourceAlias+`"`, column)
		b.WriteString(" <= ")
		b.WriteString(t.dialect.Placeholder(*paramIndex))

		*params = append(*params, bound)
		*paramIndex++
	}

	b.WriteString("), ")
	b.WriteString(t.dialect.EmptyJSONArray())
	b.WriteByte(')')

	return nil
}

// writeGroupedNodesOrderBy appends an ORDER BY for the per-group nodes json_agg,
// referencing the source CTE alias. The user's order_by columns take precedence;
// when only distinct_on is present the nodes are ordered by the distinct columns
// (ASC NULLS LAST), mirroring the root aggregate path's distinct_on node order.
// Both reference "<sourceAlias>".<col> because the json_agg runs over that CTE.
func (t *table) writeGroupedNodesOrderBy(
	b *strings.Builder,
	distinctOn *arguments.DistinctOn,
	orderBy *arguments.OrderBy,
	sourceAlias string,
) {
	baseRef := `"` + sourceAlias + `"`

	switch {
	case orderBy != nil:
		b.WriteString(" ORDER BY ")

		for i := range orderBy.Items {
			if i > 0 {
				b.WriteString(", ")
			}

			core.WriteQualifiedColumn(b, baseRef, orderBy.Items[i].Column)
			b.WriteByte(' ')
			b.WriteString(orderBy.Items[i].Direction.SQL())
		}
	case distinctOn != nil:
		b.WriteString(" ORDER BY ")

		for i, col := range distinctOn.Columns {
			if i > 0 {
				b.WriteString(", ")
			}

			core.WriteQualifiedColumn(b, baseRef, col)
			b.WriteString(" ASC NULLS LAST")
		}
	}
}
