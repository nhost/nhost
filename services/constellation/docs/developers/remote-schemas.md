# Remote Schemas (developer view)

This document explains how the remote-schema connector works inside Constellation. The user-facing reference is `docs/user/remote-schema.md`; this one is for people changing the implementation.

The connector lives in `connector/remoteschema/` and implements `connector.Connector` like the SQL connector. Its job is to make an external GraphQL endpoint appear as just another data source in the composed schema — including for cross-source remote relationships.

## Lifecycle

```
metadata.RemoteSchemaMetadata
        │
        ▼
remoteschema.New (connector.go)
  • resolve URL, timeout, static headers
  • buildRoleSchemas: parse SDL for every non-admin role
  • Construct httpClient
  • Introspect the live endpoint → admin schema
  • inheritDescriptions: fill missing descriptions on permitted elements
        │
        ▼
*Connector { schemas, presets, httpClient, forwardClientHeaders }
        │
        ▼ at request time
Connector.Execute
  • applyPresetsToDocument (clone op + named fragments, inject argument values)
  • buildQueryString (formatter over operation + fragments)
  • httpClient.do (URL + header precedence)
  • parse {data, errors}
        │
        ▼
map[string]any returned to controller
```

`New` is synchronous and runs introspection at construction time. A non-reachable endpoint therefore fails immediately and the controller surfaces the error from `BuildConnectorsFromMetadata`. There's no retry loop — metadata reload is the recovery path.

## Per-role schemas

Two sources of truth coexist:

- **Admin** — always built from a live introspection request. Source: `introspectRemoteSchema` in `introspect.go`. The admin schema reflects whatever the remote actually exposes today.
- **Non-admin roles** — built from the `schema:` SDL block under that role's `permissions:` entry in metadata. Source: `parseSDL` in `schema.go`. Roles that don't have a permission entry get no schema and the role can't query the remote at all.

`buildRoleSchemas` (`connector.go:114`) walks all non-admin permissions and parses each. Admin is *intentionally* skipped — see the comment on that function — because the introspection result is authoritative.

`inheritDescriptions` fills gaps in the role SDL without adding schema elements or replacing role descriptions. It matches root types by operation and other types by name. A field skips upstream text if the role hides an argument, including through `@preset`.

`restrictedTypes` compares input fields, enum values, and union members by name. It follows references from restricted types back to their enclosing inputs, including through lists and cycles. The connector skips upstream descriptions for those types and for input fields and arguments that use them. A field also skips upstream text if it accepts a restricted argument or returns a restricted type. Unaffected siblings and visible enum values can still inherit descriptions. Hiding an output field alone doesn't suppress the description of its parent object or interface.

Both paths call `(*graph.Schema).PruneUnreachableTypes` in `graph/prune.go`. It keeps types reachable from the query, mutation, and subscription roots or from directive arguments. When an SQL connector sets `RestrictedReadRoots`, composition prunes the merged role schema again after it adds cross-source relationships. This preserves types the role can still reach through a relationship.

## @preset directive

Non-admin roles use `@preset(value: ...)` on argument definitions to inject literal GraphQL values or session variables, hiding the argument from the client. Values can be strings, numbers, booleans, enums, lists, or input-object literals; quoted/block-string values that start with `x-hasura-` are interpreted as session-variable tokens.

### Parse-time extraction

`parseSDL` extracts presets while converting the role SDL into `graph.Schema`:

- `presetValueScalarNameForSDL` first parses the user's SDL and chooses an unused helper scalar name (`NhostPresetValue`, or a suffixed variant if the SDL already uses that name).
- `parseSDL` prepends `presetDirectiveSDLTemplate`, which declares that helper scalar and `directive @preset(value: <helper-scalar>!) on ARGUMENT_DEFINITION`, before calling `gqlparser.LoadSchema`. Using an internal custom scalar lets gqlparser accept typed GraphQL literals in the directive argument instead of restricting `value` to strings. The helper scalar itself is skipped during `convertToGraphSchema` and never reaches the exposed role schema.
- `extractPreset` walks each argument's directive list, clones the typed `value` AST node, records the hidden argument's target type/kind for later coercion, and marks `SessionVariable` when the cloned value is a string or block string beginning with `x-hasura-`.
- Arguments with `@preset` are *not* added to the exposed schema (`convertFields` drops them and records them under `presets["TypeName.fieldName"]`).
- The directive itself is also stripped from anything that *does* stay in the schema via `filterPresetDirective` — `@preset` is server-side policy and should not leak to introspection.

The user never writes the `directive @preset(...)` declaration themselves.

### Execute-time resolution

At execute time, `applyPresetsToDocument` clones the operation and the named fragment definitions, then walks the operation selection tree and any referenced fragment definitions. For each `(typeName, fieldName)` with recorded presets it calls `applyFieldPresets`, which:

1. Calls `resolvePresetArgumentValue`. Session-variable presets are read from `sessionVariables` via `sessionValueForTarget`; literal presets use the cloned AST value from SDL.
2. Coerces the value with `presetValueForTarget` using the hidden argument's target type/kind. `String`/`ID` targets become string values, `Int`/`Float`/`Boolean` targets parse scalar literals, enum targets parse enum values, list targets recurse into element coercion, and input-object targets parse object literals.
3. If the argument already exists in the operation, overwrite its `Value`. Otherwise append a new `*ast.Argument`.

Named fragment spreads are followed through the cloned fragment map; presets inside those fragment definitions are applied to the clone, with a visited-fragment guard to avoid cycles or repeated work. Inline fragments are handled in-place using the fragment type condition when present.

Session values enter as Go values (`string`, `[]string`, `[]any`, `*ast.Value`, or another value stringified with `fmt.Sprintf`) and then go through the same target-type coercion. For backwards-compatible string presets such as `@preset(value: "5")` on an `Int` argument, `coercePresetValue` calls `parsePresetValue`, which reuses gqlparser by wrapping the raw string as `query { preset(value: <raw>) }`; if parsing fails or the parsed kind does not match the target type, the value falls back to a GraphQL string and the remote endpoint's validation decides whether to reject it.

`applyPresetsToDocument` clones the operation deeply (`cloneOperation`) and clones the named fragments (`cloneFragmentDefinitionList`) so the controller's shared AST is never mutated.

### Why nested-field presets need a validated operation

`applyPresetsToSelectionSet` resolves the nested type for a field via `sel.Definition.Type`. `sel.Definition` is populated by gqlparser only after validation. The non-admin operations going through `Connector.Execute` come from `Controller.execute` after `gqlparser.LoadQueryWithRules` validation, so this is fine in practice — but be aware if you ever invoke `applyPresetsToDocument` outside the normal request path.

## Query rendering

After preset application, `buildQueryString` (in `connector/remoteschema/execute.go`) renders the operation + fragments to a GraphQL string using `gqlparser/formatter`. There's no clever rewriting here: whatever the planner stripped from the operation is already gone, whatever phantom fields the planner injected are already in, and presets have been applied. The connector just serialises and sends.

## HTTP request

`httpClient.do` (`http.go:89`) is the single send path. Header precedence is **lowest → highest** in the order applied:

1. Forwarded client headers (`applyClientHeaders`, only if `forward_client_headers: true`).
2. Session variables (`x-hasura-*` plus `x-hasura-role`).
3. `Content-Type: application/json`.
4. Statically configured headers (from `headers:` in metadata).

So statically configured values win over session, session wins over forwarded client headers. This is intentional: an operator's configured `Authorization` header should not be overridden by the caller.

### Client-header forwarding rules

`applyClientHeaders` (`http.go:56`) implements Hasura-compatible forwarding:

- **Dropped**: `Content-Length`, `Content-Md5`, `User-Agent`, `Host`, `Origin`, `Referer`, `Accept`, `Accept-Encoding`, `Accept-Language`, `Accept-Datetime`, `Cache-Control`, `Connection`, `Dnt`, `Content-Type`, `Transfer-Encoding`. The full list lives in `clientHeadersIgnored`.
- **Renamed**: `Host` → `X-Forwarded-Host`, `User-Agent` → `X-Forwarded-User-Agent`, `Origin` → `X-Forwarded-Origin`.
- **Suppressed**: any header starting with `x-hasura-` (case-insensitive). These are sent separately as session variables, not as client headers.

### The `HTTPDoer` seam

`HTTPDoer` is the interface that wraps `*http.Client`. Production callers pass `nil` to `New` and get a default `*http.Client{Timeout: ...}`; tests pass a mock generated by `mockgen`. The interface is exported only because the mock subpackage imports it; nothing else outside `connector/remoteschema/` constructs a `Connector` directly.

## Response handling

`executeRemoteQuery` (in `connector/remoteschema/execute.go`) decodes the JSON body into `graphQLResponse{Data, Errors}`. Two paths:

1. **No errors** — return `data` and `nil`. Common path.
2. **Errors present** — return `data` (which may have partial fields) *and* a `*GraphQLError` wrapping `gqlResp.Errors`. The controller's `executeConnectors` (in `controller/resolve.go`) type-asserts this error and merges the structured remote errors into the response.

Partial responses matter: a GraphQL server is allowed to return `{"data": {...partial...}, "errors": [...]}`, and the controller must preserve both.

JSON parsing uses `encoding/json/v2` with `AllowDuplicateNames(true)` and `AllowInvalidUTF8(true)` to maximise compatibility with looser remote servers.

## Cross-connector relationships

The connector participates in remote relationships in two roles:

- **As source** (rs→db). Detected at planning time by `controller.buildRSRelationships` in `controller/controller.go` from the metadata's `remote_schemas[].remote_relationships[]`. The planner strips the relationship fields from the operation before the connector ever sees it (via the AST transformer with `relationshipLookup` populated from `IsRemote=true` rs→db entries). The connector executes the clean operation; the resolver then issues a follow-up DB query and stitches.
- **As target** (db→rs). The schema resolver (`controller/resolver/schema_resolver.go`) issues aliased fields against the connector. These come into `Execute` as a regular GraphQL operation — the connector does not need to know it was generated by the resolver.

Response handling has one important relationship-specific exception: root-field execution goes through `executeConnectors`, which can merge partial connector data with structured GraphQL errors field-by-field. Relationship lookups go through `RemoteRelationshipResolver.executeAndStitch`; when the target connector returns an error, it intentionally discards any returned lookup data instead of stitching it, because parent-row stitching requires a complete lookup set.

`Connector.GetTypeName(identifier)` is called by the composer/resolver to resolve a remote root-field name (e.g. `countries`) to its base return type name (e.g. `Country`). The lookup goes through the admin schema, which is always populated from live introspection.

## SDL conversion details

`convertToGraphSchema` (in `connector/remoteschema/schema.go`) lowers gqlparser's `*ast.Schema` to `graph.Schema` — the same intermediate representation the SQL schema generator targets. This is what lets `connector/composer` and `connector/schemamerge` merge remote and local schemas uniformly.

Builtin types (`String`, `Int`, `Float`, `Boolean`, `ID`, and the `__*` introspection types — list in `builtin_types.go:builtinTypes`) are skipped. Fields whose name starts with `__` are also filtered (`convertFields`); the schema-merge stage adds the standard introspection wiring back later.

## Failure modes worth knowing

| Failure | Where | Handled by |
|---|---|---|
| Bad URL in metadata | `meta.Definition.URL.Resolve()` | `New` returns error → controller fails reload |
| Endpoint unreachable at init | `introspectRemoteSchema` | `New` returns error → controller fails reload |
| SDL parse error for a role | `parseSDL` → `gqlparser.LoadSchema` | `buildRoleSchemas` returns error → role unusable |
| Non-200 response | `httpClient.do` | Wrapped error with status code + body |
| Remote returns `errors` array | `executeRemoteQuery` | `*GraphQLError` returned with data; controller merges |

## File reference

| File | Purpose |
|---|---|
| `connector/remoteschema/connector.go` | `Connector`, `New`, factories, `Execute` |
| `connector/remoteschema/introspect.go` | Live introspection query, conversion to `graph.Schema` |
| `connector/remoteschema/schema.go` | SDL parsing, `@preset` extraction, conversion to `graph.Schema` |
| `connector/remoteschema/descriptions.go` | Per-role description inheritance and restricted types |
| `connector/remoteschema/builtin_types.go` | Builtin and introspection type filter |
| `graph/prune.go` | Unreachable-type pruning |
| `connector/remoteschema/execute.go` | `applyPresetsToDocument`, operation and fragment cloning, query rendering, HTTP request |
| `connector/remoteschema/http.go` | `httpClient`, header precedence, client-header forwarding, `HTTPDoer` |
| `connector/remoteschema/errors.go` | `GraphQLError` for partial responses with errors |
| `controller/controller.go:buildRSRelationships` | Lower rs→db metadata to planner shape |
| `controller/resolver/schema_resolver.go` | db→rs resolution (aliased fields) |

## See also

- [remote-relationships.md](./remote-relationships.md) — full mechanics of resolver dispatch.
- [customization.md](./customization.md) — how a remote schema's `definition.customization` (namespacing, type renaming) is applied and reversed.
- `docs/user/remote-schema.md` — operator-facing metadata reference.
- `connector/remoteschema/connector.go` package godoc — short summary of the package's role.
