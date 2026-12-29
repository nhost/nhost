# Query Execution

This document traces a GraphQL request through Constellation, from HTTP arrival to JSON response. It is the developer view of `controller/resolve.go`; for the per-subsystem detail see the sibling documents on [remote relationships](./remote-relationships.md), [subscriptions](./subscriptions.md), and [remote schemas](./remote-schemas.md).

## Pipeline at a glance

```
┌──────────────────────────────────────────────────────────────────────┐
│  HTTP request → Gin handler (controller/handlers.go)                 │
│  • Recovery, Tracing, Logger, CORS middleware (B3 id; no request-id) │
│  • middleware.Session extracts session (admin / JWT / pub)           │
└──────────────────────────────────────────────────────────────────────┘
                                  │
                                  ▼
┌──────────────────────────────────────────────────────────────────────┐
│  Controller.Resolve (controller/resolve.go)                          │
│  1. acquireState → snapshot + registration; defer release()          │
│  2. Look up role schema (state.validatedSchemas[role])               │
│  3. loadQuery → query LRU cache (controller/querycache.go)           │
│  4. selectOperation + validateVariables                              │
└──────────────────────────────────────────────────────────────────────┘
                                  │
                                  ▼
┌──────────────────────────────────────────────────────────────────────┐
│  Controller.execute (controller/resolve.go)                          │
│  • Expand root fragments; prune @skip / @include selections          │
│  • queries.NormalizeInputVariables (copy-on-write; may reject)       │
│  • groupFieldsByConnector (route root fields by fieldToConnector)    │
│  • Resolve local meta-fields and the empty-query fallback            │
│  • state.queryPlanner.Plan(operation, fragments, role, variables)    │
│      → QueryPlan { PrimaryQueries, RemoteQueries }                   │
│  • Reject remote relationships in subscriptions                      │
└──────────────────────────────────────────────────────────────────────┘
                                  │
                                  ▼
┌──────────────────────────────────────────────────────────────────────┐
│  Controller.runConnectorsAndStitch                                   │
│  • validateConnectors pre-pass when fan-out >1 or remote queries     │
│  • executeConnectors: connector.Execute per owning connector         │
│  • resolveRemoteRelationships (only when plan has RemoteQueries)     │
│  • RemovePhantomFieldsFromPlan                                       │
│  • buildRawResponse fast path or json.Marshal                        │
└──────────────────────────────────────────────────────────────────────┘
                                  │
                                  ▼
                          HTTP JSON response
```

The interesting design choice is the split between **planner** and **connector**: the planner produces a _clean operation_ per connector — with relationship fields stripped, fragments filtered, and phantom join columns already injected — so connectors never inspect cross-connector relationships at runtime. See `controller/planner/planner.go:51`.

## 1. Request handling

The HTTP entry point is `Controller.HandlerPost` in `controller/handlers.go`. The Gin chain that wraps it is configured in `getRouter` (`cmd/serve.go`) and, except for `gin.Recovery()` and `middleware.Session`, uses shared helpers from `internal/lib/oapi/middleware`. In registration order:

- `gin.Recovery()` recovers from panics in downstream handlers.
- `Tracing` (oapimw) parses or generates the B3 identifiers, stashes the `Trace` on the request context, and writes the `X-B3-*` response headers at entry. There is no request-id middleware — the generated B3 trace id is the correlation id.
- `Logger` (oapimw) enriches a `*slog.Logger` with request and trace attributes, stashes it on the request context (`LoggerToContext`/`LoggerFromContext`), and emits one completion record after the handlers finish.
- `CORS` (oapimw) applies the fail-closed CORS policy built from the configured options.
- `middleware.Session` (in `controller/middleware/`) extracts the session, stashes the client headers via `internal/requestcontext`, and enriches the request logger via `oapimw.AddLoggerAttrs`.

Session extraction follows a strict precedence:

1. `X-Hasura-Admin-Secret` matches the configured secret → admin role, all `X-Hasura-*` headers become session variables.
2. JWT (when configured) is validated by `internal/jwt`; Hasura claims build the session.
3. No credentials → fall back to the `public` role.

The `Session` middleware stashes the resolved session on the request context (via the unexported `sessionToContext`, `controller/middleware/session.go:91`) and `Resolve` reads it back through the exported `middleware.SessionFromContext` (`controller/resolve.go:73`).

The request body is a `GraphQLRequest`:

```go
type GraphQLRequest struct {
    OperationName string         `json:"operationName"`
    Query         string         `json:"query"`
    Variables     map[string]any `json:"variables"`
}
```

## 2. State snapshot

`Controller` holds an `atomic.Pointer[controllerState]` in `controller/controller.go`. HTTP `Resolve` acquires and registers its snapshot before schema selection:

```go
state, release := c.acquireState()
defer release()
```

`acquireState` loads the pointer, increments the state's atomic `inflight` counter, and rechecks the pointer. If it changed, acquisition decrements the old counter and retries without using that state. The successful registration lasts throughout `Resolve`, including parsing, validation, connector execution, and remote-relationship stitching; `defer release()` covers all return paths. New HTTP paths that execute against connectors must use this protocol, not a bare `c.state.Load()`.

The snapshot carries per-role validated schemas, the connector map, `fieldToConnector` routing, per-role `emptyQueryRoots` fallback flags, the planner/resolver, metadata, inconsistencies, subscription handler maps, and the LRU query cache. All published `controllerState` configuration fields must be rebuilt through `buildState` — never mutate the published snapshot in place. Only synchronized lifecycle state (`done`/`inflight`) and query-cache internals are exempt from that immutable-snapshot contract; cached ASTs and errors remain read-only. The HTTP `inflight` counter is separate from the cache's singleflight loads.

WebSocket `HandlerGet` still snapshots with `c.state.Load()` and cancels the connection when `state.done` closes; it does not use HTTP registration. See [architecture.md](./architecture.md) for the swap and drain protocol.

## 3. Schema selection

`state.validatedSchemas` is keyed by role name. If no schema exists for the requested role, `Resolve` returns a structured error response — not a Go error — so the client receives `{"errors": [...]}` with HTTP 200. The same pattern applies to all user-facing errors throughout `Resolve`.

## 4. Parsing & validation

`loadQuery` (`controller/querycache.go`) memoises parsing and validation in an LRU keyed by `(queryString, role)`. The cache stores both the parsed `*ast.QueryDocument` and the `gqlerror.List` so repeated requests with invalid queries also short-circuit. Overlapping misses share one `singleflight` call per key; the callback rechecks the LRU before parsing, different keys load independently, and both completed and in-flight entries are isolated to the current metadata state. Warm hits bypass singleflight entirely. Validation uses `gqlparser/v2`'s default rules. Operation selection by name (or the only operation if `operationName` is empty) and variable coercion by `validator.VariableValues` in `validateVariables` run separately for each request.

Validation failures produce a `GraphQLResponse` with `Errors` and `Data: nil` — `Resolve` itself only returns a Go error for unrecoverable internal failures.

### Input normalization

`Controller.execute` expands root fragments and prunes `@skip` / `@include` selections, then calls `queries.NormalizeInputVariables` (`connector/sql/graphql/queries/input_variables.go`). This runs before field routing, introspection, planning, and connector validation or execution. It uses the selected operation's variable definitions, coerced variables, and validated argument/input metadata while that provenance is still available:

- An omitted nullable variable uses its operation-variable default, if declared. Otherwise, a nullable list position becomes a `null` literal without reindexing; outside mutation selectors, its argument or input-object field is removed. The owning connector applies schema defaults, including defaults on non-null arguments and input fields. Remote schemas apply their own defaults rather than receiving reconstructed literals.
- Explicit `null` stays present rather than activating a default. A null variable at a non-null use site is rejected, even when a nullable variable's non-null default made that use statically valid (for example, `$label: String = "keep"` inside `_in: [$label]`).
- If omission would remove a restriction in a mutation-root `where` tree, the request is rejected instead. This includes `updates[].where`, nested `on_conflict.where`, comparison/relationship objects, and `_or` arms, but not `returning` read selections. Literal or supplied empty filters remain intentional and valid. See [Variables and optional inputs](../user/postgres-features.md#variables-and-optional-inputs) for the filter contract.

Both rejection cases produce a structured `QueryValidationError` with `extensions.code: "validation-failed"`, a `$.selectionSet.<fieldPath>.args` path, and `data: null`, before any connector runs or mutation side effect occurs.

Rewriting is copy-on-write, including reachable fragments, so cached ASTs remain unchanged. The planner and connectors receive the input-normalized operations and fragments; `buildConnectorOperation` later calls `pruneConnectorDocument` to drop unused fragments and variable definitions. `queries.Roots.BuildQuery` reapplies normalization for direct SQL and subscription callers that bypass HTTP `Resolve`; controller-level normalization is still needed before remote planning discards the original input metadata.

## 5. Local fields

`executeWithLocalFields` calls `controller/introspection.Execute` to resolve meta-fields (`__schema`, `__type`, and `__typename`) against the validated schema. It also writes `schemamerge.EmptyQueryMessage` for each selection of `no_queries_available`, using the response alias when present. Composition adds this fallback only when the merged role schema has no query fields (see `connector/schemamerge/empty_query_root.go`). Local selections do not need a planner or connector; mixed operations merge the local results with the connector results.

## 6. Query planning

```go
plan, err := state.queryPlanner.Plan(operation, fragments, role)
```

`controller/planner/planner.go:51` is the heart of multi-connector execution. For each connector that owns any root field of the operation, the planner:

1. Builds a sub-operation containing only that connector's root fields (`BuildSubOperation`).
2. Runs an **analyzer** (`controller/planner/analyzer.go`) over the sub-operation to detect remote relationships and collect the join columns each one needs as `PhantomFieldSpec` entries.
3. Runs an **AST transformer** (`controller/planner/ast_transformer.go`) to strip relationship fields, filter fragments whose `TypeCondition` belongs to a different connector, and drop fragment spreads that become empty.
4. Mutates the cloned `CleanOperation` in place to inject the planner-determined phantom fields (`injectPhantomFields`).
5. Records a `PrimaryQuery{Connector, CleanOperation, CleanFragments, PhantomFields}` and any `RemoteQueryPlan`s in the returned `QueryPlan`.

After planning, the controller rejects subscriptions that contain remote relationships:

```go
if plan.HasRemoteQueries() && operation.Operation == ast.Subscription {
    return errorResponse("remote relationships are not supported in subscriptions")
}
```

Mutations are not rejected here, but mutation pipelines never produce cross-connector results in practice — the SQL connector only generates remote queries for read paths.

## 7. Field routing

`groupFieldsByConnector` (`controller/resolve.go`) walks the input-normalized operation, not the planner's clean one. It sets aside selections that match `isMetaField` or select `schemamerge.EmptyQueryField` in a query for a role with `state.emptyQueryRoots[role]` set. The role check keeps the fallback from shadowing a connector field of the same name in another role's schema.

The remaining selections route through `state.fieldToConnector[schemamerge.FieldKey(operation.Operation, field.Name)]`. The composer builds that mapping during schema composition. Any remaining field without an owner returns `errResponseNoConnector`.

## 8. Pre-execution connector validation

`runConnectorsAndStitch` runs `validateConnectors` before any root connector executes when either:

- Root fields map to more than one connector. This prevents a structured argument failure in one connector from returning partial data or letting a sibling mutation commit first.
- The plan has remote relationship work. The root connectors are validated up front, and database-backed remote relationship target operations / grouped aggregate requests are validated by `validateRemoteTargets` (`controller/remote_validation.go`) before the source connector executes.

Plain single-connector requests skip the extra pass because the connector's `Execute` path already performs the same local build/validation before touching its backend. The pre-pass uses `buildConnectorOperation` to send each connector the same cleaned operation and fragments it would receive during execution. Only structured connector argument errors short-circuit here; unknown fields, internal build failures, and remote-schema endpoint validation retain the existing `Execute`/remote-resolution error paths and partial-data semantics.

## 9. Connector execution

`executeConnectors` (`controller/resolve.go:365`) iterates each connector, calls `buildConnectorOperation` to obtain the per-connector operation, and invokes `Connector.Execute`:

```go
type Connector interface {
    GetSchema() (map[string]*graph.Schema, error)
    Execute(ctx, operation, fragments, variables, role, sessionVariables, logger) (map[string]any, error)
    ValidateOperation(operation, fragments, variables, role, sessionVariables) error
    GetTypeName(identifier string) string
    Close()
}
```

`buildConnectorOperation` (`controller/resolve.go:415`) prefers the planner's `CleanOperation` + `CleanFragments` when they exist. Without a plan (programmatic embedding via `NewFromConnectors`, no relationships), it falls back to `BuildSubOperation` against the input-normalized selections.

`Execute` returns `map[string]any`. Results from all connectors are merged into a single map keyed by root field alias. Errors are accumulated rather than fatal:

- If a `*remoteschema.GraphQLError` is returned, its `Errors` slice is appended to the response errors and any partial data is kept.
- Any other error becomes `{"message": err.Error()}`.

When _any_ connector errored, the controller short-circuits before remote-relationship resolution and returns `{data: partial, errors: [...]}`.

### SQL connector

`connector/sql.Connector.Execute` calls `roots.BuildQuery` and passes the
result to `Driver.ExecuteOperations`. Between these steps, it attaches the
resolved role and variables as `requestcontext.MutationSession` for GraphQL
mutations only. SQL mutation paths must enter through `Connector.Execute` or
attach the resolved session before calling the driver directly.

`roots.BuildQuery` lives in `connector/sql/graphql/queries/roots.go` and is the entry to the GraphQL→SQL translation layer (see the package godoc on `connector/sql/graphql/queries`). It dispatches each root field to the right builder (collection, by_pk, aggregate, insert, update, delete, function, …) and returns `core.SQLOperation` values that the driver executes through pgx or go-sqlite3.

Values returned from SQL drivers are usually `jsontext.Value` (raw JSON) so the controller can avoid double-marshalling on the response.

A PostgreSQL nested insert is a `core.SQLOperation.Insert` plan (`core.InsertPlan`,
built in `queries/mutation_insert_steps.go`). `postgres.Client.ExecuteOperations`
runs its steps in the same transaction as sibling root fields. A level without
relationships is one multirow statement; otherwise each input row runs its
before-parent objects, the row and its insert check, arrays depth-first, then
after-parent objects. Sibling relationships follow Hasura's hash order (see
`KNOWN_DIFFERENCES.md`). Returned columns are captured as text and cast back to
their catalog types before they feed child rows and the final `returning`.
SQLite rejects these plans.

#### Where select-permission row limits apply

The permission `Store` holds the validated metadata limit separately from the
row filter. Collection builders opt in with `selectLimitModifiers(role)`;
do not enforce the cap in `buildQueryCTE`. A shared cap there would also limit
single-row lookups, mutation `returning` rows, aggregate inputs, and rows used
for filtering or ordering. `arguments.CapLimit` merges the permission limit
with the client modifiers into one `LIMIT` without changing the `OFFSET`.
Use the validated metadata integer, either as a SQL integer literal or through
`dialect.Placeholder`. Leave SQL unchanged when the role has no cap. Do not
add a subquery or CTE to enforce a cap that cannot change the result.

Apply the cap to root collections, arrays (including within `returning`),
table-valued computed fields, `SETOF` function roots, and grouped collections
unless `SkipSelectLimit` is set. Single-row function roots apply it after their
forced `LIMIT 1`, so only a cap of `0` changes them. As in Hasura, the `LIMIT`
sits on the function scan: a cap of `0` never calls the function, including
mutation functions. For multiplexed subscriptions, cap each
subscriber's result inside its SQL body, not the outer poll. Stream builders
validate the original `batch_size` before taking the smaller of the batch size
and the cap. A cap of `0` yields an empty batch without advancing the cursor.

Keep the aggregate value input on the client's own window. For local aggregates
(including function and nested aggregates), limit the `nodes` subquery after
any `SETOF` operand expansion. For local PostgreSQL `distinct_on` aggregates,
keep the first rows of the client's ordered window. The leading `order_by`
terms cover all distinct columns and determine which rows survive the cap.
The JSON array still lists those rows by distinct column in ascending order,
with nulls last.

Grouped aggregates instead apply the cap in the `nodes` filter against the
base row number for each parent key, using the offset plus the cap as the
upper bound. Copies of a base row produced by operand expansion share that row
number, so with a `SETOF` operand the expanded rows get their own number per
parent key, after the client's window, and the filter bounds that number by the
cap. As on the local path, the cap then counts emitted nodes, even when the
client's `limit` is at or below it. Neither path caps the inputs to aggregate
values.

### Remote schema connector

`connector/remoteschema.Connector.Execute` (`connector/remoteschema/connector.go:180`) receives the controller's input-normalized operation and fragments, with unused variable definitions already pruned. Omitted-variable references have therefore been removed, defaulted, or replaced with null list slots before the connector renders the forwarded document:

1. Clones the operation and applies `@preset` argument injection per role and session (`applyPresets`).
2. Renders the clone + fragments to a GraphQL string with `formatter.NewFormatter`.
3. Sends the request over HTTP via `httpClient`. Forwarded headers, X-Forwarded-\* rewrites, and `forward_client_headers` rules live in `connector/remoteschema/http.go`.
4. Returns the response `data` map. Partial data is returned together with `*GraphQLError`.

## 10. Remote relationship resolution

If the plan contains remote queries, `resolveRemoteRelationships` materialises `jsontext.Value` parent results into maps with `controller.unmarshalRawResults` (`controller/results.go`), then calls `state.remoteRelationshipResolver.ResolvePlanned(ctx, results, plan, fragments, typeNameResolver, ...)`. It walks `plan.RemoteQueries` in dependency order, building each query with `buildRemoteQueryFromPlan` **after** its parent has been stitched. That builder extracts current join values, deduplicates keys, and selects the target strategy:

- `planner.ResolverKindDatabase` → `DatabaseResolver` (`controller/resolver/database_resolver.go`) — normally builds a `WHERE col IN (...)` query against the target connector. The [grouped collection path](./remote-relationships.md#databaseresolver--dbdb-rsdb) handles targets with a select cap for the role and arrays with more than one distinct key and a `limit`, `offset`, or `distinct_on` argument.
- `planner.ResolverKindSchema` → `SchemaResolver` (`controller/resolver/schema_resolver.go`) — renders an aliased GraphQL field against the remote schema.
- `IsArrayAggregate` plans skip the resolver entirely and instead carry an `AggregateInfo` payload that dispatches to the connector's `groupedaggregate.Executor`.

`ResolvePlanned` executes and stitches each query, stripping target join-column phantoms from that query's own result maps immediately. Source and child join-key phantoms remain available for descendants; local phantoms are removed after all plans finish. `BuildRemoteQueriesFromPlan` and `Resolve` retain the former eager-build path only as compatibility helpers, not production execution.

See [remote-relationships.md](./remote-relationships.md) for the full mechanics.

## 11. Phantom field cleanup

The controller calls `controller.removePhantomFieldsFromPlan` (`controller/results.go`) after `ResolvePlanned` to remove any remaining primary-query phantoms, including fields left when all parent keys were null. Target-result phantoms were already stripped per query; descendant join keys are only removed after their last consumer.

## 12. Response assembly

`buildRawResponse` (`controller/resolve.go:459`) is the fast path: if every value in `results` is already a `jsontext.Value`, the function concatenates them into a pre-sized byte buffer wrapping them in `{"data":{...}}`. The HTTP handler writes those bytes directly, skipping `json.Marshal`. The fast path is the common case for pure-SQL queries; any post-resolution stitching or remote-schema participation forces the regular path through `json.Marshal`.

Errors are formatted by `formatGQLErrors` and `pathToAny`, preserving locations, path, and extensions from `gqlerror.Error`.

## Operation specifics

### Queries

The pipeline above is the query path verbatim.

### Mutations

Mutations use the same pipeline with these differences:

- Mutation execution against PostgreSQL uses a single transaction per `roots.BuildQuery` invocation; the driver wraps the entire operation list. See `connector/sql/postgres/postgres.go`.
- Before executing the first statement, the PostgreSQL driver sets the transaction-local `hasura.user` from `requestcontext.MutationSession`. It includes the resolved role and lowercased `x-hasura-*` variables, omitting credentials and JWT role-selection claims. If setup fails, it rolls back without executing the mutation. The SQLite driver ignores this context value. See [PostgreSQL mutation sessions](../user/hasura-metadata-support.md#postgresql-mutation-sessions).
- Sequential semantics — GraphQL requires same-document mutations to run in order — are enforced by the query builder, not the controller.

### Subscriptions

Subscriptions never go through HTTP `Resolve`. They arrive on the WebSocket endpoint and flow through `controller/websocket.go`'s `webSocketHandler`. The same `queryPlanner.Plan` rejects any subscription containing a remote relationship; everything else dispatches to a per-connector `subscription.Handler`. See [subscriptions.md](./subscriptions.md).

## Errors

| Stage                              | Error source                   | Shape in response                                       |
| ---------------------------------- | ------------------------------ | ------------------------------------------------------- |
| Auth                               | Missing session                | `{"errors": [{"message": "..."}], "data": null}`        |
| Schema lookup                      | Unknown role                   | `{"errors": [...], "data": null}`                       |
| Parse / validate                   | gqlparser                      | `{"errors": [...with locations/path...], "data": null}` |
| Input normalization                | Null at non-null use site / omitted mutation restriction | `{"errors": [...validation-failed...], "data": null}` |
| Planner                            | Internal failure               | `{"errors": [...], "data": null}`                       |
| Pre-execution connector validation | Structured argument validation | `{"errors": [...], "data": null}`                       |
| Connector                          | One failed, others ok          | `{"errors": [...], "data": {partial}}`                  |
| Remote resolution                  | Resolver failure               | `{"errors": [...], "data": null}`                       |

The controller never returns Go errors for user-visible failures; it always produces a `*GraphQLResponse`. The only Go errors that escape `Resolve` are unrecoverable internal failures.

## Concurrency and reload

`buildState` constructs a fresh `controllerState` for each metadata reload. `swapState` publishes it atomically, then retires the old state on a background goroutine: close `state.done`, shut down subscription handlers, wait for registered HTTP calls via `waitIdle(drainCtx)`, then close connectors. Subscription shutdown uses `shutdownCtx`, derived from `ctx` with a `shutdownTimeout` deadline, and remains cancellable by the controller. HTTP draining instead uses a separate `drainCtx` from `context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)`, so controller cancellation cannot cut short the HTTP drain for either an already-replaced state or the current state during controller exit. On reload, both contexts have a 30-second budget starting before subscription shutdown.

Connector closure waits for the registered count to reach zero or the drain deadline to expire; a loaded pointer alone keeps Go objects reachable, not connector resources open. Calls that outlive the deadline can encounter closed connectors. WebSockets are not counted in `inflight`: they cancel on `state.done` and their subscription handlers shut down rather than migrate.

When the source's watch channel closes, `Run` synchronously invokes `shutdownState` for the current state before returning. It shuts down subscriptions with the supplied `ctx`, drains registered HTTP work with the detached timeout above, then closes connectors. Only the HTTP wait is bounded by that drain deadline, not the entire teardown. `Run` does not join earlier reload cleanup goroutines, stop HTTP admission, or wait for every HTTP-server handler. The registration covers `Resolve`, not body parsing before it or response writing afterward.

See [architecture.md](./architecture.md) for the full reload contract.

## File reference

| File                                                          | Purpose                                                                 |
| ------------------------------------------------------------- | ----------------------------------------------------------------------- |
| `controller/controller.go`                                    | `Controller`, atomic state pointer, reload loop                         |
| `controller/handlers.go`                                      | HTTP handlers; wires Gin to `Resolve`                                   |
| `controller/resolve.go`                                       | `Resolve`, parsing/validation, planning, execution orchestration        |
| `controller/remote_validation.go`                             | Pre-execution validation of database-backed remote relationship targets |
| `controller/querycache.go`                                    | Per-state LRU for parsed queries                                        |
| `controller/middleware/session.go`                            | Admin secret → JWT → public-role precedence                             |
| `controller/introspection/introspection.go`                   | `__schema` / `__type` execution                                         |
| `controller/planner/planner.go`                               | Per-connector planning, sub-operation building                          |
| `controller/planner/analyzer.go`                              | Remote-relationship detection, phantom-field spec generation            |
| `controller/planner/ast_transformer.go`                       | Relationship stripping, fragment filtering, phantom injection           |
| `controller/planner/types.go`                                 | `QueryPlan`, `PrimaryQuery`, `RemoteQueryPlan`, `PhantomFieldSpec`      |
| `controller/resolver/remote_relationship_resolver.go`         | Resolve loop, raw-result materialisation, phantom cleanup               |
| `controller/resolver/remote_query_builder.go`                 | Build `RemoteQuery` objects from plan + parent results                  |
| `controller/resolver/{database,schema,aggregate}_resolver.go` | Per-strategy resolution                                                 |
| `connector/connector.go`                                      | `Connector` interface, factory registry                                 |
| `connector/composer/`                                         | Cross-connector schema merge, per-role validation                       |
| `connector/sql/query.go`                                      | SQL `Connector.Execute` / `ValidateOperation`                           |
| `connector/sql/graphql/queries/roots.go`                      | Root-field dispatch for SQL builders                                    |
| `connector/remoteschema/connector.go`                         | Remote-schema `Connector.Execute` / `ValidateOperation`                 |
| `connector/remoteschema/execute.go`                           | `@preset` application, query string rendering, HTTP request             |

## See also

- [remote-relationships.md](./remote-relationships.md) — cross-connector resolution mechanics.
- [subscriptions.md](./subscriptions.md) — WebSocket protocol, cohorts, multiplexing.
- [remote-schemas.md](./remote-schemas.md) — SDL parsing, presets, header forwarding.
- [architecture.md](./architecture.md) — state swap, auth precedence, fast path.
