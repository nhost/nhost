# Project Overview

**Important**: Always load the root `CLAUDE.md` at the repository root for general monorepo conventions before working on this project.

**Design rules**: Repo-wide Go rules live in `.claude/docs/go-design-rules.md` — load that first. Constellation-specific invariants (Dialect, Capabilities, parameterised SQL through `dialect.Placeholder`, `controllerState`/`buildState`, golden-file regeneration with the JSON v2 ordering caveat) are documented in the "Key Architectural Concepts" and "Development Environment" sections below.

Constellation is a GraphQL backend server for Nhost that replaces Hasura. It introspects databases, generates role-based GraphQL schemas with permissions, and executes queries, mutations, and subscriptions. Supports PostgreSQL and SQLite as database backends, plus remote GraphQL schemas.

The Go module lives at the repo root (`github.com/nhost/nhost`) with a single shared `vendor/` directory — do not add per-project `go.mod` or `vendor/` here.

## Structure

- `build/` - Docker Compose and dev environment configs
- `cmd/` - CLI commands: `serve` (main server), `metadata` (metadata utilities). The `schema` (SDL dump/diff) subcommand lives in the Nhost CLI (`cli/cmd/schema/`)
- `connector/` - Data source abstraction layer. `connector.Connector` interface for executing operations and exposing role-specific schemas. Subpackages:
  - `composer/` - `Composer` merges per-role schemas from multiple `SchemaProvider`s into one composed schema graph and a routing map (field/type -> owning connector)
  - `customization/` - Applies metadata customizations (root-field rename, type-name prefix/suffix) to schemas and operations
  - `groupedaggregate/` - Shared dispatcher and SQL helpers for grouped aggregate queries (`*_aggregate { group_by }`)
  - `memconnector/` - In-memory connector for fixed query/value mappings (used by tests and as a thin building block)
  - `relationships/` - Cross-connector relationship metadata: parses, validates, and applies remote relationships at the connector layer
  - `remoteschema/` - Remote GraphQL schema connector. Introspects remote endpoints, applies permissions, forwards operations
  - `schemamerge/` - Helpers to merge schemas (types, fields, directives) while detecting conflicts
  - `sql/` - Shared SQL connector. `Driver` interface abstracts database-specific operations (introspect, execute, dialect). Subpackages:
    - `graphql/queries/` - SQL query builders. Translates GraphQL operations into parameterized SQL. `dialect.Dialect` interface abstracts PostgreSQL vs SQLite syntax. Largest package (~75 files). Golden file tests in `testdata/`
    - `graphql/schema/` - GraphQL schema generation from introspected objects. `Capabilities` struct gates features by database type. Golden file tests in `testdata/`
    - `postgres/` - PostgreSQL driver (pgx pool)
    - `sqlite/` - SQLite driver (go-sqlite3, requires CGO). WAL mode, foreign keys enforced
    - `introspection/` - Database introspection types (`Objects`, `Function`)
    - `subscription/` - Subscription polling with multiplexed queries and cohort management
- `controller/` - HTTP request handling and GraphQL execution orchestration. Parses requests, selects role-specific schemas, plans queries across connectors, resolves remote relationships. Subpackages:
  - `introspection/` - GraphQL `__schema` / `__type` introspection responses for the composed schema
  - `middleware/` - Session extraction from HTTP requests. Three-tier auth: admin secret -> JWT -> public role fallback. `X-Hasura-*` headers become session variables
  - `planner/` - Analyzes GraphQL operations to detect remote relationships, determines phantom fields (join columns) to inject, transforms ASTs per connector (stripping relationship fields, filtering fragments)
  - `relationships/` - Controller-side helpers for resolving relationship configuration against the composed schema
  - `resolver/` - Executes cross-connector relationship queries after primary execution and stitches results back. Two strategies: `DatabaseResolver` (WHERE IN batching) and `SchemaResolver` (aliased field batching)
  - `websocket/` - `graphql-transport-ws` protocol handler. Pure protocol layer (read/write pumps, message routing, ping/pong). Business logic delegated to `MessageHandler` interface
- `graph/` - Intermediate GraphQL schema representation (`Schema`, `ObjectType`, `Field`, etc.) with `ToAST()` conversion to gqlparser types
- `metadata/` - Configuration parsing. Reads Hasura-compatible YAML or TOML metadata defining databases, tables, permissions, relationships, remote schemas, and functions. `metadata/source/` holds the `FileMetadataSource` (one-time file load) and `DatabaseMetadataSource` (polls `hdb_catalog`) implementations of `MetadataSource`. Computed-field lists are decoded per entry, keeping each malformed entry's raw value and decode error for reconciliation. Never capture nested inline YAML with `yaml.RawMessage`: goccy/go-yaml can corrupt `\\x`/`\\u`/`\\U` escapes and reject merge-key overrides.
- `subscription/` - Subscription handler interface and types (`Request`, `Update`, `Handler`)
- `integration/` - Integration tests against real PostgreSQL and Nhost environments
- `internal/` - Internal utilities:
  - `jwt/` - JWT validation (HMAC/RSA, static keys, JWKS URLs). Multiple secrets with fallthrough. Extracts Hasura claims and builds session variables
  - `jsonpath/` - Dot-separated JSON path navigation with array flattening. Used by planner/resolver for phantom field injection and result manipulation
  - `requestcontext/` - Request context values for client HTTP headers and the resolved SQL mutation session
  - `selectroots/` - Operation names for select root allowlists, shared by metadata parsing, SQL reconciliation, and schema generation
  - `lib/lru/` - Thread-safe generic LRU cache (used by controller query cache)
  - `github.com/nhost/nhost/internal/lib/oapi/middleware` (repo-root shared package, not under constellation's `internal/`) - Gin middleware for CORS, request logging (slog), and B3 distributed tracing
  - `github.com/nhost/nhost/internal/lib/syncmap` - typed generic map safe for concurrent use
  - `lib/testdb/` - Spins up a PostgreSQL test database (per-test schemas) for connector and integration tests
  - `lib/testhelpers/` - Golden file testing helpers (JSON and GraphQL schema comparison)
- `docs/developers/` - Architecture, query execution pipeline, customization, remote relationships, remote schemas, subscriptions, computed fields
- `docs/user/` - User-facing documentation: Hasura metadata support matrix, PostgreSQL features, remote schema configuration

## Development Environment

Enter the Nix dev shell for all required tooling:

```bash
nix develop
```

This provides: Go, PostgreSQL client, SQLite, Hasura CLI, Nhost CLI, mockgen, bun, skopeo.

**Important**: CGO must be enabled for SQLite support (`CGO_ENABLED=1`). The Nix shell handles this.

### Build

```bash
make build                    # Nix build -> ./result/bin/constellation
make build-docker-image       # Docker container for native arch
```

Nix builds only see tracked or intent-to-add files: run `git add -N <new paths>`
before a Nix build or `make check` that needs new sources or fixtures.

### Dev Environments

```bash
make dev-env-up               # Docker Compose (PostgreSQL)
make dev-env-down             # Stop and clean up

make dev-env-integration-up   # Full Nhost environment for integration tests
make dev-env-integration-down # Stop integration environment
```

### Running Locally

```bash
make run                      # Run Docker container with integration database
```

Or directly:

```bash
./result/bin/constellation serve \
  --metadata-path /path/to/metadata/ \
  --nhost-graphql-database-url postgres://... \
  --enable-playground
```

### Testing

```bash
# Unit tests (most packages)
go test ./connector/...
go test ./controller/...
go test ./metadata/...

# Tests requiring CGO (SQLite)
CGO_ENABLED=1 go test ./connector/sql/sqlite/...

# Integration tests (requires dev-env-integration-up)
go test ./integration/...

# Update golden files
go test ./connector/sql/graphql/queries/... -update
go test ./connector/sql/graphql/schema/... -update
```

Golden file tests live in `testdata/` directories. Update them with the `-update` flag when making intentional changes to generated SQL or schemas.

Black-box controller tests covering SQL roots should use `HandlerPost` (for example,
`newTestRouter`) and decode the HTTP response body. A successful `Resolve` may keep
its data only in the private `rawResponse` fast path; `GraphQLResponse.Data` can be
nil, and directly marshaling that struct does not expose the raw data.

Query-operation JSON goldens must call the queries test harness's `normalize(ops)`
before comparison: numeric SQL parameters decode from JSON as `float64`, even
when the builder originally supplied an integer.
Schema-validated SQL tests must declare the generated scalar names: PostgreSQL
`float4`/`float8` columns use `float4`/`float8`, not GraphQL `Float`.
For an object-typed ordering variable, use `order_by:[$o]`: GraphQL does not
allow a variable declared as `table_order_by` at a `[table_order_by!]` position.
Singleton-list coercion instead applies to an object JSON value supplied for
a variable declared with the list type.
Resolver execution tests must coerce variables against the original validated
operation before calling `ResolvePlanned`. Generated SQL target operations omit
that operation's variable definitions, so required-variable null rejection belongs
to `validator.VariableValues` and the controller request boundary; the SQL ordering
parser sees nullable direction fields and must accept null there. Raw-parser
negative tests should cover invalid enum values and unresolved references instead.
Aggregate ordering has separate relationship and computed-table walkers: nullable
`count`, aggregate-function objects, and per-column directions each mean no sort
term. Test those children inside non-null wrappers; whole-argument/scalar-null
coverage cannot exercise them. Skip null only for recognized fields/columns so
unknown inputs still fail, and retain non-null ordering-list element checks.
Nullable relationship and computed-table aggregate wrappers must also contribute
no terms or aliases; compare null wrappers with omission before a non-null
relationship sibling to catch alias drift. Computed-table ordering visibility
follows the returned table's select permission, not scalar computed-field grants;
use an argument-taking function or inaccessible target for negative controls.
When comparing ordering-object variables to literal SQL, match
`values.GoValueToAST`'s sorted map keys in the literal control; use separate list
entries when ordering precedence must be explicit.

### Integration comparisons and regression tests

`integration/` compares Constellation with the Nhost Hasura image pinned in
`integration/nhost/nhost.toml`. Use it for sanity checks and for investigating
reported differences, not as the regression suite: cover implemented behavior
with Constellation-only tests (metadata, schema, SQL, execution, permissions)
that stay useful if the comparison harness is retired. Never cite ignored
`.nhost-code/` artifacts in tracked docs or tests.

- `make check` runs `integration/` against the `constellation` container on
  `:8000`. After Go changes, run `make dev-env-down && make dev-env-up` first;
  never start a second stack.
- Keep integration metadata in the Hasura CLI export's canonical form, so a
  refresh leaves tracked files unchanged.
- PostgreSQL nested inserts are a `core.InsertPlan` built in
  `connector/sql/graphql/queries/mutation_insert_steps.go` and run by
  `connector/sql/postgres/insert_steps.go`. Test them through
  `postgres.Client.ExecuteOperations`, not `op.SQL`. Rerun
  `TestOrderedInsertReference` when changing the Hasura image, because the
  relationship order is version-coupled.
- testdb (`:5433`) has a limited connection budget. Reuse pools and close them
  in test cleanup, keep large fixture matrices as one top-level test with
  sequential subtests, and never lower `-p`/`-parallel` to hide SQLSTATE 53300.
  Mutation cases sharing a fixture with read/cache cases must restore their
  rows in subtest cleanup; use a detached context because `t.Context()` is
  canceled before cleanup runs.
  Respect an explicit `DATABASE_URL`. For intentionally sequential database
  subtests, use a function-scoped `//nolint:paralleltest,tparallel` with the
  shared-pool/connection-budget rationale; do not parallelize the matrix just
  to satisfy those linters.
**Golden file ordering pitfall.** A subset of goldens are JSON-marshalled via `encoding/json/v2` from Go maps (e.g. `*_data.json` query result fixtures, `TestIntrospect/success.golden.json`, and aggregate result data). JSON v2 emits map keys in Go map iteration order, which is **deliberately randomized** — so re-running `-update` against an unchanged codebase produces a byte-different file even though the content is semantically identical. Treat noisy reorderings as nondeterminism artefacts, not real changes: revert them with `git checkout --` instead of committing. If a test passes against the existing golden, the golden is correct; don't run `-update` on it without a real reason. The same applies to `integration/schema.nhost.*.graphqls` produced by `nhost schema dump` (invoked from `integration/gen.sh`, which now shells out to the Nhost CLI in `cli/`) — those are byproducts of `integration/gen.sh` runs, not goldens proper. Only the GraphQL SDL goldens under `connector/.../testdata/*.graphqls` are deterministically ordered (via sorted scalar/type emission in `connector/sql/graphql/schema/scalars.go`) and safe to commit verbatim.

## Key Interfaces

- **`connector.Connector`** (5 methods): `GetSchema()`, `Execute()`, `ValidateOperation()`, `GetTypeName()`, `Close()`. Implemented by `sql.Connector`, `remoteschema.Connector`, the unexported `customizedConnector` wrapper, and the unexported `memconnector` type returned by `memconnector.New`.
- **`connector/sql.Driver`** (5 methods): `Introspect()`, `ExecuteOperations()`, `ExecuteMultiplexedOperation()`, `Dialect()`, `Close()`. Implemented by `postgres.Client`, `sqlite.Client`.
- **`Dialect`**: Abstracts all SQL syntax differences. Implementations: `PostgresDialect`, `SQLiteDialect`.
- **`subscription.Handler`** (3 methods): `Start()`, `Stop()`, `Shutdown()`. Implemented by `sql/subscription.Handler`.
- **`metadata.Source`** (4 methods): `InitialLoad()`, `Watch()`, `HasuraSnapshotJSON()`, `Close()`. Implementations: `FileMetadataSource` (one-time load), `DatabaseMetadataSource` (polls `hdb_catalog`). `HasuraSnapshotJSON()` returns `(nil, 0)` for the TOML file source and prior to `InitialLoad`.
- **`websocket.MessageHandler`** (4 methods): `OnConnectionInit()`, `OnSubscribe()`, `OnComplete()`, `OnClose()`. Implemented by `controller.WebSocketHandler`.

## Key Architectural Concepts

- **Execution flow**: HTTP Request -> Session/role extraction -> Role-specific schema selection -> Query parsing/validation -> Query planning (route fields to connectors) -> Connector execution -> Remote relationship resolution -> Response
- **Dialect pattern**: `Dialect` interface (`connector/sql/graphql/queries/dialect/`) abstracts all SQL syntax differences between PostgreSQL and SQLite. New SQL generation should go through `dialect.Dialect` (the `queries.Dialect` alias also still works) -- never hardcode database-specific syntax. Concrete implementations live in `dialect/postgres.go` and `dialect/sqlite.go`. Construct dialect values via `dialect.NewPostgresDialect()` / `dialect.NewSQLiteDialect()`. Note: `JSONAggQuotedAlias(alias)` quotes the alias for use as an identifier key; `JSONAggRawExpr(expr)` takes a raw SQL expression -- the name tells you which one to use.
- **Capabilities**: `Capabilities` struct (`connector/sql/graphql/schema/schema.go`) controls which GraphQL features are exposed based on what the database supports (regex, JSONB, DISTINCT ON, functions). Gate new database-specific features behind a capability flag.
- **Role-based schemas**: Each role gets its own GraphQL schema based on permission metadata. The admin role has unrestricted access. SQL-generated zero-field insert inputs carry `graph.InputObjectType.EmptySQLInsert` provenance through customization and merging. `schemamerge.BuildValidatedSchema` supplies a validation-only field to satisfy gqlparser, then removes it before returning either AST; introspection, query validation and variable coercion must see the genuinely empty input. Do not broaden this exception by type-name suffix or allow unrelated empty inputs. Emit each table's mutation response type only when that table actually emits mutation roots: generated/preset-only update permissions can leave no roots, whereas zero-field insert permissions still emit insert roots.
- **Query parsing cache**: `controller/querycache.go` caches validated documents/errors by exact query text and role. A per-state `singleflight.Group` coalesces concurrent misses using an unambiguous length-prefixed role/query key and rechecks the LRU before parsing; warm hits bypass singleflight. Both completed entries and in-flight loads belong to `controllerState` and are discarded on reload. Cached ASTs/errors are read-only; variable coercion, normalization, permissions, and execution remain request-local.
- **SQL input variables**: `queries.NormalizeInputVariables` normalizes omitted nullable inputs using the selected operation's variable definitions and validated input metadata. The controller applies it after directive pruning and before planning, so remote selections retain presence/default/non-null semantics before generated target operations or literalization discard that provenance; `queries.Roots.BuildQuery` also applies it for direct SQL callers. Grouped remote collections/aggregates bypass `Roots.BuildQuery`, so root-only normalization is insufficient. Omission removes an argument/object field, leaving its schema default to the owning connector, including inside mutation-root `where` selectors. Within a selector, dropping an argument or field without a schema default fails the whole request with `validation-failed` before any mutation executes. This includes `updates[].where`, nested `on_conflict.where`, comparison/relationship objects and `_or` arms. Recognize these Hasura-shaped boolean inputs by their recursive `_and`/`_not`/`_or` fields, not customizable type/root names; propagate the selector scope through nested objects/lists but not into mutation `returning` read selections. Literal or supplied empty filters remain intentional and valid. Unrelated optional inputs retain omission semantics; nullable list positions become null without reindexing. Explicit null stays present and is rejected at non-null positions. Unvalidated arguments and missing required variables must not be silently omitted. `queries/values.ResolveVariables` resolves nested references at structural parser boundaries while preserving literal order and metadata. Both passes use copy-on-write ASTs; fragment normalization is request-local and limited to reachable fragments. SQL remote operations and grouped collections retain variable references (including referenced fragments) and pass request-local variables to SQL builders; do not apply the remote GraphQL literalizer, which does not retain enum kinds. Remote GraphQL relationship literalization preserves list structure in both typed slices and `[]any`, including nested lists and lists in input objects. It sorts object fields and keeps strings quoted. Nil input containers become null; non-nil empty containers stay lists/objects. When combining a remote array's user `where` with generated join restrictions, inspect an explicitly provided top-level variable's effective null before wrapping it in `_and`: top-level null means no user restriction, whereas null `_and` elements remain invalid. Unresolved references must still reach input validation. The gqlparser version in `go.mod` includes the upstream fix for recursive singleton-list coercion ([PR #535](https://github.com/vektah/gqlparser/pull/535)). Update `vendor/` with `go mod vendor` rather than editing it by hand. Before calling gqlparser, the controller's `coerceVariables` normalizes typed nil lists and input objects to GraphQL null without mutating caller inputs or inspecting custom scalar payloads. Coercion tests compare GraphQL values rather than concrete Go slice types. After changing the dependency, verify `TestRecursiveVariableCoercion`, its concurrent-reuse cases, and `TestGeneratedSchemaRecursiveVariableCoercion`. Array-column `_in`/`_nin` also normalize scalar candidates at the typed SQL operand boundary because inline candidates mixed with variables do not pass through variable coercion; never interpret candidate strings as PostgreSQL array literals or apply this wrapping to scalar/JSONB columns.
- **Multi-connector composition**: `composer.Composer` (in `connector/composer/`) merges per-role schemas from all connectors (databases + remote schemas) into a composed schema graph. The controller routes each root field to its owning connector via the operation-qualified `fieldToConnector` map keyed with `schemamerge.FieldKey`, and tracks object type ownership via `typeToConnectors` (`map[type][]connector`). Structurally identical object types can be owned by multiple connectors. SQL `GetTypeName(schema.table)` must return the schema-qualified generated GraphQL name (e.g. `cf_select_items` for `cf_select.items`); remote joins resolve their target through it.
- **Remote relationships**: Cross-connector relationships are resolved by `controller/resolver/` after initial connector execution. Join keys are collected during the first pass, then used to fetch related data from the remote connector. The planner only uses relationships present in the role's validated schema, and it injects phantom join keys into path-local copies of fragments (never into shared definitions). Phantoms are removed before the response. Array modifiers apply per parent key, null parent keys stitch explicit `null`, and WebSocket `OnSubscribe` rejects remote relationships before polling. A computed LHS key requires a reconciled non-`SETOF` scalar, the role's explicit grant and, for `to_source`, role-selectable target columns; never infer computed identity from a field name. See `docs/developers/remote-relationships.md` and `docs/developers/customization.md`.
- **Parameterized SQL only**: User-provided values flow into a `params []any` slice paired with a `paramIndex` counter. Builders call `dialect.Placeholder(paramIndex)` to emit `$N` (Postgres) or `?` (SQLite). Never build SQL by string-concatenating user values; always thread values through the params slice. Never leave parameters from a discarded rendering in `params`: an unreferenced `$N` fails with 42P18 or pgx's `expected N arguments`. See `connector/sql/graphql/queries/values/` for the AST-to-Go conversion helpers feeding this pipeline. In PostgreSQL catalog queries, cast placeholders inside polymorphic `format('%I.%I', $N::text, ...)` calls: PostgreSQL cannot infer the uncast parameter type there (`42P18`). Bare computed-field function references resolve in `public`, not through `search_path`; carry the resolved catalog schema/name into later SQL.
- **JSONB parameters**: pgx treats bare Go strings as already-serialized JSON, not JSON string values. Route user JSONB operands through `values.CoerceSQLValue` (and membership candidates through `CoerceSQLValues`); encoded strings use `encoding/json.RawMessage` so repeated coercion is safe. Permission substitution applies only to permission-owned parameter ranges and presets, never user `x-hasura-*` data. It recognizes encoded JSONB session markers and preserves `core.SessionVarValue` subscription markers. Coerce presets before substitution to retain this type information; serialized session strings are validated/marked as JSON wire data, not encoded again as user strings. Structured session values retain their JSON types, and internal serialized row captures remain wire data too. Permission `_in`/`_nin` preserve the original operand shape: a whole-list session reference uses PostgreSQL array wire text, while session candidates inside a list use individual JSONB parameters so live/stream multiplexing keeps their scalar casts. Native JSONB remote-join ASTs must retain structured JSON values rather than serialized strings; SQLite `json` targets keep their existing stored-text contract. JSONB key/path deletion takes text operands and element deletion takes integers, not the target column's JSONB type. Preserve nil as SQL NULL.
- **Array-column membership**: `_in`/`_nin` compare complete candidate arrays, with one typed parameter per candidate. Do not bind the nested list as a multidimensional `ANY`/`ALL` parameter: PostgreSQL compares scalar array elements, and candidate lengths may differ. Empty-list predicates must retain any already-parameterized target expression so its placeholders remain referenced. Whole-list permission session operands are unsupported and fail the entire request during SQL construction, including inside `_not`/`_or`; candidate-level session references and user `x-hasura-*` strings remain supported. Detect whole-list operands only with permission-template provenance, using the original operand AST rather than singleton-coerced values. Permission metadata strings round-trip through `values.GoValueToAST` as `ast.EnumValue`, not just `ast.StringValue`.
- **PostgreSQL mutation sessions**: SQL mutation paths go through `Connector.Execute` or attach the resolved `requestcontext.MutationSession` before calling `Driver.ExecuteOperations` directly. The PostgreSQL driver installs transaction-local `hasura.user` before running the first mutation statement and rolls back if setup fails. Queries, subscriptions, and SQLite do not set it.
- **PostgreSQL read replicas**: `postgres.Client` keeps a `replicaSet` (`connector/sql/postgres/replicas.go`). `sql.Connector` sends queries (except those selecting `VOLATILE` query roots) and grouped-aggregate reads to `ExecuteReadOperations`, and the subscription poller's multiplexed queries go to replicas guarded by a WAL replay floor. Mutations stay on the primary, and the controller marks a mutation's relationship reads with `requestcontext.PrimaryReadsToContext`. A replica that fails at the connection level is skipped for a cool-down; one unreachable at startup is retried in the background. Replica query attempts are unbounded unless `--read-replica-query-timeout` is set. User-facing behavior: `docs/user/postgres-features.md#read-replicas`.
- **Permission injection**: The permissions package (`connector/sql/graphql/queries/permissions/`) exposes a `Store` that resolves per-role select/insert/update/delete rules, wraps queries with additional WHERE clauses, and restricts visible columns. Permissions can reference session variables (`X-Hasura-User-Id`, etc.) which are substituted at execution time.
- **Subscriptions**: SQL subscriptions use multiplexed polling (`connector/sql/subscription/`). The `cohortManager` groups subscriptions with identical queries into cohorts sharing a single SQL poll; the `streamCohortManager` handles cursor-based `subscription_stream`. Both are unexported and constructed through `subscription.Handler`.
- **Atomic state swaps**: `Controller` uses `atomic.Pointer[controllerState]` for metadata hot-reload. HTTP connector-execution paths must obtain state through `acquireState()` and `defer release()`, never a bare `c.state.Load()`: acquisition registers in the state's atomic `inflight` counter and rechecks the pointer, undoing the registration and retrying if a swap intervened. `Resolve` keeps this registration until it returns. WebSockets still use `c.state.Load()` and cancel on `state.done`. Replaced states retire in background goroutines; `Run` synchronously tears down the current state on exit without joining those goroutines or stopping the HTTP server. HTTP draining uses a detached `drainCtx`, bounded by `shutdownTimeout` but independent of controller cancellation for both replaced and current states; subscription shutdown remains cancellable. Connectors close after registrations reach zero or the drain deadline expires, not merely because a pointer swap occurred. The timeout bounds the HTTP wait, not the whole teardown. All published `controllerState` configuration fields, including schemas, connectors, routing, metadata, the planner/resolver, subscription handler maps, and inconsistencies, must be rebuilt through `buildState()` -- never mutate the published snapshot in place. Only synchronized lifecycle state (`done`/`inflight`) and query-cache internals are exempt from that immutable-snapshot contract; cached ASTs and errors remain read-only.
- **Inconsistency-tolerant builds**: once `metadata.Source` returns a parsed document, every downstream failure is recorded as a `metadata.Inconsistency` and the offending entity is dropped at the finest granularity available — whole source (`database`/`remote_schema`), whole role (`role`), or one table/column/function/relationship/enum_values entry within a source. The collector lives on `controllerState` and is exposed by `Controller.Inconsistencies()`. SQL-source filtering happens in `connector/sql/reconcile.go`; driver-level introspection (`introspectEnumValues`, `introspectFunctions`) silently elides per-entity gaps so reconcile can record them rather than aborting the whole connector. PostgreSQL computed fields are reconciled per field. An invalid grant, or an identifiable invalid/unexecutable computed reference in a filter/check, drops the **entire** permission, never only its filter/check. Collisions with generated names drop only the computed field, so the role schema stays valid. A filter key with neither a computed definition nor a grant stays an ordinary unknown key (source-wide failure; see `KNOWN_DIFFERENCES.md`). See `docs/developers/computed-fields.md`. **User-facing rules**: see `docs/user/inconsistencies.md` for the full catalogue, what each kind drops, and the source-type matrix.
- **Authentication flow**: `controller/middleware` extracts session from requests in priority order: (1) admin secret header grants admin role, (2) JWT token validated against configured secrets with Hasura claims extraction, (3) fallback to public role. Session variables from `X-Hasura-*` headers are injected into SQL permission WHERE clauses.
- **Remote schema presets**: `connector/remoteschema/` uses `@preset(value: "...")` directives in SDL to hide arguments from non-admin roles and inject values (literals or session variables like `x-hasura-user-id`). Admin role always gets the live introspected schema; other roles use SDL from metadata.
