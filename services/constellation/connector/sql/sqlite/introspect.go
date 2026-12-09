package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries/core"
	"github.com/nhost/nhost/services/constellation/connector/sql/introspection"
	"github.com/nhost/nhost/services/constellation/metadata"
)

const (
	sqliteTypeInt4 = "int4"
	sqliteTypeInt2 = "int2"
)

var errImplicitForeignKeyPrimaryKey = errors.New(
	"implicit foreign key does not match target primary key",
)

// Introspect returns the database objects (tables, columns, primary keys,
// foreign keys, unique constraints) for the relations listed in dbMeta.
// Introspection is metadata-scoped: untracked tables and views in
// sqlite_master are never visited. This mirrors the PostgreSQL driver so the
// two backends produce comparable Objects, and so reconcile's "table not
// found" branch is the single place that handles tracked entities the
// database does not actually expose.
func (c *Client) Introspect(
	ctx context.Context, dbMeta *metadata.DatabaseMetadata,
) (*introspection.Objects, error) {
	objs := introspection.NewObjects()

	tableNames := trackedTableNames(dbMeta)
	if len(tableNames) == 0 {
		return objs, nil
	}

	tables, err := introspectTables(ctx, c.db, tableNames)
	if err != nil {
		return nil, fmt.Errorf("failed to introspect tables: %w", err)
	}

	schema := &introspection.Schema{
		Tables: make(map[string]*introspection.Table, len(tables)),
	}

	for i := range tables {
		schema.Tables[tables[i].Name] = &tables[i]
	}

	objs.Schemas[""] = schema
	objs.EnumValues = introspectEnumValues(ctx, c.db, dbMeta, schema.Tables)

	return objs, nil
}

// trackedTableNames returns the set of table names dbMeta references. SQLite
// has no schema namespace, so the schema component of each TableSource is
// ignored and a duplicate-collapsing set semantics are used: if two
// TableMetadata entries point to the same name (which would itself be a
// metadata error caught elsewhere) the table is still introspected exactly
// once.
func trackedTableNames(dbMeta *metadata.DatabaseMetadata) []string {
	if len(dbMeta.Tables) == 0 {
		return nil
	}

	seen := make(map[string]struct{}, len(dbMeta.Tables))
	names := make([]string, 0, len(dbMeta.Tables))

	for i := range dbMeta.Tables {
		name := dbMeta.Tables[i].Table.Name
		if _, ok := seen[name]; ok {
			continue
		}

		seen[name] = struct{}{}

		names = append(names, name)
	}

	return names
}

// introspectTables returns a fully-populated [introspection.Table] for each
// tracked name that exists in sqlite_master (columns, primary keys, foreign
// keys, unique constraints). Tracked names with no matching sqlite_master
// row are silently elided so the outer reconcile pass can record a
// kind=table inconsistency instead of failing the source.
func introspectTables(
	ctx context.Context, q Querier, tableNames []string,
) ([]introspection.Table, error) {
	entries, err := getTableNames(ctx, q, tableNames)
	if err != nil {
		return nil, fmt.Errorf("listing tables: %w", err)
	}

	tables := make([]introspection.Table, 0, len(entries))

	for _, entry := range entries {
		t, err := introspectTable(ctx, q, entry.name, entry.isView)
		if err != nil {
			return nil, fmt.Errorf("failed to introspect table %s: %w", entry.name, err)
		}

		tables = append(tables, *t)
	}

	return tables, nil
}

// relationEntry pairs a relation name with whether it is a view; the kind is
// needed at construction time so we can populate IsView / IsInsertable /
// IsUpdatable directly on the introspected Table.
type relationEntry struct {
	name   string
	isView bool
}

// getTableNames returns the subset of `tableNames` that exists in
// sqlite_master as either a table or a view (excluding the internal sqlite_*
// objects), paired with whether each one is a view. The result is ordered by
// name so the rest of introspection sees a stable slice. Tracked names with
// no matching sqlite_master row are silently dropped.
func getTableNames(
	ctx context.Context, q Querier, tableNames []string,
) ([]relationEntry, error) {
	if len(tableNames) == 0 {
		return nil, nil
	}

	placeholders := strings.Repeat("?,", len(tableNames)-1) + "?"
	query := `SELECT name, type FROM sqlite_master
		 WHERE type IN ('table', 'view')
		 AND name NOT LIKE 'sqlite_%'
		 AND name IN (` + placeholders + `)
		 ORDER BY name`

	args := make([]any, len(tableNames))
	for i, name := range tableNames {
		args[i] = name
	}

	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to query sqlite_master: %w", err)
	}
	defer rows.Close()

	var entries []relationEntry

	for rows.Next() {
		var (
			name    string
			relKind string
		)
		if err := rows.Scan(&name, &relKind); err != nil {
			return nil, fmt.Errorf("failed to scan table name: %w", err)
		}

		entries = append(entries, relationEntry{name: name, isView: relKind == "view"})
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating table names: %w", err)
	}

	return entries, nil
}

// introspectTable builds a complete [introspection.Table] for one SQLite table
// by reading PRAGMA table_xinfo (columns + primary key), PRAGMA
// foreign_key_list (FKs), and PRAGMA index_list / index_info (unique
// constraints) in turn. SQLite has no per-table or per-column comment system,
// so the corresponding fields are always nil.
//
// SQLite views are read-only by default. A view becomes writable when it is
// backed by INSTEAD OF triggers — INSTEAD OF INSERT makes the view
// insertable, INSTEAD OF UPDATE or DELETE makes it "updatable" in the sense
// the introspection model uses (IsUpdatable gates both UPDATE and DELETE,
// matching Postgres' information_schema.views.is_updatable). For base tables
// we always report (true, true).
func introspectTable(
	ctx context.Context,
	q Querier,
	tableName string,
	isView bool,
) (*introspection.Table, error) {
	hasExplicitPKIndex := false

	if !isView {
		has, err := tableHasExplicitPKIndex(ctx, q, tableName)
		if err != nil {
			return nil, fmt.Errorf("reading explicit PK index flag: %w", err)
		}

		hasExplicitPKIndex = has
	}

	columnInfo, err := getColumnsAndPKs(ctx, q, tableName, hasExplicitPKIndex)
	if err != nil {
		return nil, fmt.Errorf("reading columns: %w", err)
	}

	fks, err := getForeignKeys(ctx, q, tableName)
	if err != nil {
		return nil, fmt.Errorf("reading foreign keys: %w", err)
	}

	ucs, err := getUniqueConstraints(ctx, q, tableName)
	if err != nil {
		return nil, fmt.Errorf("reading unique constraints: %w", err)
	}

	isInsertable := !isView
	isUpdatable := !isView

	if isView {
		insertable, updatable, terr := getViewMutability(ctx, q, tableName)
		if terr != nil {
			return nil, fmt.Errorf("reading view mutability: %w", terr)
		}

		isInsertable = insertable
		isUpdatable = updatable
	}

	return &introspection.Table{
		Schema:                   "",
		Name:                     tableName,
		Comment:                  nil,
		Columns:                  columnInfo.columns,
		PrimaryKeys:              columnInfo.primaryKeys,
		PrimaryKeyConstraintName: "",
		ForeignKeys:              fks,
		UniqueConstraints:        ucs,
		IsView:                   isView,
		IsInsertable:             isInsertable,
		IsUpdatable:              isUpdatable,
	}, nil
}

// getViewMutability inspects sqlite_master for INSTEAD OF triggers attached
// to viewName and returns (insertable, updatable). A view is "insertable" if
// it has an INSTEAD OF INSERT trigger, and "updatable" if it has an
// INSTEAD OF UPDATE or INSTEAD OF DELETE trigger — matching how Postgres'
// information_schema.views.is_updatable conflates UPDATE and DELETE.
//
// The match is done by scanning each trigger's stored CREATE TRIGGER text
// for the INSTEAD OF clause and the operation keyword. SQLite stores the
// original SQL verbatim (modulo case-folding by the parser is not applied),
// so the comparison normalises to upper case before substring matching.
// Only the header (everything before the trigger body's BEGIN keyword) is
// searched, so trigger bodies containing the literal phrase "INSTEAD OF
// <op>" inside a string literal or comment cannot create false positives —
// SQLite's CREATE TRIGGER grammar always places the INSTEAD OF clause
// between CREATE TRIGGER <name> and ON <table>, both of which precede BEGIN.
func getViewMutability(
	ctx context.Context, q Querier, viewName string,
) (bool, bool, error) {
	rows, err := q.QueryContext(
		ctx,
		`SELECT sql FROM sqlite_master
		 WHERE type = 'trigger' AND tbl_name = ? AND sql IS NOT NULL`,
		viewName,
	)
	if err != nil {
		return false, false, fmt.Errorf("failed to query triggers: %w", err)
	}
	defer rows.Close()

	var insertable, updatable bool

	for rows.Next() {
		var sql string
		if err := rows.Scan(&sql); err != nil {
			return false, false, fmt.Errorf("failed to scan trigger sql: %w", err)
		}

		// Restrict the search to the trigger header (the text before the
		// standalone BEGIN keyword) so phrases inside the trigger body
		// (string literals, comments, nested statements) cannot be mistaken
		// for the header's INSTEAD OF <op> marker. The boundary check is
		// required because the trigger or target relation may itself be
		// named with a "BEGIN" substring (e.g. `begin_audit`,
		// `v_begin`), and a plain `strings.Index` would otherwise truncate
		// the header before the real INSTEAD OF clause and regress the
		// detection into a false negative.
		upper := strings.ToUpper(sql)
		if idx := indexBeginKeyword(upper); idx >= 0 {
			upper = upper[:idx]
		}

		if !strings.Contains(upper, "INSTEAD OF") {
			continue
		}

		// Evaluate the INSERT and UPDATE/DELETE markers independently rather
		// than via a switch: SQLite restricts each trigger to a single event,
		// but the header text can still mention a different INSTEAD OF
		// operation inside a SQL comment. A switch would let the first
		// branch win and silently mask the real event, mirroring the
		// header-content false-positive concern handled elsewhere in this
		// file.
		if strings.Contains(upper, "INSTEAD OF INSERT") {
			insertable = true
		}

		if strings.Contains(upper, "INSTEAD OF UPDATE") ||
			strings.Contains(upper, "INSTEAD OF DELETE") {
			updatable = true
		}
	}

	if err := rows.Err(); err != nil {
		return false, false, fmt.Errorf("error iterating triggers: %w", err)
	}

	return insertable, updatable, nil
}

// indexBeginKeyword returns the byte offset of the first standalone BEGIN
// keyword in upper (which the caller has already upper-cased), or -1 if there
// is none. A match must be flanked on both sides by characters that are not
// part of a SQLite identifier — letters, digits, underscore and `$` — so that
// identifiers such as `begin_audit` or `v_begin` are not mistaken for the
// trigger body's opening keyword.
func indexBeginKeyword(upper string) int {
	const keyword = "BEGIN"

	start := 0
	for {
		rel := strings.Index(upper[start:], keyword)
		if rel < 0 {
			return -1
		}

		idx := start + rel
		if isStandaloneKeyword(upper, idx, len(keyword)) {
			return idx
		}

		start = idx + 1
	}
}

// isStandaloneKeyword reports whether the keyword of length keywordLen
// starting at idx in s is bounded by non-identifier characters on both sides.
// SQLite identifiers can contain letters, digits, underscore and `$`; any
// other byte (whitespace, punctuation, start/end of string) is treated as a
// boundary.
func isStandaloneKeyword(s string, idx, keywordLen int) bool {
	if idx > 0 && isIdentByte(s[idx-1]) {
		return false
	}

	end := idx + keywordLen
	if end < len(s) && isIdentByte(s[end]) {
		return false
	}

	return true
}

// isIdentByte reports whether b can appear inside an unquoted SQLite
// identifier. SQLite accepts ASCII letters, digits, underscore, and `$` in
// identifier name characters; the caller has already upper-cased the input so
// lower-case letters never reach this check.
func isIdentByte(b byte) bool {
	switch {
	case b >= 'A' && b <= 'Z':
		return true
	case b >= '0' && b <= '9':
		return true
	case b == '_' || b == '$':
		return true
	default:
		return false
	}
}

// pkEntry pairs a primary-key column name with its ordinal position (1-based)
// so PK columns scanned from PRAGMA table_xinfo in row order can be re-sorted
// into the table's declared PK order.
type pkEntry struct {
	name  string
	order int
}

type tableColumnInfo struct {
	columns     []introspection.Column
	primaryKeys []string
}

// getColumnsAndPKs returns the column metadata and primary-key column list
// for tableName by querying PRAGMA table_xinfo. The xinfo variant is used over
// table_info so that hidden / generated columns are included.
//
// PRAGMA table_xinfo returns rows of (cid, name, type, notnull, dflt_value,
// pk, hidden); the Scan call below tracks that exact column order. The hidden
// column carries 0 (normal), 1 (virtual-table hidden), 2 (virtual generated),
// or 3 (stored generated) — values 2 and 3 mark a column as generated. The pk
// column is 0 for non-PK columns and an ascending 1-based index identifying
// the PK component otherwise.
//
// hasExplicitPKIndex signals that SQLite has synthesised an explicit
// `pk`-origin index for this table's primary key (see
// [tableHasExplicitPKIndex]). Any such index disqualifies the table from the
// rowid-alias rule: it fires for WITHOUT ROWID tables, INTEGER PRIMARY KEY
// DESC (the DESC form cannot alias the rowid), and PK declarations that
// otherwise diverge from the integer-affinity-as-alias shortcut. Views
// always pass false.
func getColumnsAndPKs( //nolint:funlen // PRAGMA scan and returned column metadata are one pass.
	ctx context.Context, q Querier, tableName string, hasExplicitPKIndex bool,
) (tableColumnInfo, error) {
	query := "PRAGMA table_xinfo(" + core.QuoteIdentifier(tableName) + ")"

	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return tableColumnInfo{}, fmt.Errorf("failed to query table_xinfo: %w", err)
	}
	defer rows.Close()

	var (
		columns      []introspection.Column
		pkCols       []pkEntry
		declaredType = make(map[string]string)
	)

	for rows.Next() {
		var (
			cid       int
			name      string
			colType   string
			notNull   bool
			dfltValue *string
			pk        int
			hidden    int
		)

		if err := rows.Scan(&cid, &name, &colType, &notNull, &dfltValue, &pk, &hidden); err != nil {
			return tableColumnInfo{}, fmt.Errorf("failed to scan column: %w", err)
		}

		mappedType := mapSQLiteType(colType)
		declaredType[name] = colType

		columns = append(columns, introspection.Column{
			Name:            name,
			Type:            mappedType,
			PhysicalSQLType: "",
			RestoreSQLType:  "",
			IsNullable:      !notNull,
			IsGenerated:     hidden == 2 || hidden == 3, // virtual or stored generated
			IsIdentity:      false,                      // populated by markRowidAliasIdentity
			IsArray:         false,
			SupportsMinMax:  typeSupportsMinMax(mappedType),
			SupportsInc:     typeSupportsInc(mappedType),
			SupportsAgg:     typeSupportsAgg(mappedType),
			Default:         dfltValue,
			Comment:         nil, // SQLite has no column comments
		})

		if pk > 0 {
			pkCols = append(pkCols, pkEntry{name: name, order: pk})
		}
	}

	if err := rows.Err(); err != nil {
		return tableColumnInfo{}, fmt.Errorf("error iterating columns: %w", err)
	}

	pks := make([]string, len(pkCols))
	for _, p := range pkCols {
		pks[p.order-1] = p.name
	}

	markRowidAliasIdentity(columns, pks, declaredType, hasExplicitPKIndex)

	return tableColumnInfo{
		columns:     columns,
		primaryKeys: pks,
	}, nil
}

// getPrimaryKeys returns tableName's primary-key columns in declared order.
// Rowid-alias detection does not affect this lookup because it only controls
// column identity metadata.
func getPrimaryKeys(
	ctx context.Context, q Querier, tableName string,
) ([]string, error) {
	const query = `
SELECT name
FROM pragma_table_xinfo(?)
WHERE pk > 0
ORDER BY pk`

	rows, err := q.QueryContext(ctx, query, tableName)
	if err != nil {
		return nil, fmt.Errorf("failed to query table_xinfo primary keys: %w", err)
	}
	defer rows.Close()

	var primaryKeys []string

	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("failed to scan primary key column: %w", err)
		}

		primaryKeys = append(primaryKeys, name)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating primary key columns: %w", err)
	}

	return primaryKeys, nil
}

// markRowidAliasIdentity applies SQLite's rowid-alias rule in place against
// columns: a single-column PK whose declared type is exactly "INTEGER"
// (case-insensitive, no precision/affinity suffixes) becomes an alias for the
// implicit ROWID and is auto-populated by the engine when the insert payload
// omits it. AUTOINCREMENT only adds monotonicity guarantees on top of the
// alias, so the detection here intentionally matches both with-and-without-
// AUTOINCREMENT shapes.
//
// hasExplicitPKIndex is the structural disqualifier: when SQLite has
// synthesised an explicit `pk`-origin index for the PK
// (see [tableHasExplicitPKIndex]) the table cannot have a rowid alias. That
// single signal covers WITHOUT ROWID tables and INTEGER PRIMARY KEY DESC —
// the DESC form is documented as a non-alias because it cannot use the
// rowid's ascending B-tree order — without parsing the CREATE TABLE text.
func markRowidAliasIdentity(
	columns []introspection.Column,
	pks []string,
	declaredType map[string]string,
	hasExplicitPKIndex bool,
) {
	if hasExplicitPKIndex || len(pks) != 1 {
		return
	}

	pkName := pks[0]
	if !strings.EqualFold(strings.TrimSpace(declaredType[pkName]), "INTEGER") {
		return
	}

	for i := range columns {
		if columns[i].Name == pkName {
			columns[i].IsIdentity = true

			return
		}
	}
}

// tableHasExplicitPKIndex reports whether SQLite has synthesised an explicit
// `pk`-origin index for tableName's primary key. Reading PRAGMA index_list
// for any row with origin = 'pk' is the structural signal that the table's
// PK is NOT backed by the implicit rowid — i.e. it cannot be a rowid alias:
//
//   - WITHOUT ROWID tables always get a `pk`-origin index over the PK.
//   - INTEGER PRIMARY KEY DESC gets a `pk`-origin index because the DESC
//     ordering disables the rowid-alias shortcut.
//   - Plain INTEGER PRIMARY KEY (with or without AUTOINCREMENT, with or
//     without an explicit ASC) does NOT get one; the PK is the rowid alias.
//
// Using this single PRAGMA signal replaces a fragile substring scan of the
// CREATE TABLE text that previously misidentified tables whose SQL contained
// `WITHOUT ROWID` inside a CHECK literal, comment, or quoted identifier.
//
// Returns false (and no error) for tables with no indexes, which is the
// expected shape for the rowid-aliased case.
func tableHasExplicitPKIndex(
	ctx context.Context, q Querier, tableName string,
) (bool, error) {
	query := "PRAGMA index_list(" + core.QuoteIdentifier(tableName) + ")"

	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return false, fmt.Errorf("failed to query index_list: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			seq     int
			name    string
			unique  bool
			origin  string
			partial bool
		)

		if err := rows.Scan(&seq, &name, &unique, &origin, &partial); err != nil {
			return false, fmt.Errorf("failed to scan index_list entry: %w", err)
		}

		if origin == "pk" {
			return true, nil
		}
	}

	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("error iterating index_list: %w", err)
	}

	return false, nil
}

// foreignKeyEntry is the raw shape of a PRAGMA foreign_key_list row needed by
// getForeignKeys. The referenced column is nullable because SQLite leaves it
// unset for REFERENCES clauses that implicitly target the parent primary key.
type foreignKeyEntry struct {
	id    int
	seq   int
	table string
	from  string
	to    sql.NullString
}

// getForeignKeys returns the outbound foreign keys declared on tableName via
// PRAGMA foreign_key_list. PRAGMA foreign_key_list returns rows of (id, seq,
// table, from, to, on_update, on_delete, match) — the Scan call below tracks
// that exact column order. The id identifies the constraint, while seq positions
// the column within that constraint and within the parent primary key for an
// implicit reference. The on_update, on_delete, and match columns are unused
// because the introspection model has no fields for them today.
func getForeignKeys(
	ctx context.Context, q Querier, tableName string,
) ([]introspection.ForeignKey, error) {
	query := "PRAGMA foreign_key_list(" + core.QuoteIdentifier(tableName) + ")"

	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to query foreign_key_list: %w", err)
	}
	defer rows.Close()

	var entries []foreignKeyEntry

	for rows.Next() {
		var (
			entry     foreignKeyEntry
			onUpdate  string
			onDelete  string
			matchRule string
		)

		if err := rows.Scan(
			&entry.id,
			&entry.seq,
			&entry.table,
			&entry.from,
			&entry.to,
			&onUpdate,
			&onDelete,
			&matchRule,
		); err != nil {
			return nil, fmt.Errorf("failed to scan foreign key: %w", err)
		}

		entries = append(entries, entry)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating foreign keys: %w", err)
	}

	return resolveForeignKeyEntries(ctx, q, tableName, entries)
}

// resolveForeignKeyEntries converts PRAGMA foreign_key_list rows into foreign
// keys whose Constraint is the per-table PRAGMA id. When a row's `to` value is
// NULL, seq selects the referenced table's primary-key column; those primary-key
// lookups are cached per referenced table.
func resolveForeignKeyEntries(
	ctx context.Context,
	q Querier,
	tableName string,
	entries []foreignKeyEntry,
) ([]introspection.ForeignKey, error) {
	primaryKeysByTable := make(map[string][]string)

	var fks []introspection.ForeignKey

	for _, entry := range entries {
		foreignColumnName := entry.to.String

		if !entry.to.Valid {
			primaryKeys, ok := primaryKeysByTable[entry.table]
			if !ok {
				resolvedPrimaryKeys, err := getPrimaryKeys(ctx, q, entry.table)
				if err != nil {
					return nil, fmt.Errorf(
						"reading primary key for implicit foreign key target %s: %w",
						entry.table,
						err,
					)
				}

				primaryKeys = resolvedPrimaryKeys
				primaryKeysByTable[entry.table] = primaryKeys
			}

			if entry.seq < 0 || entry.seq >= len(primaryKeys) {
				return nil, fmt.Errorf(
					"%w: foreign key %d on %s references position %d on %s, which has %d columns",
					errImplicitForeignKeyPrimaryKey,
					entry.id,
					tableName,
					entry.seq,
					entry.table,
					len(primaryKeys),
				)
			}

			foreignColumnName = primaryKeys[entry.seq]
		}

		fks = append(fks, introspection.ForeignKey{
			Constraint:        strconv.Itoa(entry.id),
			ColumnName:        entry.from,
			ForeignSchema:     "",
			ForeignTable:      entry.table,
			ForeignColumnName: foreignColumnName,
		})
	}

	return fks, nil
}

// getUniqueConstraints returns the unique-constraint metadata for tableName.
// It walks PRAGMA index_list (rows of seq, name, unique, origin, partial),
// keeps only indexes flagged unique=1 and partial=0, and then calls
// [getIndexColumns] for each one. SQLite ON CONFLICT targets for partial unique
// indexes must repeat the index predicate, which this metadata model cannot
// represent, so partial indexes are deliberately not exposed as upsert
// constraints. Expression and rowid unique indexes are also skipped because the
// GraphQL upsert metadata can only render column-list conflict targets. Indexes
// with origin=pk are deliberately excluded: the primary-key constraint is
// already represented separately, and exposing SQLite's PK-backed autoindex as a
// unique constraint would add a duplicate upsert target that PostgreSQL
// introspection does not produce.
func getUniqueConstraints(
	ctx context.Context, q Querier, tableName string,
) ([]introspection.UniqueConstraint, error) {
	query := "PRAGMA index_list(" + core.QuoteIdentifier(tableName) + ")"

	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to query index_list: %w", err)
	}
	defer rows.Close()

	var indexNames []string

	for rows.Next() {
		var (
			seq     int
			name    string
			unique  bool
			origin  string
			partial bool
		)

		if err := rows.Scan(&seq, &name, &unique, &origin, &partial); err != nil {
			return nil, fmt.Errorf("failed to scan index entry: %w", err)
		}

		if unique && !partial && origin != "pk" {
			indexNames = append(indexNames, name)
		}
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating index_list: %w", err)
	}

	var constraints []introspection.UniqueConstraint

	for _, name := range indexNames {
		cols, ok, err := getIndexColumns(ctx, q, name)
		if err != nil {
			return nil, fmt.Errorf("reading columns for index %s: %w", name, err)
		}

		if !ok {
			continue
		}

		constraints = append(constraints, introspection.UniqueConstraint{
			Name:             name,
			Columns:          cols,
			NullsNotDistinct: false,
			SchemaOnly:       false,
		})
	}

	return constraints, nil
}

// getIndexColumns returns the column names belonging to indexName, in index
// order, plus whether the index can be represented as a column-list conflict
// target. PRAGMA index_xinfo returns rows of (seqno, cid, name, desc, coll,
// key); only rows with key=1 are the declared index key. Expression terms and
// rowid terms have negative cids and expression terms have NULL names, so any
// such key row makes the index unusable as GraphQL upsert metadata.
func getIndexColumns(
	ctx context.Context, q Querier, indexName string,
) ([]string, bool, error) {
	query := "PRAGMA index_xinfo(" + core.QuoteIdentifier(indexName) + ")"

	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return nil, false, fmt.Errorf("failed to query index_xinfo: %w", err)
	}
	defer rows.Close()

	var (
		cols      []string
		canTarget = true
	)

	for rows.Next() {
		var (
			seqno int
			cid   int
			name  sql.NullString
			desc  bool
			coll  sql.NullString
			key   bool
		)

		if err := rows.Scan(&seqno, &cid, &name, &desc, &coll, &key); err != nil {
			return nil, false, fmt.Errorf("failed to scan index column: %w", err)
		}

		if !key {
			continue
		}

		if cid < 0 || !name.Valid {
			canTarget = false
			continue
		}

		cols = append(cols, name.String)
	}

	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("error iterating index columns: %w", err)
	}

	if !canTarget || len(cols) == 0 {
		return nil, false, nil
	}

	return cols, true, nil
}

// introspectEnumValues reads the value+description rows from every table that
// metadata flags as an enum (TableMetadata.IsEnum). For each such table it
// uses [introspection.Table.EnumColumns] to find the value column (the single
// PK column) and the optional description column, then delegates to
// [getEnumTable]. Returns a map keyed by "schema.table" — schema is always
// empty on SQLite since there is no schema namespace. Missing enum tables are
// silently elided here so the outer reconcile pass records the table-level
// inconsistency first. Present enum tables with invalid shape, query errors,
// or empty value sets are also elided; reconcile records enum_values for those
// and drops the table from the source entirely, matching Hasura. Demoting it
// to a regular table would silently widen the input contract for every FK
// column pointing at it.
func introspectEnumValues(
	ctx context.Context,
	q Querier,
	dbMeta *metadata.DatabaseMetadata,
	tables map[string]*introspection.Table,
) map[string][]introspection.EnumValue {
	result := make(map[string][]introspection.EnumValue)

	for i := range dbMeta.Tables {
		tableMeta := &dbMeta.Tables[i]

		if !tableMeta.IsEnum {
			continue
		}

		schemaName := tableMeta.Table.Schema
		tableName := tableMeta.Table.Name

		// Look up introspected table to determine actual column names
		table, ok := tables[tableName]
		if !ok {
			continue
		}

		valueCol, descCol, err := table.EnumColumns()
		if err != nil {
			continue
		}

		enumValues, err := getEnumTable(ctx, q, tableName, valueCol, descCol)
		if err != nil || len(enumValues) == 0 {
			continue
		}

		key := schemaName + "." + tableName
		result[key] = enumValues
	}

	return result
}

// getEnumTable queries an enum table for its values and (optionally) per-row
// descriptions. valueCol is the PK column holding enum values; descCol is the
// optional description column — an empty string drops the description from the
// SELECT and the Scan path keys off that single source of truth so the two
// branches cannot drift.
func getEnumTable(
	ctx context.Context, q Querier, tableName, valueCol, descCol string,
) ([]introspection.EnumValue, error) {
	selectCols := core.QuoteIdentifier(valueCol)
	if descCol != "" {
		selectCols += ", " + core.QuoteIdentifier(descCol)
	}

	query := fmt.Sprintf(
		"SELECT %s FROM %s ORDER BY %s",
		selectCols,
		core.QuoteIdentifier(tableName),
		core.QuoteIdentifier(valueCol),
	)

	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to query enum table: %w", err)
	}
	defer rows.Close()

	var enumValues []introspection.EnumValue

	for rows.Next() {
		var (
			value       string
			description *string
		)

		scanDests := []any{&value}
		if descCol != "" {
			scanDests = append(scanDests, &description)
		}

		if err := rows.Scan(scanDests...); err != nil {
			return nil, fmt.Errorf("failed to scan enum row: %w", err)
		}

		desc := ""
		if description != nil {
			desc = *description
		}

		enumValues = append(enumValues, introspection.EnumValue{
			Value:   value,
			Comment: desc,
		})
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating enum rows: %w", err)
	}

	return enumValues, nil
}

// mapSQLiteType maps a SQLite column type declaration to a normalized type
// name compatible with the rest of the introspection system. The prefix-based
// switch implements SQLite's column-affinity rules (see
// https://sqlite.org/datatype3.html#determination_of_column_affinity §3.1):
// declarations are normalized to upper-case and inspected for the substring
// markers SQLite itself uses — INT-prefixed names take integer affinity, the
// CHAR / CLOB / TEXT family takes text affinity, BLOB or empty take none /
// bytea, REAL / FLOAT / DOUBLE-prefixed names take real affinity, and
// anything else falls through to text. The high cyclomatic complexity is
// intrinsic to this rule set; the function is otherwise a flat type switch
// with no branching on external state.
func mapSQLiteType(sqliteType string) string { //nolint:gocyclo,cyclop
	upper := strings.ToUpper(strings.TrimSpace(sqliteType))

	switch {
	case upper == "INTEGER" || upper == "BIGINT":
		return "int8" //nolint:goconst // matches sibling type cases that also nolint goconst
	case upper == "INT" || upper == "MEDIUMINT":
		return sqliteTypeInt4
	case upper == "SMALLINT" || upper == "TINYINT":
		return sqliteTypeInt2
	case upper == "REAL" || upper == "FLOAT" || upper == "DOUBLE" ||
		strings.HasPrefix(upper, "DOUBLE "):
		return "float8" //nolint:goconst
	case upper == "BOOLEAN" || upper == "BOOL":
		return "bool"
	case upper == "NUMERIC" || upper == "DECIMAL" ||
		strings.HasPrefix(upper, "NUMERIC(") || strings.HasPrefix(upper, "DECIMAL("):
		return "numeric" //nolint:goconst
	case upper == "TEXT" || upper == "CLOB" ||
		strings.HasPrefix(upper, "VARCHAR") || strings.HasPrefix(upper, "CHAR") ||
		strings.HasPrefix(upper, "VARYING") || strings.HasPrefix(upper, "NCHAR") ||
		strings.HasPrefix(upper, "NVARCHAR") || strings.HasPrefix(upper, "NATIVE"):
		return "text" //nolint:goconst
	case upper == "BLOB" || upper == "":
		return "bytea"
	case upper == "DATE":
		return "date"
	case upper == "DATETIME" || upper == "TIMESTAMP" ||
		strings.HasPrefix(upper, "TIMESTAMP"):
		return "timestamptz"
	case upper == "UUID":
		return "uuid"
	case upper == "JSON" || upper == "JSONB":
		return "json"
	default:
		return "text"
	}
}

// typeSupportsMinMax returns whether a mapped type supports min/max aggregation.
func typeSupportsMinMax(mappedType string) bool {
	switch mappedType {
	case "int8",
		sqliteTypeInt4,
		sqliteTypeInt2,
		"float8",
		"numeric",
		"text",
		"date",
		"timestamptz",
		"uuid":
		return true
	default:
		return false
	}
}

// typeSupportsInc returns whether a mapped type supports increment (+) operations.
func typeSupportsInc(mappedType string) bool {
	switch mappedType {
	case "int8", sqliteTypeInt4, sqliteTypeInt2, "float8", "numeric":
		return true
	default:
		return false
	}
}

// typeSupportsAgg returns whether a mapped type supports numeric aggregation (sum, avg, etc.).
func typeSupportsAgg(mappedType string) bool {
	switch mappedType {
	case "int8", sqliteTypeInt4, sqliteTypeInt2, "float8", "numeric":
		return true
	default:
		return false
	}
}
