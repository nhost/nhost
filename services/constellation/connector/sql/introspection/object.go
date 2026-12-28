// Package introspection defines the data types produced by database
// introspection: schemas, tables, columns, constraints, and functions.
package introspection

import (
	"errors"
	"fmt"
)

// ErrInvalidEnumTable is the sentinel returned for any validation failure
// against the enum-table shape expected by the GraphQL schema generator.
// The wrapping fmt.Errorf carries the offending table identity and a
// specific reason.
var ErrInvalidEnumTable = errors.New("invalid enum table")

// EnumValue represents a single value in an enum table.
type EnumValue struct {
	// Value is the primary-key column value; this becomes the GraphQL enum
	// member name.
	Value string
	// Comment is the description text surfaced as the GraphQL enum value's
	// description (not a SQL `COMMENT ON` value).
	Comment string
}

// Objects represents the database structure with schemas, tables, columns, and functions.
// All three maps are required; construct with NewObjects to ensure they are initialised.
type Objects struct {
	// Schemas maps the schema name to its Schema value.
	Schemas map[string]*Schema
	// EnumValues maps "schema.table" to the list of enum values for that enum table.
	EnumValues map[string][]EnumValue
	// Functions maps "schema.function_name" to the function metadata.
	Functions map[string]*Function
	// ComputedFunctions maps a table identity then metadata field name to a
	// resolved PostgreSQL signature or field-local invalidity. It is not
	// part of the existing introspection JSON/golden contract or root functions.
	ComputedFunctions map[ComputedTable]map[string]ComputedFunctionLookup `json:"-"`
}

// ComputedTable identifies a computed field's owning table without ambiguity
// for quoted PostgreSQL identifiers containing periods.
type ComputedTable struct {
	Schema string
	Name   string
}

// NewObjects returns an Objects with all three required maps initialised to empty.
// Callers should use this constructor rather than a struct literal so that the
// lookup helpers (GetTable, GetEnumValues, GetFunction) can rely on non-nil maps.
func NewObjects() *Objects {
	return &Objects{
		Schemas:           map[string]*Schema{},
		EnumValues:        map[string][]EnumValue{},
		Functions:         map[string]*Function{},
		ComputedFunctions: nil,
	}
}

// GetTable returns the table with the given schema and name, or false if not found.
func (o *Objects) GetTable(schemaName, tableName string) (*Table, bool) {
	schema, ok := o.Schemas[schemaName]
	if !ok {
		return nil, false
	}

	table, ok := schema.Tables[tableName]
	if !ok {
		return nil, false
	}

	return table, true
}

// GetEnumValues returns the enum values for a given enum table.
func (o *Objects) GetEnumValues(schemaName, tableName string) ([]EnumValue, bool) {
	key := schemaName + "." + tableName
	values, ok := o.EnumValues[key]

	return values, ok
}

// GetFunction returns a function by schema and name.
func (o *Objects) GetFunction(schemaName, funcName string) (*Function, bool) {
	key := schemaName + "." + funcName
	fn, ok := o.Functions[key]

	return fn, ok
}

// GetComputedFunction returns the lookup result for a table-owned field.
func (o *Objects) GetComputedFunction(
	schemaName, tableName, fieldName string,
) (ComputedFunctionLookup, bool) {
	fields, ok := o.ComputedFunctions[ComputedTable{Schema: schemaName, Name: tableName}]
	if !ok {
		return ComputedFunctionLookup{Function: nil, Reason: ""}, false
	}

	result, ok := fields[fieldName]

	return result, ok
}

// Schema represents a database schema with its tables.
// The schema name is the key in Objects.Schemas.
type Schema struct {
	Tables map[string]*Table
}

// Column represents a single column in a database table.
type Column struct {
	// Name is the column identifier.
	Name string
	// Type is the database-native type name (e.g. "text", "int4", "_text").
	Type string
	// PhysicalSQLType is the PostgreSQL catalog's original, schema-qualified
	// and SQL-quoted pg_type identity, without the column typmod. Unlike Type
	// it does not unwrap domains or array element types. Empty on SQLite and
	// hand-built test objects.
	PhysicalSQLType string
	// RestoreSQLType is the typmod-bearing SQL type for a plain bpchar(n)
	// column. Restoring captured text to this same column re-pads its value;
	// cross-column FK replay must use PhysicalSQLType instead. Empty for all
	// other types and on SQLite.
	RestoreSQLType string
	// IsNullable is true if the column accepts NULL.
	IsNullable bool
	// IsGenerated is true for computed columns and GENERATED ALWAYS AS
	// IDENTITY columns. Both must be omitted from insert/update inputs
	// because the database rejects explicit non-DEFAULT values.
	IsGenerated bool
	// IsIdentity is true if the column auto-populates from a database-managed
	// source the insert payload cannot meaningfully precompute: PostgreSQL
	// GENERATED ALWAYS / BY DEFAULT AS IDENTITY (pg_attribute.attidentity != '')
	// and SQLite INTEGER PRIMARY KEY rowid aliases. The metadata for these
	// columns lives outside pg_attrdef / PRAGMA dflt_value, so Default stays
	// nil. IsGenerated is also true for ALWAYS identities, but false for
	// BY DEFAULT identities and rowid aliases, which accept explicit values.
	// IsIdentity lets the queries layer recognise all of them and force the
	// insert-check predicate to run after the INSERT (against the inserted row)
	// rather than against the payload.
	IsIdentity bool
	// IsArray is true if the column is a PostgreSQL array type (e.g. "_text").
	// SQLite columns always set this to false.
	IsArray bool
	// SupportsMinMax is true if the column type supports min/max aggregate
	// operators in the generated GraphQL schema.
	SupportsMinMax bool
	// SupportsInc is true if the column type supports the _inc update
	// operator (numeric columns).
	SupportsInc bool
	// SupportsAgg is true if the column type supports sum/avg/stddev/var
	// aggregate operators in the generated GraphQL schema.
	SupportsAgg bool
	// Default holds the column's default expression as raw SQL.
	// A nil pointer means "no default"; a non-nil pointer to the empty
	// string would mean an explicit empty default.
	Default *string
	// Comment is the SQL COMMENT ON COLUMN value, or nil if unset.
	Comment *string
}

// ForeignKey represents a foreign key relationship from a column to another table.
type ForeignKey struct {
	// Constraint identifies the constraint this column pair belongs to, so
	// the columns of a multi-column foreign key can be grouped back
	// together. Drivers must emit all column pairs for each constraint and
	// use a Constraint value only for entries belonging to that same
	// constraint. PostgreSQL reports the constraint name; SQLite reports
	// the PRAGMA foreign_key_list id.
	Constraint string
	// ColumnName is the column in the source table that holds the foreign
	// key.
	ColumnName string
	// ForeignSchema is the schema of the referenced table.
	// SQLite introspection leaves this as the empty string; consumers
	// treat "" as "same schema as the source table".
	ForeignSchema string
	// ForeignTable is the name of the referenced table.
	ForeignTable string
	// ForeignColumnName is the referenced column in ForeignTable.
	ForeignColumnName string
}

// UniqueConstraint represents a unique constraint or unique index exposed in the GraphQL schema.
type UniqueConstraint struct {
	// Name is the constraint or index identifier as reported by the database.
	Name string
	// Columns lists the covered columns in catalog key order, omitting expressions.
	Columns []string
	// NullsNotDistinct is true when NULL key values conflict with one another.
	NullsNotDistinct bool `json:",omitzero"`
	// SchemaOnly marks PostgreSQL indexes exposed for Hasura parity that cannot be
	// named as ON CONFLICT constraints and must not drive upsert conflict detection.
	SchemaOnly bool `json:",omitzero"`
}

// Table represents an introspected database table with its columns, keys, and constraints.
type Table struct {
	// Schema is the table's schema name.
	Schema string
	// Name is the table identifier.
	Name string
	// Comment is the SQL COMMENT ON TABLE value, or nil if unset.
	Comment *string
	// Columns are the table's columns in declaration order.
	Columns []Column
	// PrimaryKeys lists the column names that form the primary key,
	// in key order. Empty for tables without a primary key.
	PrimaryKeys []string
	// PrimaryKeyConstraintName is the PostgreSQL primary-key constraint
	// name, used to populate the ON CONFLICT constraint enum for
	// insert mutations. SQLite leaves this empty and consumers fall back
	// to "<table>_pkey".
	PrimaryKeyConstraintName string
	// ForeignKeys lists foreign-key relationships originating from
	// columns in this table.
	ForeignKeys []ForeignKey
	// UniqueConstraints lists unique constraints and indexes (excluding the
	// primary key) exposed for this table.
	UniqueConstraints []UniqueConstraint
	// IsView is true if the relation is a view rather than a base table.
	// Always false for SQL base tables.
	IsView bool
	// IsInsertable reports whether INSERTs are allowed against the
	// relation. Always true for base tables; for views it mirrors
	// PostgreSQL's information_schema.views.is_insertable_into.
	IsInsertable bool
	// IsUpdatable reports whether UPDATE and DELETE are allowed against
	// the relation. Always true for base tables; for views it mirrors
	// PostgreSQL's information_schema.views.is_updatable, which gates
	// both UPDATE and DELETE per the SQL standard.
	IsUpdatable bool
}

// maxEnumTableColumns is the upper bound for an enum table: the primary-key value
// column plus an optional description column.
const maxEnumTableColumns = 2

// EnumColumns validates that t is a valid enum table and returns its
// primary-key column name and its optional description column name
// (or "" if the table has no description column). The error messages
// document the constraints when validation fails.
func (t *Table) EnumColumns() (string, string, error) {
	if len(t.PrimaryKeys) != 1 {
		return "", "", fmt.Errorf(
			"%w %s.%s: must have exactly one primary key column, got %d",
			ErrInvalidEnumTable, t.Schema, t.Name, len(t.PrimaryKeys),
		)
	}

	if len(t.Columns) > maxEnumTableColumns {
		return "", "", fmt.Errorf(
			"%w %s.%s: must have at most %d columns (value + optional description), got %d",
			ErrInvalidEnumTable, t.Schema, t.Name, maxEnumTableColumns, len(t.Columns),
		)
	}

	valueCol := t.PrimaryKeys[0]

	var (
		descCol string
		pkFound bool
	)

	for _, col := range t.Columns {
		if col.Name == valueCol {
			pkFound = true
			continue
		}

		descCol = col.Name
	}

	if !pkFound {
		return "", "", fmt.Errorf(
			"%w %s.%s: primary key column %q is not in the column list",
			ErrInvalidEnumTable, t.Schema, t.Name, valueCol,
		)
	}

	return valueCol, descCol, nil
}

// LookupForwardFK returns the ForeignKey entries for fkColumns, in fkColumns
// order. A non-nil result contains exactly one entry per fkColumns element.
// A constraint whose column set is exactly fkColumns wins; when no constraint
// matches exactly, each column is paired with its first matching entry. It
// returns nil when any column has no matching foreign key.
func (t *Table) LookupForwardFK(fkColumns []string) []ForeignKey {
	if len(fkColumns) == 0 {
		return nil
	}

	if fks := t.exactForwardFK(fkColumns, nil); fks != nil {
		return fks
	}

	fks := make([]ForeignKey, 0, len(fkColumns))

	for _, col := range fkColumns {
		matched := false

		for _, fk := range t.ForeignKeys {
			if fk.ColumnName == col {
				fks = append(fks, fk)
				matched = true

				break
			}
		}

		if !matched {
			return nil
		}
	}

	return fks
}

// LookupExactForwardFKForTarget returns entries from one constraint whose
// columns are exactly fkColumns and whose referenced table matches foreignSchema
// and foreignTable. A non-nil result contains exactly one entry per fkColumns
// element, in fkColumns order. It returns nil when no such constraint exists,
// including when introspection provides no Constraint values. An empty
// ForeignSchema is treated as the source table's schema, matching SQLite
// introspection semantics.
func (t *Table) LookupExactForwardFKForTarget(
	fkColumns []string,
	foreignSchema string,
	foreignTable string,
) []ForeignKey {
	if len(fkColumns) == 0 {
		return nil
	}

	return t.exactForwardFK(fkColumns, func(fk ForeignKey) bool {
		schema := fk.ForeignSchema
		if schema == "" {
			schema = t.Schema
		}

		return schema == foreignSchema && fk.ForeignTable == foreignTable
	})
}

// exactForwardFK finds a single constraint whose columns are exactly
// fkColumns and whose entries all satisfy matchTarget when it is non-nil.
func (t *Table) exactForwardFK(
	fkColumns []string,
	matchTarget func(ForeignKey) bool,
) []ForeignKey {
	groups := make(map[string][]ForeignKey)
	constraints := make([]string, 0)

	for _, fk := range t.ForeignKeys {
		if fk.Constraint == "" {
			continue
		}

		if _, exists := groups[fk.Constraint]; !exists {
			constraints = append(constraints, fk.Constraint)
		}

		groups[fk.Constraint] = append(groups[fk.Constraint], fk)
	}

	for _, constraint := range constraints {
		fks := matchGroup(groups[constraint], fkColumns)
		if fks == nil {
			continue
		}

		matchesTarget := true
		for _, fk := range fks {
			if matchTarget != nil && !matchTarget(fk) {
				matchesTarget = false
				break
			}
		}

		if matchesTarget {
			return fks
		}
	}

	return nil
}

func matchGroup(group []ForeignKey, fkColumns []string) []ForeignKey {
	if len(group) != len(fkColumns) {
		return nil
	}

	fks := make([]ForeignKey, 0, len(fkColumns))
	used := make([]bool, len(group))

	for _, col := range fkColumns {
		matched := false

		for i, fk := range group {
			if used[i] || fk.ColumnName != col {
				continue
			}

			fks = append(fks, fk)
			used[i] = true
			matched = true

			break
		}

		if !matched {
			return nil
		}
	}

	return fks
}

// LookupForwardFKTarget resolves fkColumns through LookupForwardFK and returns
// the shared (ForeignSchema, ForeignTable) all listed columns reference. It
// returns empty strings when any column has no matching foreign key or when
// the listed columns disagree on the target — both indicate a
// metadata/introspection mismatch that callers treat as a misconfigured
// relationship.
func (t *Table) LookupForwardFKTarget(fkColumns []string) (string, string) {
	var (
		schema string
		name   string
	)

	for _, fk := range t.LookupForwardFK(fkColumns) {
		if schema == "" && name == "" {
			schema = fk.ForeignSchema
			name = fk.ForeignTable
		} else if fk.ForeignSchema != schema || fk.ForeignTable != name {
			return "", ""
		}
	}

	return schema, name
}
