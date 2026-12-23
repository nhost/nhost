# PostgreSQL Features

Constellation supports PostgreSQL as a database backend with a broad feature set inherited from the Hasura metadata model. This document maps each supported feature to the metadata that enables it, and notes which features are PostgreSQL-only versus shared with SQLite.

The PostgreSQL driver is wired in `connector/connector.go` based on `kind: postgres` in database metadata. Feature gates are expressed through the `Capabilities` struct (`connector/sql/graphql/schema/schema.go`) and the `Dialect` interface (`connector/sql/graphql/queries/dialect/dialect.go`).

## Database configuration

A database is declared in `databases/databases.yaml`:

```yaml
- name: default
  kind: postgres
  configuration:
    connection_info:
      database_url:
        from_env: HASURA_GRAPHQL_DATABASE_URL
  tables: '!include default/tables/tables.yaml'
  functions: '!include default/functions/functions.yaml'
```

- `kind: postgres` selects the PostgreSQL driver (pgx pool). The alternative is `kind: sqlite`. Any other value (`citus`, `mssql`, `bigquery`, …) fails at startup with `unsupported database kind`.
- `database_url` may be inlined or read from an environment variable via `from_env`. This is the only `connection_info` field Constellation reads.
- **Connection pooling is configured from the URL, not metadata.** Hasura's `pool_settings`, `isolation_level`, and `use_prepared_statements` blocks parse without error but are **ignored**. Tune the pool with connection-string parameters instead (pgx reads `?pool_max_conns=50&pool_max_conn_lifetime=1h&pool_max_conn_idle_time=30m`); Constellation also applies its own minimum floors. See [hasura-metadata-support.md](./hasura-metadata-support.md) for the full list of accepted-but-ignored fields.
- The driver installs a `constellation_throw_error(msg, code)` helper function at startup, used by permission post-checks.
- Multiple databases of either kind may coexist; `SchemaComposer` merges them into a single GraphQL schema per role.

## PostgreSQL capabilities

The Postgres dialect enables every capability flag (`connector/sql/graphql/queries/dialect/postgres.go`):

| Capability           | Postgres | SQLite | Effect on schema                                                                                          |
| -------------------- | -------- | ------ | --------------------------------------------------------------------------------------------------------- |
| `SupportsRegex`      | yes      | no     | Exposes `_regex`, `_iregex`, `_nregex`, `_niregex`, `_similar`, `_nsimilar` on text columns               |
| `SupportsJSONB`      | yes      | no     | Exposes JSONB comparison and mutation operators                                                           |
| `SupportsDistinctOn` | yes      | no     | Adds `distinct_on` argument on collection queries                                                         |
| `SupportsFunctions`  | yes      | no     | Exposes tracked SQL functions as queries/mutations/subscriptions                                          |
| `SupportsArrays`     | yes      | no     | Exposes array-typed columns and array comparison operators                                                |
| `SupportsLateral`    | yes      | no     | Generates `LEFT OUTER JOIN LATERAL` for nested relationships (SQLite falls back to correlated subqueries) |

When adding SQL generation, always go through the `Dialect` interface — never hardcode Postgres syntax. `JSONAggQuotedAlias(alias)` quotes the alias for use as a key name; `JSONAggRawExpr(expr)` takes a raw SQL expression.

## Tables

PostgreSQL introspection (`connector/sql/postgres/introspect.go`) reads columns,
primary keys, foreign keys, unique constraints, and standalone unique indexes
for tracked tables. Track a table in metadata to expose it in GraphQL.

### Table metadata

```yaml
table:
  name: user_security_keys
  schema: auth
configuration:
  custom_name: authUserSecurityKeys
  custom_root_fields:
    select: authUserSecurityKeys
    select_by_pk: authUserSecurityKey
    select_aggregate: authUserSecurityKeysAggregate
    insert: insertAuthUserSecurityKeys
    insert_one: insertAuthUserSecurityKey
    update: updateAuthUserSecurityKeys
    update_by_pk: updateAuthUserSecurityKey
    delete: deleteAuthUserSecurityKeys
    delete_by_pk: deleteAuthUserSecurityKey
  column_config:
    user_id:
      custom_name: userId
is_enum: false
```

- `table.schema` is required; PostgreSQL supports multiple schemas (SQLite does not).
- `configuration.custom_name` renames the GraphQL type.
- `configuration.custom_root_fields` renames each generated root field.
- `configuration.column_config.<col>.custom_name` renames a column in the GraphQL schema.
- `is_enum: true` marks an enum-mapping table (see below).

### Columns

Columns are introspected with the following metadata:

| Field            | Source                             | Notes                                                                                                                                                                                                                                                                                                                                     |
| ---------------- | ---------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `Name`           | `pg_attribute.attname`             | —                                                                                                                                                                                                                                                                                                                                         |
| `Type`           | `format_type(atttypid, atttypmod)` | Resolves domain types and aliases                                                                                                                                                                                                                                                                                                         |
| `IsNullable`     | `information_schema.columns`       | —                                                                                                                                                                                                                                                                                                                                         |
| `Default`        | `column_default`                   | Captures `nextval(...)` (sequences), `gen_random_uuid()`, `now()`, etc.                                                                                                                                                                                                                                                                   |
| `IsGenerated`    | `pg_attribute.attgenerated != '' OR attidentity = 'a'` | Computed columns and `GENERATED ALWAYS AS IDENTITY` columns; excluded from insert/update inputs                                                                                                                                                                                                                                                                                             |
| `IsIdentity`     | `pg_attribute.attidentity != ''`   | `GENERATED [ALWAYS\|BY DEFAULT] AS IDENTITY` columns. Both identity modes require post-INSERT permission checks against the engine-assigned value. `ALWAYS` also sets `IsGenerated`; `BY DEFAULT` remains writable. SQLite's `INTEGER PRIMARY KEY` rowid alias is the cross-dialect twin. |
| `IsArray`        | `pg_type.typcategory = 'A'`        | Postgres-only                                                                                                                                                                                                                                                                                                                             |
| `SupportsMinMax` | derived from type                  | Drives `min`/`max` aggregates                                                                                                                                                                                                                                                                                                             |
| `SupportsInc`    | derived from type                  | Drives `_inc` update operator                                                                                                                                                                                                                                                                                                             |
| `SupportsAgg`    | derived from type                  | Drives numeric aggregates                                                                                                                                                                                                                                                                                                                 |
| `Comment`        | `pg_description`                   | Surfaced as field description                                                                                                                                                                                                                                                                                                             |

`GENERATED ALWAYS AS IDENTITY` columns remain selectable, filterable, sortable,
aggregatable and usable as stream cursors, but are omitted from `_insert_input`,
`_set_input`, `_inc_input` and `_update_column` for every role, including admin.
This matches Hasura and avoids advertising writes PostgreSQL rejects.
`GENERATED BY DEFAULT AS IDENTITY` and serial columns still accept explicit
values, subject to column permissions.

Permitted inserts remain available even when there are no client-writable
fields. For example, a table containing only an ALWAYS identity accepts
`insert_<table>_one(object: {})` and `insert_<table>(objects: [{}, {}])`, using
database-generated values for each row. A role with `columns: []` can likewise
insert rows using session presets or database defaults. Preset columns remain
hidden, whether included in the column grant or not; neither preset overrides
nor explicit ALWAYS identity values are accepted.

These SQL-generated insert inputs introspect as `INPUT_OBJECT` with
`inputFields: []`: no identity or placeholder field is exposed. Constellation
allows this specific Hasura-compatible exception to GraphQL's non-empty input
rule during composition. Other empty inputs and invalid schemas still fail
validation. Empty objects work as literals, variables, bulk rows and nested
relationship data, subject to the existing table/role permission gates. Incoming
insert relationships to these inputs and the table's conflict types remain
available. Presets, foreign-key propagation and post-insert permission checks
still apply; a failed check rolls back the mutation. Database constraints still
apply too: `{}` cannot supply a missing required value with no preset or default.
This does not enable SQLite writes; see [SQLite source differences](sqlite.md).

`nhost schema dump` preserves these field-less input definitions in SDL, and
`nhost schema diff` can load and compare them, including customized type names.
The offline diff loader accepts empty input definitions because serialized SDL
has no SQL provenance marker; it still performs all other schema validation.
This does not broaden the service's SQL-generated-input-only exception above.

### Views and materialized views

Views and materialized views are introspected through the same `information_schema.columns` query used for tables — there is no special handling and no `is_view` flag. Track them in `tables.yaml` exactly like a table:

```yaml
table:
  name: active_users
  schema: public
configuration:
  custom_name: activeUsers
select_permissions:
  - role: user
    permission:
      columns: [id, name]
      filter: {}
```

Caveats:

- **No primary key, no foreign keys.** Views have neither, so `<view>_by_pk` is not generated and FK-based relationships cannot be auto-detected. Use `manual_configuration` to declare relationships against views.
- **Mutations are best-effort.** `insert_<view>`, `update_<view>`, `delete_<view>` are generated, but the SQL runs against the view at execution time — PostgreSQL will reject the mutation unless the view is auto-updatable or has `INSTEAD OF` triggers. Materialized views are not writable at all.
- **No upsert.** Regular views have no primary key, unique constraints, or unique indexes, so their insert fields omit `on_conflict`. Materialized views can have unique indexes but do not expose insert fields.
- **No write permissions.** Configure only `select_permissions` for matviews and non-updatable views; the other permission blocks will generate fields that fail at runtime.

### Enum tables

A table marked `is_enum: true` becomes a GraphQL enum. Enum values are loaded from the table data at introspection time (`introspectEnumValues` in `connector/sql/postgres/introspect.go`). The table must have one primary key column (the value) and may have one optional second column (the description). No other columns are allowed (`connector/sql/introspection/object.go`).

Native PostgreSQL `pg_enum` types are also supported as column types — values are read from `pg_enum` and emitted as GraphQL enum types.

## Relationships

Three relationship kinds are supported. All are declared on the parent table.

### Object relationships (many-to-one)

```yaml
object_relationships:
  - name: user
    using:
      foreign_key_constraint_on: user_id
```

Alternative forms:

```yaml
# Foreign key declared on the other table pointing back to this one
- name: profile
  using:
    foreign_key_constraint_on:
      column: user_id
      table: { name: profiles, schema: public }

# Manual mapping (no FK)
- name: organization
  using:
    manual_configuration:
      remote_table: { name: organizations, schema: public }
      column_mapping:
        org_id: id
```

> **Single-column and composite foreign keys use the same constraint-selection
> rule.** Use a column name or an array such as
> `foreign_key_constraint_on: [organization_id, user_id]` when the foreign key
> is on the parent table. When it is on the other table, use an object with
> `column` or `columns` plus `table`. For every form, Constellation first looks
> for one introspected constraint whose column set exactly matches the configured
> column or columns and preserves the configured order when pairing the join. If
> no exact constraint is available, it falls back to the first introspected
> foreign-key match for each configured column. Every column must resolve, and
> parent-table forms must resolve to one target table.

### Array relationships (one-to-many)

```yaml
array_relationships:
  - name: sessions
    using:
      foreign_key_constraint_on:
        column: user_id
        table: { name: sessions, schema: auth }
```

### Remote relationships

Cross-database and remote-schema relationships are resolved post-execution by `controller/resolver/` after the primary connector returns. Two targets: another database source, or a remote GraphQL schema.

```yaml
remote_relationships:
  - name: orders
    definition:
      to_source:
        source: warehouse
        table: { name: orders, schema: public }
        relationship_type: array # or "object"
        field_mapping:
          id: customer_id
```

```yaml
remote_relationships:
  - name: weather
    definition:
      to_remote_schema:
        remote_schema: weather_api
        lhs_fields: [city]
        remote_field:
          forecast:
            arguments:
              city: $city
```

## Permissions

Per-role permissions are declared per table. The admin role bypasses permissions and always sees the full schema.

```yaml
select_permissions:
  - role: user
    permission:
      columns: [id, name, email]
      filter:
        id: { _eq: X-Hasura-User-Id }
      allow_aggregations: true

insert_permissions:
  - role: user
    permission:
      columns: [name, email]
      check:
        id: { _eq: X-Hasura-User-Id }
      set:
        created_by: X-Hasura-User-Id

update_permissions:
  - role: user
    permission:
      columns: [name]
      filter:
        id: { _eq: X-Hasura-User-Id }
      check:
        id: { _eq: X-Hasura-User-Id }

delete_permissions:
  - role: user
    permission:
      filter:
        id: { _eq: X-Hasura-User-Id }
```

- `filter` is a pre-condition (applied as `WHERE`).
- `check` is a post-condition (applied to the row after the operation; enforced via `RETURNING` and `constellation_throw_error`).
- Session variables of the form `X-Hasura-*` are extracted from request headers or JWT Hasura claims by `controller/middleware/`.
- `_eq: X-Hasura-User-Id` substitutes the session variable as a parameterized SQL value.
- `set` (insert/update) writes column presets — including session variables — on every affected row.
- `query_root_fields` and `subscription_root_fields` control which of a table's generated root fields a role can use. Use Hasura operation names such as `select_by_pk`, even when the GraphQL field has a custom name. These lists do not restrict nested relationships or tracked functions that return the table. Control tracked function access with the function's own `permissions`; the table's select filter and column permissions still apply.
- **Not enforced:** a per-role `limit` on select permissions, plus `backend_only` and `validate_input`. These parse without error but have no effect. See [Hasura metadata support](./hasura-metadata-support.md).

### Computed fields on tracked tables

PostgreSQL sources serve table-owned `computed_fields` backed by `STABLE` or `IMMUTABLE` functions that take the table row (and optionally the session) as an argument. SQLite sources ignore them.

- **Scalar returns** (non-array base types) need an explicit per-role grant in the select permission's `computed_fields`. A granted field can be selected wherever the table's rows appear, including relationships, mutation `returning` and subscriptions, and takes the function's remaining arguments through `args`. Fields without user arguments can also be used in `where` and `order_by`. Eligible types appear in aggregate `min`/`max`, and numeric types in the other aggregates.
- **Table returns** (`SETOF` a tracked table, or a single tracked-table row) are visible to any role that can select from the returned table. That table's row filter and column permissions apply, along with `args`, `where`, `order_by`, `distinct_on`, `limit` and `offset`. Do not list them in `computed_fields`: an explicit grant invalidates the select permission. Fields without user arguments can also be used in `where` (matching rows where any returned row satisfies the condition) and as a `<field>_aggregate` sort key.
- **Permission rules** can reference computed fields without user arguments in select/update/delete filters and insert/update checks, even when the role cannot select the field.
- **`SETOF` scalar returns** are limited to `text`, `numeric`, `int4`, `float8`, `bool`, `date`, `uuid`, `jsonb` and `public.citext`. A row with no values returns `null`, and a row with several values fails the request (a mutation is rolled back). Filtering on such a field always fails, sorting by it can drop or repeat rows, and selecting it in an aggregate makes `count`, the other aggregates and `nodes` use one row per returned value.
- **Custom argument types** (domain, enum, composite, range, multirange and array) are passed as strings in PostgreSQL literal syntax, for example `"{happy}"` for an enum array.
- **Optional variables in `args`** follow input-presence rules: omitting a variable omits the parameter, allowing its SQL default to apply. A missing required SQL parameter is rejected. Explicit `null` is still passed as SQL NULL rather than activating a default.

Invalid definitions, grants and permission references are dropped rather than served; see [inconsistencies](./inconsistencies.md). Remote-relationship join keys are covered in the [metadata support matrix](./hasura-metadata-support.md), and Hasura differences in [`KNOWN_DIFFERENCES.md`](../../KNOWN_DIFFERENCES.md#computed-fields).

## Queries

Each tracked table produces three root query fields (names overridable via `custom_root_fields`):

- `<table>` — collection query with `where`, `order_by`, `limit`, `offset`, `distinct_on`.
- `<table>_by_pk` — single-row lookup by primary key.
- `<table>_aggregate` — aggregates over the same filter set.

### Variables and optional inputs

Variables can supply complete input objects/lists or appear inside them, including
comparison objects, `_in`/`_nin` elements, JSONB objects and paths, ordering
objects/directions, and `distinct_on` columns. Values remain SQL parameters;
ordering directions and column names still pass their enum/column validation.

Outside mutation selectors, an omitted nullable variable omits the argument or
input-object field that references it. GraphQL input defaults and SQL
column/function defaults can then apply. In a nullable list position it
contributes `null` without shifting later elements. Explicit `null` stays present instead of activating a default; for
nullable `limit` and `offset` it means no modifier. Missing required variables
and null at non-null positions are rejected before SQL execution.

**Mutation selector safety:** An omitted variable must not remove a restriction
from a mutation's `where` input. With `where: {id: {_eq: $id}}` and `$id: String`
(no default), omitting `$id` rejects the whole request with a `validation-failed`
error before any mutation executes. This includes nested `_or`/`_and` filters,
whole comparison objects, relationship filters, `update_<table>_many[].where`
and `on_conflict.where`, including nested inserts. Input and variable defaults
still apply. Optional inputs outside these selectors, such as `_set` columns,
insert columns, ordering, pagination and computed `args`, retain omission
semantics. Read filters, including mutation `returning` selections, do too.

Explicit `null` is different: `_eq: null` still binds SQL `NULL` and matches no
rows. Intentional empty filters (`where: {}` or `where: {id: {}}`) remain valid
and can affect every row the role's permissions allow. Permission filters always
apply. Declare required selectors as non-null without a default (`$id: String!`)
to make the requirement explicit to clients. See
[filter input differences](../../KNOWN_DIFFERENCES.md#filter-input-variables)
for the remaining differences from Hasura's default null handling.

### Filter operators

Boolean expression operators per column type (`connector/sql/graphql/schema/inputs.go`):

| Operator group        | Operators                                                                           | Availability                             |
| --------------------- | ----------------------------------------------------------------------------------- | ---------------------------------------- |
| Equality / comparison | `_eq`, `_neq`, `_in`, `_nin`, `_is_null`, `_gt`, `_gte`, `_lt`, `_lte`              | All columns                              |
| Text patterns         | `_like`, `_nlike`, `_ilike`, `_nilike`                                              | Text columns                             |
| Regex (Postgres)      | `_regex`, `_iregex`, `_nregex`, `_niregex`, `_similar`, `_nsimilar`                 | Text columns, gated by `SupportsRegex`   |
| JSONB (Postgres)      | `_contains`, `_contained_in`, `_has_key`, `_has_keys_all`, `_has_keys_any`, `_cast` | JSONB columns, gated by `SupportsJSONB`  |
| Array (Postgres)      | `_contains`, `_contained_in`                                                        | Array columns, gated by `SupportsArrays` |

The `_cast` operator wraps a nested boolean expression on the casted scalar type (e.g., `{ data: { _cast: { String: { _ilike: "%foo%" } } } }`).

For PostGIS `geometry` and `geography` columns, `_eq`, `_neq`, `_in` and `_nin` use the PostGIS `=` semantics. On `geometry` this compares bounding boxes rather than exact geometry equality; use `_st_equals` when you need exact topological equality for geometry values. Spatial `_neq` is emitted as `NOT (<target> = <value>)` and `_nin` as `NOT (<target> = ANY(<values>))` for compatibility with PostGIS versions whose `<>`/`!=` geometry operator cannot be resolved and to avoid implicit geography-to-`bytea` inequality. This applies to columns, spatial `_cast` targets and computed fields. Empty `_in` lists match no rows and empty `_nin` lists match all rows, including rows whose target is SQL `NULL`; a SQL `NULL` target matches neither operator with a non-empty list.

### `distinct_on`

Postgres-only argument that lists columns for `SELECT DISTINCT ON (...)`. Gated by `SupportsDistinctOn`.

## Mutations

Each tracked table produces (names overridable):

- `insert_<table>` — bulk insert, returns `{ affected_rows, returning }`.
- `insert_<table>_one` — single insert, returns the row.
- `update_<table>` — bulk update with `where`.
- `update_<table>_by_pk` — single update by primary key.
- `update_<table>_many` — sequential per-row updates with individual filters.
- `delete_<table>` — bulk delete with `where`.
- `delete_<table>_by_pk` — single delete by primary key.

### Update operators

| Operator          | Applies to      | Notes                                                    |
| ----------------- | --------------- | -------------------------------------------------------- |
| `_set`            | any column      | Always available                                         |
| `_inc`            | numeric columns | Generated when at least one column reports `SupportsInc` |
| `_append`         | JSONB columns   | Postgres-only; `\|\|` append                             |
| `_prepend`        | JSONB columns   | Postgres-only; `\|\|` prepend                            |
| `_delete_key`     | JSONB columns   | Postgres-only; `- text`                                  |
| `_delete_elem`    | JSONB columns   | Postgres-only; `- int`                                   |
| `_delete_at_path` | JSONB columns   | Postgres-only; `#- text[]`                               |

JSONB mutation operators are produced only when the table has at least one JSONB column.

### Upsert (`on_conflict`)

The GraphQL schema exposes `on_conflict` on insert fields for tables with a
primary key, a unique constraint, or a standalone unique index.

```graphql
insert_users(
  objects: [{ id: "...", name: "..." }],
  on_conflict: {
    constraint: users_pkey,
    update_columns: [name],
    where: { name: { _neq: "" } }
  }
)
```

- `constraint` takes a value from the `<table>_constraint` enum.
- `update_columns: []` becomes `ON CONFLICT ... DO NOTHING`.
- `where` is optional and scopes the `DO UPDATE`.

For Hasura compatibility, the enum lists standalone unique indexes, including
partial and expression indexes. PostgreSQL rejects those index names with a
`constraint does not exist` error because Constellation uses
`ON CONFLICT ON CONSTRAINT`. For a named upsert target, use a non-deferrable
primary key or `UNIQUE` constraint.

Generated SQL: `ON CONFLICT ON CONSTRAINT "<name>" DO UPDATE SET col = EXCLUDED.col [WHERE ...]`. Implementation: `connector/sql/graphql/queries/mutation_insert_on_conflict.go`.

For a non-admin role, the permission check applied to each row depends on the
branch that row took, matching Hasura: a freshly inserted row must satisfy the
role's INSERT `check`, while a row that took the `DO UPDATE` branch is governed
by the role's UPDATE `filter` and UPDATE `check` instead — the INSERT check is
not applied to it. PostgreSQL classifies each `RETURNING` row exactly using the
internal `xmax` marker, so the selection is per-row even when the conflict key
is database-generated or supplied by a default. See
`connector/sql/graphql/queries/mutation_insert_check_ctes.go` (the post-mutation
check path used by PostgreSQL upserts with an INSERT check). SQLite sources do
not have executable write-mutation support yet — insert, upsert, update, and
delete all fail at runtime because the data-modifying-CTE shape they share is a
PostgreSQL extension SQLite rejects; see
[SQLite source differences](sqlite.md) for the full list and root cause.

## Subscriptions

Subscriptions are polling-based for both Postgres and SQLite (no LISTEN/NOTIFY). The handler (`connector/sql/subscription/`) groups subscriptions with identical query shapes into cohorts of up to 100 and executes one multiplexed query per cohort per poll interval. Change detection uses xxhash on each subscriber's result; updates are pushed only when the hash changes.

Per-table subscription fields mirror the queries:

- `<table>` — collection subscription.
- `<table>_by_pk` — single-row subscription.
- `<table>_aggregate` — aggregate subscription.
- `<table>_stream` — cursor-based streaming subscription (PostgreSQL); emits incremental batches ordered by a cursor column.

Multiplexed queries use `UNNEST($1::text[], $2::json[])` to bind per-subscriber variables — this requires Postgres (the SQLite handler uses a different multiplexing scheme).

## Aggregates

`<table>_aggregate` returns:

```graphql
{
  aggregate {
    count(columns: [...], distinct: true)
    min { ... }       # comparable columns
    max { ... }       # comparable columns
    avg { ... }       # numeric columns
    sum { ... }
    stddev { ... }
    stddev_pop { ... }
    stddev_samp { ... }
    var_pop { ... }
    var_samp { ... }
    variance { ... }
  }
  nodes { ... }
}
```

Numeric aggregates are emitted only when the table has at least one numeric column.

Array relationships also support aggregate filtering through `<rel>_aggregate` boolean expressions:

```graphql
where: {
  posts_aggregate: {
    count: { predicate: { _gt: 5 }, filter: { published: { _eq: true } } }
  }
}
```

When boolean columns are present, the aggregate bool expression also exposes `bool_and` and `bool_or` over those columns.

## Functions

Tracked PostgreSQL functions are introspected from `pg_proc` (`connector/sql/postgres/introspect_functions.go`). Functions must return a table type or `SETOF` a composite type to be tracked.

### Function metadata

```yaml
function:
  name: search_articles
  schema: public
configuration:
  custom_name: searchArticles
  custom_root_fields:
    function: searchArticles
    function_aggregate: searchArticlesAggregate
  session_argument: hasura_session
  exposed_as: query # or "mutation"
permissions:
  - role: user
```

- `session_argument`: name of a function argument that receives session variables as JSON. The argument is hidden from the GraphQL schema and injected automatically.
- `exposed_as`: defaults to `query` for `IMMUTABLE`/`STABLE` functions and `mutation` for `VOLATILE`. Override here.
- `permissions`: list of roles allowed to call the function.

### Generated GraphQL fields

For a function returning a table type:

- `<function>` — collection query/subscription/mutation (depending on `exposed_as`).
- `<function>_aggregate` — aggregate over the result set.
- `<function>_by_pk` — when the returned type has a primary key (composite-type return).

Function arguments become fields of the `args` input. Arguments with SQL defaults are optional. The `session_argument` is omitted from the public schema.

#### Function argument scalar names

Use the scalar name in the function's `args` input type when you declare a variable. For example, a required `text[]` argument takes `$labels: _text!`, not `$labels: [String!]!`. The array is a single scalar even when you pass a list such as `["a", "b"]`.

Constellation keeps existing mappings to valid GraphQL scalar names. For example, `real` stays `real` and `char(3)` maps to `String`. If the resulting scalar name is not a valid GraphQL name, Constellation applies these rules:

| PostgreSQL type | GraphQL scalar | Rule |
| --- | --- | --- |
| `timestamp with time zone`, `double precision` | `timestamptz`, `float8` | Use the PostgreSQL catalog name. |
| `"UserRole"` | `UserRole` | Remove the surrounding quotes. |
| `text[]`, `uuid[]`, `integer[]` | `_text`, `_uuid`, `_int4` | Prefix the element's catalog name with `_`. |
| `"my-int"`, `stätus`, `__p` | `pg_my_int`, `pg_st_tus`, `pg___p` | If the result is still invalid or starts with `__`, add `pg_` and replace each character outside `[A-Za-z0-9_]` with `_`. |

Different SQL types can share a scalar. For example, `"my-int"` and `"my int"` both become `pg_my_int`. Each function still accepts the values of its own SQL type. If a scalar already has the resulting name, it keeps its declaration and description.

The same rules apply to invalid scalar names on columns and computed field arguments. They do not fix invalid `*_comparison_exp` input names for columns with unusual type names. Those names can still cause code generation to fail.

#### Name clashes and unavailable sources

Constellation chooses one replacement per SQL spelling across all roles, databases, and remote schemas. If a non-scalar type, a built-in scalar, or an operation root takes the name, Constellation adds `pg_` until the name is free. For example, a table named `_text` makes `text[]` become `pg__text` even for roles that cannot see the table.

If a table or enum uses the **original** spelling, such as `double precision`, Constellation leaves that spelling alone in that role.

Names can change when a conflicting type appears or disappears. An outage alone does not change the schema. If Constellation rebuilds it while the source of the `_text` table is unreachable, the scalar can revert to `_text`. It becomes `pg__text` again on a rebuild with the source available. Queries that declare the wrong name fail, but inline values still work.

To avoid the clash, rename the table or enum type on every source that defines it. If several databases define the table, including the remote's own, use the same new name in each:

- **Database:** set `configuration.custom_name` on the table or enum table. This renames all of that table's generated types and its default root fields. To keep the root field names, set them in `configuration.custom_root_fields`.
- **Remote schema:** set a type prefix such as `other_` in `definition.customization.type_names.prefix`. See [remote schemas](./hasura-metadata-support.md#remote-schemas). The prefix renames every type from that remote, including custom scalars.

Update clients that reference any renamed types.

**Do not use a database type prefix to avoid a name clash.** `customization.type_names.prefix` on a database keeps the names of `*_comparison_exp` inputs but renames other types that those inputs use. If another source that the role can see also has `jsonb`, `geometry`, or `geography` columns, or an enum table with the same GraphQL name, the inputs conflict and the role loses its entire schema.

If the remote hides the clashing table from the role, renaming types on the consumer does not help. Set a prefix on the remote schema, or map its `<function>_args` input as described below.

**Check relationships before adding a remote type prefix.** Database relationships that target renamed remote objects disappear without an inconsistency. For relationships from the remote to a database, update `remote_relationships[].type_name` to the prefixed name or those fields disappear too.

To keep relationships into the remote, use `definition.customization.type_names.mapping` instead of a prefix. If only the remote scalar clashes, map just that name, for example `_text: shared__text`. If both sides also define the same `<function>_args` input for that argument, map the remote input too, for example `search_args: shared_search_args`. Otherwise the two inputs disagree on the argument type, even if the root fields have different names.

#### Shared computed fields

This conflict is not a name clash, and the workarounds for a single type or scalar do not resolve it. It can occur when Constellation imports another Constellation as a remote schema and a role sees the same computed field on the same table on both sides. If an argument needs a replacement name, such as `pg_my_int` for `"my-int"`, upgrading the remote makes the two table definitions differ, even if the consumer is already upgraded. The role then loses its entire schema.

Choose the workaround by whether database relationships target the remote:

- **No database relationships target it:** set a type prefix on the remote schema, as described for [name clashes](#name-clashes-and-unavailable-sources). Update `remote_relationships[].type_name` for relationships from the remote to a database.
- **Database relationships target it:** set `customization.type_names.prefix` on the local database, for example `local_`. In the same metadata change, map the comparison inputs that a database prefix leaves alone.

Without that mapping, a database prefix can cost the role its schema as soon as the metadata loads. Set the mapping on the remote schema:

```yaml
definition:
  customization:
    type_names:
      mapping:
        jsonb_comparison_exp: shared_jsonb_comparison_exp
        # Map both spatial inputs, even if you use only one of them.
        geometry_comparison_exp: shared_geometry_comparison_exp
        geography_comparison_exp: shared_geography_comparison_exp
        # Repeat for each enum table that both sides define, using its GraphQL name, here `roles`.
        roles_enum_comparison_exp: shared_roles_enum_comparison_exp
```

Constellation ignores entries for types that the remote does not have. If the consumer has other sources, treat them as follows:

- **Databases:** set the same prefix.
- **Remote schemas without a type prefix or suffix:** add the same mapping.
- **Remote schemas with a type prefix or suffix:** do not add the mapping, because it makes their inputs conflict again. Also choose mapped names that these schemas do not use. For example, `other_jsonb_comparison_exp` conflicts with a remote schema that has the `other_` prefix.

Update clients that reference any renamed types.

#### Upgrading to these scalar names

No database migration is required. Upgrade every replica before releasing clients that declare the replacement names. Rolling back breaks queries that use those names.

If one Constellation imports another as a remote schema, the importing instance is the **consumer**. To roll back, downgrade the remote before the consumer. To upgrade:

1. **Upgrade the consumer first.** An older consumer can lose a role's schema if the remote changes the argument type name of a function they both track.
2. **Check for name clashes.** Look for a table or enum with the same name as a replacement scalar, such as `_text`. Check every database and other remote schema on the consumer, plus any types the remote hides from the consumer's role. If the consumer can see the remote's `_text` table, both instances use `pg__text` for `text[]`, even if the consumer also tracks a `_text` table. You do not need to rename it.
3. **Check for shared computed fields.** Look for a computed field that a role sees on the same table on both sides, with an argument that needs a replacement name.
4. **Resolve conflicts before upgrading the remote.** [Name clashes](#name-clashes-and-unavailable-sources) and [shared computed fields](#shared-computed-fields) need different workarounds. If you miss a conflict, the consumer can lose the role's entire schema the next time it rebuilds after the remote upgrade.
5. **Upgrade the remote, then restart the consumer.** The consumer reads the remote schema only when it builds its own. Check the consumer's logs for [inconsistencies](./inconsistencies.md) and verify the relationship fields and scalar names before clients use them. With the `other_` prefix, for example, the remote scalar `_text` becomes `other__text`.

## Remote schemas

See [`remote-schema.md`](./remote-schema.md). Remote schemas are configured per role with an SDL document, and `@preset(value: "...")` directives inject session variables or literals into hidden arguments.

## Feature support matrix

| Feature                                                                  | Postgres                                                                 | SQLite                                                                                                         |
| ------------------------------------------------------------------------ | ------------------------------------------------------------------------ | -------------------------------------------------------------------------------------------------------------- |
| Multiple schemas per database                                            | yes                                                                      | no (single schema)                                                                                             |
| `distinct_on`                                                            | yes                                                                      | no                                                                                                             |
| Regex operators                                                          | yes                                                                      | no                                                                                                             |
| JSONB comparison operators                                               | yes                                                                      | no                                                                                                             |
| JSONB mutation operators (`_append`, etc.)                               | yes                                                                      | no                                                                                                             |
| Array columns and `_contains` / `_contained_in`                          | yes                                                                      | no                                                                                                             |
| `ILIKE`                                                                  | yes                                                                      | yes (ASCII case-folding via `LOWER(...) LIKE LOWER(...)`)                                                      |
| Generated columns                                                        | yes                                                                      | no                                                                                                             |
| Identity columns                                                         | yes (`GENERATED AS IDENTITY`)                                            | yes (`INTEGER PRIMARY KEY` rowid alias)                                                                        |
| `gen_random_uuid()` / sequence defaults                                  | yes                                                                      | partial                                                                                                        |
| `pg_enum` types                                                          | yes                                                                      | no                                                                                                             |
| Views (read)                                                             | yes (track as table)                                                     | yes (track as table)                                                                                           |
| Views (write)                                                            | only auto-updatable / `INSTEAD OF`                                       | no — generated for `INSTEAD OF`-trigger views but fail at runtime (see [SQLite source differences](sqlite.md)) |
| Materialized views (read)                                                | yes (track as table)                                                     | n/a (SQLite has no matviews)                                                                                   |
| Tracked SQL functions                                                    | yes                                                                      | no                                                                                                             |
| Function volatility (IMMUTABLE / STABLE / VOLATILE)                      | yes                                                                      | n/a                                                                                                            |
| `LATERAL` joins for nested relations                                     | yes                                                                      | correlated subqueries                                                                                          |
| Write mutations (`insert` / `update` / `delete`, all variants)           | yes                                                                      | no — fields generated but fail at runtime (see [SQLite source differences](sqlite.md))                         |
| `ON CONFLICT` upserts                                                    | yes                                                                      | no                                                                                                             |
| `RETURNING`                                                              | yes                                                                      | no                                                                                                             |
| Data-modifying CTEs (`WITH ... AS (INSERT/UPDATE/DELETE ... RETURNING)`) | yes                                                                      | no                                                                                                             |
| Stream subscriptions                                                     | yes                                                                      | yes                                                                                                            |
| Aggregates                                                               | yes (`count`, `min`, `max`, `avg`, `sum`, `stddev*`, `var*`, `variance`) | partial (`count`, `min`, `max`, `avg`, `sum`; no `stddev*` / `var*` / `variance`)                              |
| Object / array / remote relationships                                    | yes                                                                      | yes                                                                                                            |
| Per-role permissions with session variables                              | yes                                                                      | yes                                                                                                            |
| Enum-mapping tables (`is_enum`)                                          | yes                                                                      | yes                                                                                                            |

## Implementation pointers

| Topic                    | File                                                                       |
| ------------------------ | -------------------------------------------------------------------------- |
| Capability gates         | `connector/sql/graphql/schema/schema.go`                                   |
| Postgres dialect         | `connector/sql/graphql/queries/dialect/postgres.go`                        |
| Postgres driver          | `connector/sql/postgres/postgres.go`                                       |
| Schema introspection     | `connector/sql/postgres/introspect.go`                                     |
| Function introspection   | `connector/sql/postgres/introspect_functions.go`                           |
| Comparison operators     | `connector/sql/graphql/schema/inputs.go`                                   |
| Update operators         | `connector/sql/graphql/schema/update.go`                                   |
| JSONB mutation operators | `connector/sql/graphql/schema/mutation.go`                                 |
| `ON CONFLICT` codegen    | `connector/sql/graphql/queries/mutation_insert_on_conflict.go`             |
| Aggregates               | `connector/sql/graphql/schema/aggregate.go`                                |
| Subscription cohorts     | `connector/sql/subscription/`                                              |
| Metadata types           | `metadata/` (`database.go`, `table.go`, `function.go`, `remote_schema.go`) |
