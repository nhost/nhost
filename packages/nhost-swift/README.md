# Nhost Swift SDK

Use the `Nhost` module to sign users in, run GraphQL queries and mutations,
manage files, and call serverless functions from Swift. The SDK supports
Swift 6 on iOS 15, macOS 12, tvOS 15, watchOS 8, and Linux.

## Installation

In Xcode, add `packages/nhost-swift` from a checkout of this repository as a
local package and select the `Nhost` library. With Swift Package Manager, add
the dependency to your app's `Package.swift`:

```swift
// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "MyApp",
    platforms: [.iOS(.v15), .macOS(.v12), .tvOS(.v15), .watchOS(.v8)],
    dependencies: [
        .package(path: "../nhost/packages/nhost-swift"),
    ],
    targets: [
        .target(
            name: "MyApp",
            dependencies: [
                .product(name: "Nhost", package: "nhost-swift"),
            ]
        ),
    ]
)
```

## Quick start

Create one client with your project's subdomain and region:

```swift
import Foundation
import Nhost

let nhost = createClient(
    NhostClientOptions(
        subdomain: "my-project",
        region: "eu-central-1"
    )
)
```

In an `async throws` context, pass `email` and `password` from your sign-in form.
The client stores the session and attaches the access token to the profile
request. For an [unsigned macOS executable](#unsigned-macos-executables),
configure session storage before signing in.

```swift
let signIn = try await nhost.auth.signInEmailPassword(
    body: AuthSignInEmailPasswordRequest(email: email, password: password)
)

if signIn.body.session != nil {
    let profile = try await nhost.auth.getUser()
    print(profile.body.displayName)
} else if signIn.body.mfa != nil {
    print("Enter your authenticator code")
}
```

## Modules and documentation

See the [Swift SDK reference](https://docs.nhost.io/reference/swift/nhost-swift/main)
for client options and examples. The [API reference](https://docs.nhost.io/reference/swift/nhost-swift/api/client)
lists the public declarations and links to parameter and return types.

| Module | Examples |
| --- | --- |
| [Auth](https://docs.nhost.io/reference/swift/nhost-swift/auth) | Sign-up, MFA, provider redirects, PKCE, and sign-out |
| [Functions](https://docs.nhost.io/reference/swift/nhost-swift/functions) | JSON, text, and binary responses |
| [GraphQL](https://docs.nhost.io/reference/swift/nhost-swift/graphql) | Typed queries, mutations, and partial results |
| [GraphQL cache](https://docs.nhost.io/reference/swift/nhost-swift/graphql-cache) | Offline reads, stale while revalidate, and invalidation |
| [Storage](https://docs.nhost.io/reference/swift/nhost-swift/storage) | Multipart uploads, streaming from disk, and conditional downloads |
| [Sessions](https://docs.nhost.io/reference/swift/nhost-swift/session) | Session changes, Keychain access, and app extensions |
| [Fetch](https://docs.nhost.io/reference/swift/nhost-swift/fetch) | Middleware, bounded responses, errors, and test transports |

## Create a client

Use `createClient()` for the default local Nhost URLs. For custom deployments,
override individual service URLs:

```swift
let local = createClient(
    NhostClientOptions(
        authURL: URL(string: "http://localhost:1337/v1")!,
        storageURL: URL(string: "http://localhost:1337/v1/storage")!,
        graphqlURL: URL(string: "http://localhost:1337/v1/graphql")!,
        functionsURL: URL(string: "http://localhost:1337/v1/functions")!,
        defaultHeaders: ["x-app-version": "1.0.0"],
        role: "user"
    )
)
```

Use `createClient` for app clients with automatic session refresh and token
attachment. Use `createNhostClient` when you want the generated clients without
session middleware; its configured `sessionStore` remains available for explicit
operations. Use `createServerClient` only in trusted/server-style code with an
explicit coupled session configuration.

The SDK-created default transport disables Foundation's shared cookie and
credential stores, as well as URL caching, so those process-wide values are not
automatically persisted or replayed across SDK requests. Explicit `Authorization`
and `Cookie` headers still work. Supplying `URLSessionTransport(session:)` through
a client's `transport` option is an explicit opt-in to the injected session's
cookie, credential-challenge, and caching configuration.

On Apple platforms, use `BoundedURLSessionTransport(maximumResponseBytes:)`
for sensitive requests with in-memory bodies. It requires HTTPS, refuses
redirects, sets `Cache-Control: no-store`, and uses an ephemeral session without
shared stores. It checks both the declared length and the bytes received.
You can set request and resource timeouts, restrict successful MIME types, and
discard non-2xx bodies while retaining their status and headers. Keep error
bodies for Auth so the SDK can identify typed refresh errors. Use
`NhostUploadFile.data` rather than a file source with this transport.
For private GraphQL data, also use a network-only request or a client without
a GraphQL cache. Transport settings do not control that separate cache.

## Auth and sessions

Generated Auth methods return `NhostResponse<T>`, preserving status and headers
alongside the decoded body. Request header names are canonicalized to lowercase;
response dictionaries preserve transport-provided spelling, so use
`response.header(named:)` for HTTP-compliant case-insensitive lookup.

Unlike the [sign-in example](#quick-start), the following example creates an
account. If email verification is required, Auth can return a successful
response without a session.

```swift
let email = "ada-\(UUID().uuidString.lowercased())@example.com"
let password = UUID().uuidString

let signUp = try await nhost.auth.signUpEmailPassword(
    body: AuthSignUpEmailPasswordRequest(
        email: email,
        password: password,
        options: AuthSignUpOptions(
            displayName: "Ada Lovelace",
            metadata: ["favoriteNumber": .number(7)]
        )
    )
)

let session = signUp.body.session
if let session {
    print("Access token expires in \(session.accessTokenExpiresIn)s")
}

let stored = try await nhost.getUserSession()
let defaultRole = stored?.decodedToken.hasuraClaims?["x-hasura-default-role"]?.stringValue
let userID = session?.user?.id ?? ""
```

`createClient` stores sessions returned by Auth. Before ordinary service
requests it refreshes tokens within 60 seconds of expiry by default and adds
`Authorization: Bearer <token>` unless the request already has that header.
Use `try await nhost.refreshSession()` to check explicitly or pass
`marginSeconds: 0` to force refresh. The call returns `nil` only when no
session is stored and otherwise returns the current or rotated session. Session
storage/coordination failures, cancellation, non-transient Auth failures, and
refresh failures for an expired access token throw and prevent the downstream
request from being sent. A transient failure may use the current access token
only while that token remains unexpired.

Refresh-token rotation and persistence run under the session transaction. The
SDK retries transport failures, HTTP 408, and HTTP 5xx once. HTTP 429 is retried
only when its case-insensitive `Retry-After` delay is at most one second. Only a
decoded Auth `invalid-refresh-token` response may clear the exact rejected
credential; stale or unrelated errors do not clear a replacement session. If
Auth rotates a token but the SDK cannot prove that the new session was persisted,
refresh throws `SessionRefreshError.persistenceAfterRotation` and the user must
reauthenticate.

Cancelling a caller stops its wait. If a managed token exchange has already
started, the SDK keeps the session lock until the exchange and any conditional
write finish. This also applies to a direct managed `auth.refreshToken` call.
Queued refreshes recheck the session under the lock. Overlapping forced
refreshes can reuse a new, unexpired credential. A later force still rotates.
Cancellation doesn't guarantee that the server received the request, or
that the process will live long enough to persist the response.

For `FetchError.http`, check `NhostHTTPError.origin` alongside `status`.
An HTTP failure from automatic refresh or `refreshSession` has the
`.sessionRefresh` origin. A regular request has the `.request` origin, even
if the server returns the same status and body. A status alone doesn't tell
you whether a refresh token is invalid.

For `FetchError.transport`, match `.transport(let message, let urlErrorCode)`.
The default transport supplies the Foundation `URLError.Code` when available.
Custom transports can still use `.transport(message)` without a code.
Cancellation throws `CancellationError` instead.

**Migration:** The transport case now has two associated values. Update
`case .transport(let message)` to `case .transport(let message, _)`.
Checks such as `if case .transport = error` need no change. When passing the
constructor as a function, specify its type: `(String) -> FetchError`.

## GraphQL

GraphQL accepts raw query strings, optional variables, and an optional operation
name. Decoding uses a neutral `JSONDecoder` by default so user response models do
not inherit REST date-decoding behavior unless you opt in.

```swift
struct UserRow: Decodable, Sendable {
    let id: String
    let displayName: String
}

struct UsersData: Decodable, Sendable {
    let users: [UserRow]
}

let users = try await nhost.graphql.request(
    UsersData.self,
    query: """
    query Users($limit: Int!) {
      users(limit: $limit) { id displayName }
    }
    """,
    variables: ["limit": .number(10)],
    operationName: "Users"
)

print(users.body.data?.users ?? [])
```

Mutations use the same API:

```swift
struct UpdatedUser: Decodable, Sendable {
    let id: String
    let displayName: String
}

struct UpdateUserData: Decodable, Sendable {
    let updateUser: UpdatedUser?
}

let updated = try await nhost.graphql.request(
    UpdateUserData.self,
    query: """
    mutation UpdateDisplayName($id: uuid!, $displayName: String!) {
      updateUser(pk_columns: { id: $id }, _set: { displayName: $displayName }) {
        id
        displayName
      }
    }
    """,
    variables: ["id": .string(userID), "displayName": .string("Ada King")],
    operationName: "UpdateDisplayName"
)

print(updated.body.data?.updateUser?.displayName ?? "")
```

If a GraphQL response contains `errors`, the client throws
`GraphQLExecutionError` with status, headers, raw body, decoded errors, and any
partial `data` value.

### Persistent GraphQL response caching

The GraphQL cache is an opt-in, persistent cache of complete raw query response
bodies. It is not a normalized entity cache: overlapping queries are independent,
and mutations and subscriptions are never cached or invalidated automatically.
Use this configuration **instead of** the quick start client. Sign in and run
the following examples on this same client. Calls without a cache policy stay
`.networkOnly`: they neither read nor populate the GraphQL cache.

```swift
let nhost = createClient(
    NhostClientOptions(
        subdomain: "my-project",
        region: "eu-central-1",
        graphqlCache: GraphQLCacheConfiguration()
    )
)
```

The default file store is created lazily. Merely configuring it, or making a
`.networkOnly` request, does not initialize the cache, consult the clock, or emit
cache diagnostics. You can customize `freshnessTTL`, `staleIfErrorInterval`,
`maximumTotalBytes`, `maximumEntryBytes`, `maximumEntries`, `directoryURL`,
`fileProtection`, `purgePreviousScopeOnSignOut`, `store`, `scopeResolver`, and a
privacy-sanitized `diagnosticObserver`.

Default values are:

| Setting                                                      | Default                                |
| ------------------------------------------------------------ | -------------------------------------- |
| Freshness TTL                                                | 5 minutes                              |
| Additional stale-if-error interval                           | 24 hours after the fresh period        |
| Total size                                                   | 50 MiB                                 |
| Per-entry size                                               | 5 MiB                                  |
| Entry count                                                  | 1,000                                  |
| Apple file protection                                        | `completeUntilFirstUserAuthentication` |
| Purge previous managed scope on sign-out/session replacement | enabled                                |

Freshness is measured from the last successful write, not last access. An entry
is fresh at `age <= freshnessTTL`, and stale fallback is allowed at
`freshnessTTL < age <= freshnessTTL + staleIfErrorInterval`. Clock rollback
clamps age to zero and reports a sanitized diagnostic.

#### Single-response policies

Select behavior per request with `GraphQLCacheRequestOptions`; `namespace` and
`tags` add invalidation/key dimensions but can never replace authorization,
endpoint, operation, query, or variables isolation.

| Policy          | Behavior                                                                                                          |
| --------------- | ----------------------------------------------------------------------------------------------------------------- |
| `.networkOnly`  | Always uses the network; this is the default.                                                                    |
| `.cacheOnly`    | Reads the exact cached response within the configured fresh-plus-stale window; never uses the network.           |
| `.cacheFirst`   | Uses a fresh cached response, otherwise makes a network request and caches an eligible success best-effort.      |
| `.networkFirst` | Makes a network request first; uses fresh-or-stale cache only for `FetchError.transport`.                        |

For example, if a client configures a 5-minute freshness TTL and a **7-day
additional stale interval**:

| Age since last write | `.cacheOnly` without `maximumAge` | `.cacheOnly` with `maximumAge: 300` |
| -------------------- | ---------------------- | ----------------------------------- |
| 2 minutes            | Returns it             | Returns it                          |
| 1 day                | Returns it             | Throws `GraphQLCacheError.expired`   |
| 8 days               | Throws `GraphQLCacheError.expired` | Throws `GraphQLCacheError.expired` |

`maximumAge` is an optional number of seconds since the last successful write.
It can require a newer entry (for example, `maximumAge: 300` means at most five
minutes old), but **cannot extend** the configured fresh-plus-stale window.
Negative or non-finite values are invalid. The cache key still requires the
same query, variables, namespace, tags, and protected user scope. `.cacheOnly`
never contacts the server, even when the cache misses or expires. Despite the
name `staleIfErrorInterval`, no network error is required for `.cacheOnly` to
read an entry within that window. To get current data afterward, issue a separate
network request or use `staleWhileRevalidate`. The SDK defaults are 5 minutes
fresh plus 24 hours stale unless the client configures different intervals.

```swift
let cachedUsers = try await nhost.graphql.request(
    UsersData.self,
    query: """
    query Users($limit: Int!) {
      users(limit: $limit) { id displayName }
    }
    """,
    variables: ["limit": .number(10)],
    operationName: "Users",
    cacheOptions: GraphQLCacheRequestOptions(
        policy: .cacheFirst,
        namespace: "people",
        tags: ["profile"]
    )
)

let offlineUsers = try await nhost.graphql.request(
    UsersData.self,
    query: """
    query Users($limit: Int!) {
      users(limit: $limit) { id displayName }
    }
    """,
    variables: ["limit": .number(10)],
    operationName: "Users",
    cacheOptions: GraphQLCacheRequestOptions(
        policy: .cacheOnly,
        namespace: "people",
        tags: ["profile"]
    )
)

print(cachedUsers.body.data?.users ?? [])
print(offlineUsers.body.data?.users ?? [])
```

`.cacheOnly` throws `GraphQLCacheError` for an unconfigured cache, a miss,
an expired or decoder-incompatible entry, an ineligible operation, key/scope
or configuration failure, store failure, or authorization scope change. A mutation,
subscription, malformed document, or ambiguous multi-operation document is
ineligible. Network-capable policies bypass caching for ineligible operations or
an unavailable cache setup and retain legacy network behavior.

`.networkFirst` never serves fallback for cancellation, HTTP responses (including
401/403), invalid responses, encoding/decoding failures, or
`GraphQLExecutionError`; only `FetchError.transport` is eligible. A cache miss
or store failure preserves the original transport error. Cancellation and a
confirmed authorization change take precedence during fallback. Cache reads
re-decode the raw body with the decoder supplied to the current call. An
incompatible entry is evicted; recoverable policies continue to the network.

Only conservatively selected GraphQL queries can be written. A response is
persisted only after a 2xx response, no GraphQL execution errors, and successful
caller-model decoding. Exact query UTF-8 and canonical variables are keyed, so
query whitespace changes and absent versus present-empty variables remain
distinct. Non-2xx decodable envelopes and partial GraphQL error responses preserve
the normal API behavior but are not cached.

#### Stale while revalidate

`staleWhileRevalidate` is a network-capable stream. With caching enabled it can
emit one fresh-or-stale `.cached` value immediately, performs exactly one refresh,
and then emits `.fresh`. With no eligible cached value it emits only `.fresh`.
The refresh error is delivered unchanged after any cached emission. Passing
`.networkOnly`, using an unconfigured/opaque-fetch client, or selecting an
ineligible operation produces one uncached fresh network value; `.cacheOnly`
does not suppress the refresh performed by this separate streaming API. Use a
single-response `request` with `.cacheOnly` for a read without network I/O.

Each emission includes `GraphQLCacheMetadata`: source, creation and last-write
times, age, expiry state, stored HTTP status, and a sanitized persistence outcome
(`stored`, `notAttempted`, `skipped`, or `failedAndReported`). Cancelling the
consumer task cancels the producer, prevents later emissions, and prevents a
cache commit when cancellation is observed before the atomic file replacement.
A commit that already reached that atomic point cannot be undone retroactively.

A SwiftUI `.task` automatically cancels its stream consumption when the view
disappears:

```swift
struct CachedUsersView: View {
    struct CachedUser: Decodable, Sendable {
        let id: String
        let displayName: String
    }

    struct CachedUsersData: Decodable, Sendable {
        let users: [CachedUser]
    }

    let graphql: GraphQLClient
    @State private var users: [CachedUser] = []
    @State private var errorMessage: String?

    var body: some View {
        List(users, id: \.id) { user in
            Text(user.displayName)
        }
        .overlay {
            if let errorMessage { Text(errorMessage) }
        }
        .task {
            do {
                for try await result in graphql.staleWhileRevalidate(
                    CachedUsersData.self,
                    query: "query Users { users { id displayName } }",
                    operationName: "Users",
                    cacheOptions: GraphQLCacheRequestOptions(
                        policy: .cacheFirst,
                        namespace: "people"
                    )
                ) {
                    switch result {
                    case let .cached(response, _), let .fresh(response, _):
                        users = response.body.data?.users ?? []
                    }
                }
            } catch is CancellationError {
                // View disappearance cancelled the refresh.
            } catch {
                errorMessage = error.localizedDescription
            }
        }
    }
}
```

#### Authorization isolation and middleware

Every cache key protects the endpoint, selected operation/name, exact query,
variables, and authorization context. Managed-session isolation includes the
user, stable token claims (all claims except top-level `iat` and `exp`), effective
role, and Hasura session variables. Explicit `Authorization`, admin secret,
admin role/session variables, and other protected/vary headers are isolated too.
Admin-context queries are cacheable when scope derivation succeeds, but admin
credentials must never be shipped in an untrusted app.

A token refresh can return the same Hasura roles in a different order. The
SDK ignores the order of role names in `x-hasura-allowed-roles` when comparing
managed sessions. It preserves the order in the decoded token. Adding or
removing a role, changing the default role, or reordering another claim's
array still changes the cache scope.

Effective role precedence is: per-call `x-hasura-role`, admin-session role,
`defaultHeaders["x-hasura-role"]`, configured `role`, then the token default
role. Header names are matched case-insensitively. If authorization state changes
while a cache-enabled read, request, or stream is in flight, it fails closed with
`GraphQLCacheError.authorizationScopeChanged`; the mismatched response is not
returned, emitted, or persisted. Diagnostics distinguish a final-header mismatch
(`protectedRequestStateChanged`) from a session epoch/fingerprint mismatch
(`sessionAuthorizationChanged`). If the current session snapshot temporarily
cannot be read, the SDK does not report a confirmed scope change: cache-only
throws `GraphQLCacheError.unavailableScope`, while network-capable APIs return the
successful network response without persisting it and report an
`unavailableScope` diagnostic.

Custom middleware makes cache association unavailable unless
`GraphQLCacheConfiguration.scopeResolver` returns a
`GraphQLCacheCustomScope`. The resolver is preflight-only: its identifier and
exact protected/vary header expectations augment mandatory SDK dimensions, and
the SDK verifies them against the final request. Returning `nil` bypasses caching;
a resolver cannot replace SDK-derived isolation. Final request association also
requires exactly one matching terminal POST. Synthetic responses, extra terminal
calls, or URL/body/method rewrites keep the legacy network result but skip cache
association and report a sanitized diagnostic.

`GraphQLClient(url:fetch:)` and `GraphQLClient(baseURL:fetch:)` take opaque fetch
closures whose final request cannot be verified, so they remain network-only and
cannot be made cacheable by a resolver. Use the transport-and-middleware
initializer or an Nhost client factory for caching. Offline reads do not execute
session refresh or arbitrary middleware. Custom session backends are re-read,
but the SDK cannot observe a complete out-of-band A→B→A session transition that
occurs entirely between two SDK reads.

By default, managed sign-out, password change, `clearSession`, or a semantic user
or claims replacement queues best-effort deletion of the previous protected
scope and all user-associated scopes. Stable token refreshes that only change
`iat`/`exp` do not purge. Set `purgePreviousScopeOnSignOut: false` to disable this
hygiene. Authorization isolation never depends on deletion succeeding.

#### Invalidation and pruning

Use `client.graphql.cache` for explicit management. Every non-`nil` field is
combined with logical AND; an empty filter removes every entry in that store.
`createdAtOrBefore` and `lastSuccessfulWriteAtOrBefore` are inclusive and do not
use last access. `invalidate` returns the number removed, while `prune` applies
configured count and byte limits immediately. Explicit management and
`.cacheOnly` surface store failures rather than hiding them.

`.current` targets the protected scope derived for a synthetic
`query NhostCacheScope { __typename }` request with no per-call headers. It
matches resolver-augmented entries only when the resolver's augmentation is
stable for that synthetic current-scope context. For request-varying grouping,
use a stable namespace or tag filter, or use `.user(id)` to target every
managed-session role/claims scope associated with that user. The SDK hashes the
supplied Nhost user ID internally; `.user(id)` does not match anonymous,
explicit-authorization, or admin entries. Add an endpoint or another facet when
you want a narrower deletion.

```swift
let removedEntries = try await nhost.graphql.cache.invalidate(
    GraphQLCacheInvalidationFilter(
        endpoint: nhost.serviceURLs.graphql,
        scope: .user(userID),
        operationName: "Users",
        namespace: "people",
        tag: "profile"
    )
)

try await nhost.graphql.cache.prune()
print("removed \(removedEntries) cached user queries")
```

#### Persistence and privacy

The default store persists the raw GraphQL response body, original 2xx status,
an optional validated `application/json` or
`application/graphql-response+json` content type, timestamps used for freshness
and LRU, sizes/counts, and opaque SHA-256 keys/facets. It does **not** persist raw
access tokens, admin secrets, claims objects, user IDs, queries, variables,
endpoints, operation names, namespaces, tags, or arbitrary response/request
headers in metadata. A custom `GraphQLCacheStore` still receives raw response
body bytes, so apply equivalent privacy controls in custom implementations.

Cached GraphQL bodies can contain sensitive personal or application data. The
cache directory is excluded from backups and defaults to Apple file protection,
but cache-directory placement, backup exclusion, file protection, and hashed
metadata are **not encryption**. Choose cacheable queries conservatively and do
not treat this cache as a credential store. File protection is a portability
no-op where the platform does not provide it.

The cache is bounded and LRU-pruned; operating systems may evict cache-directory
content, and uninstalling an app normally removes its sandboxed cache. Neither is
a secure-erasure guarantee, especially when a custom directory or custom store
is used. Same-process clients for one canonical directory share serialization
and conflicting configurations fail closed. The file-cache contract is
single-process: a main app, widget, share extension, XPC service, or server
worker is a separate process and must use a distinct `directoryURL` (for
example, separate `app-cache` and `widget-cache` App Group subdirectories).
The store enforces this contract with a nonblocking advisory lock held for the
shared backend's lifetime. A second process receives
`GraphQLCacheError.directoryOwnedByAnotherProcess` from `.cacheOnly` and
explicit cache management; network-capable policies bypass the unavailable
cache and report a privacy-sanitized diagnostic. The lock is a correctness
guard for cooperating SDK clients, not a security boundary. Its hidden lock
file can remain after a crash and must not be deleted while a backend is live;
the kernel lock, not file presence, represents ownership. The cache also does
not provide encrypted bodies, normalized entities, mutation-driven
invalidation, or request coalescing.

## Storage

Storage upload and download methods are generated from the Storage OpenAPI spec.
Binary downloads return `Data`.

```swift
let fileData = Data("hello from Swift".utf8)

let upload = try await nhost.storage.uploadFiles(
    body: StorageUploadFilesBody(
        bucketId: "default",
        metadata: [
            StorageUploadFileMetadata(
                name: "hello-swift.txt",
                metadata: ["source": .string("swift-sdk")]
            ),
        ],
        file: [fileData]
    )
)

let fileID = upload.body.processedFiles[0].id
let download = try await nhost.storage.getFile(id: fileID)
print(String(decoding: download.body, as: UTF8.self))

_ = try await nhost.storage.deleteFile(id: fileID)
```

Storage errors are surfaced as `FetchError.http(NhostHTTPError)`, preserving the
HTTP status, headers, raw response body, decoded JSON body when available, and
extracted error messages.

### Streaming uploads

For large files, use the streaming variant of `uploadFiles`: `.fileURL` sources
are assembled into a temporary multipart file and streamed from disk, so the
file is never fully loaded into memory. Sources passed as `.data` use the same
in-memory path as the generated method — give the SDK bytes and it works in
memory; give it a file URL and it streams. Given a `movieURL` pointing at a
file on disk:

```swift
let streamedUpload = try await nhost.storage.uploadFiles(
    bucketId: "default",
    files: [
        .fileURL(movieURL, metadata: ["source": .string("swift-sdk")]),
    ]
)

_ = try await nhost.storage.deleteFile(id: streamedUpload.body.processedFiles[0].id)
```

> **Memory note:** downloads (and `.data` uploads) are still fully buffered in
> memory; streaming downloads via `URLSession.bytes(for:)`/`download(for:)` are
> a planned follow-up.

## Functions

Use `fetch` for arbitrary methods and raw bodies, or `post` for JSON request
bodies. Responses are decoded by content type: JSON into your `Decodable` type,
`text/*` into `String`, and everything else into `Data`. (`/helloworld` and
`/echo` are the functions deployed in the package-local dev backend.)

```swift
struct HelloResponse: Decodable, Sendable {
    let message: String
}

let hello = try await nhost.functions.post(
    HelloResponse.self,
    path: "/helloworld"
)

if case let .json(body) = hello.body {
    print(body.message)
}

struct EchoRequest: Encodable, Sendable { let message: String }

let echo = try await nhost.functions.post(
    JSONValue.self,
    path: "/echo",
    body: EchoRequest(message: "Hi")
)

print(echo.body.json?["body"]?["message"]?.stringValue ?? "")
```

Non-2xx Functions responses throw `FunctionsHTTPError` with status, headers,
raw body, decoded text/JSON/data body, and extracted messages.

## Session storage and coordination

`SessionManagementConfiguration` always couples persistence, coordination, and
its session-acquisition policy. On Apple platforms the default configuration uses
a private Keychain account scoped by a stable SHA-256 digest of the resolved Auth
origin and base path. Clients for different projects therefore cannot read or
replace each other's default session. Independently created clients for the same
resolved Auth base share the same process-local coordinator. On platforms without
Keychain, the private default is memory-backed.

SDK versions before origin scoping wrote one unscoped `default.nhostSession`
Keychain item whose owning project cannot be inferred safely. When that item is
present and the new origin-scoped item is absent, the default
`.requireExplicitDecision` policy preserves it and throws
`KeychainSessionStorageError.legacyDefaultSessionMigrationRequired` rather than
attaching it to a potentially wrong origin or silently treating the user as
signed out. After confirming which project owned that session, construct the
configuration with `legacyDefaultSessionMigration: .migrateToCurrentAuthOrigin`;
the SDK atomically changes the item's Keychain account instead of copying and
deleting it. Select `.ignore` only to leave the legacy item untouched and start
that client without it. Never enable migration for multiple candidate projects.

Keychain session replacement updates the existing item atomically, including its
accessibility, and reads never modify the item except for the explicitly selected
legacy account migration. If stored data is corrupt, reads throw
`KeychainSessionStorageError.decoding` and protected requests fail closed.
Recover explicitly with `client.clearSession()` and authenticate again, or by a
later successful session write, which atomically overwrites the corrupt item.

### Unsigned macOS executables

The secure macOS default uses the data-protection Keychain and requires a signed
process with a Keychain/application-identifier entitlement. An unsigned or
ad-hoc-signed SwiftPM CLI, test runner, or server process normally lacks that
entitlement, so its first Keychain operation fails with OSStatus `-34018`. The
resulting localized error explains the required configuration; the SDK never
silently falls back to weaker storage.

For an unsigned CLI that does not share sessions through a Keychain access
group, explicitly opt into the legacy file-based login Keychain. That macOS
Keychain domain ignores `accessibility` and `accessGroup`; signed applications
should keep the secure `useDataProtectionKeychain: true` default instead.

```swift
#if os(macOS) && canImport(Security)
let cliSessions = SessionManagementConfiguration.processLocal(
    storage: KeychainSessionStorageBackend(
        options: KeychainSessionStorageOptions(
            useDataProtectionKeychain: false
        )
    )
)

let cliNhost = createClient(
    NhostClientOptions(
        subdomain: "my-project",
        region: "eu-central-1",
        sessionManagement: cliSessions
    )
)
print(cliNhost.serviceURLs.auth)
#endif
```

For `createServerClient`, pass the same backend through
`SessionManagementConfiguration.server(storage:)` so server acquisition remains
disabled.

Use `.processLocal(storage:)` for tests or custom persistence that is not shared
across processes. Server clients require `.server(storage:)` (or its explicit
coordinator overload), which coordinates response persistence and clearing but
disables automatic refresh.

```swift
actor SessionBox {
    private var session: StoredSession?

    func get() -> StoredSession? { session }
    func set(_ value: StoredSession) { session = value }
    func remove() { session = nil }
}

let box = SessionBox()
let sessionStorage = CustomSessionStorageBackend(
    get: { await box.get() },
    set: { await box.set($0) },
    remove: { await box.remove() }
)

let serverClient = createServerClient(
    NhostServerClientOptions(
        authURL: URL(string: "https://auth.example.com/v1")!,
        storageURL: URL(string: "https://storage.example.com/v1")!,
        graphqlURL: URL(string: "https://graphql.example.com/v1")!,
        functionsURL: URL(string: "https://functions.example.com/v1")!,
        sessionManagement: .server(storage: sessionStorage)
    )
)
```

`createServerClient` does not add automatic refresh middleware. It updates and
attaches sessions from the custom storage you provide, which is useful for
trusted contexts that already control the session lifecycle.

### Shared Apple app and extension sessions

Use the throwing shared factory only with an access group and App Group present
in every participating target's signed entitlements. The factory validates that
identifiers are nonempty and expanded, verifies the current macOS process has
the requested App Group entitlement, resolves the App Group container, and
fails without falling back to private Keychain or memory storage. The lock file
name is derived automatically from the canonical Keychain item identity, so
processes using the same service, account, and Keychain domain coordinate on
the same lock. The access group also participates where the selected Keychain
domain honors it; the legacy macOS Keychain ignores access groups.

```swift
#if canImport(Security)
let sharedSessions = try SessionManagementConfiguration.sharedKeychain(
    options: KeychainSessionStorageOptions(
        service: "io.nhost.swift.session",
        accountPrefix: "default",
        accessGroup: "TEAMID.io.example.shared"
    ),
    appGroupIdentifier: "group.io.example",
    acquisitionTimeout: 0.5
)

let sharedNhost = createClient(
    NhostClientOptions(sessionManagement: sharedSessions)
)
print(sharedNhost.serviceURLs.auth)
#endif
```

Unsigned SwiftPM tests prove atomic Keychain and file-lock primitives but cannot
prove entitlement interoperability. A signed host app and extension must verify
on simulator/device that both can open the same access-group item and App Group
container.

### Unreleased source migration

The unreleased loose `NhostClientOptions.sessionStorage` argument is replaced by
`sessionManagement: .processLocal(storage:)` (or `sharedKeychain(...)`). Server
callers replace their required storage argument with
`sessionManagement: .server(storage:)`; the unused server refresh-margin
argument was removed. There is intentionally no deprecated compatibility bridge.

`AuthUser.metadata` is now optional. Auth can return `null` for anonymous users.
Use `user.metadata ?? [:]` if your app treats missing metadata as an empty map.

## Security notes

- Never ship `x-hasura-admin-secret` or `AdminSessionOptions` in an iOS, macOS,
  tvOS, watchOS, browser, or other untrusted client app. Admin-secret access is
  for trusted server-side code and tests only.
- Access tokens and refresh tokens are credentials. Do not log them, include
  them in crash reports, or store them in plain text. Prefer the default
  Keychain storage on Apple platforms or a custom encrypted store in server
  environments.
- `createServerClient` requires explicit session management because sharing a
  process-wide session store between users can leak tokens across requests.
  Create scoped storage and coordination per request/user.
- GraphQL and Functions response decoders are intentionally neutral by default.
  Pass `decoder: { NhostJSON.restDecoder }` only when your own response model is
  known to use the generated REST date format.

## Build and test the SDK

From the repository root, run the Linux Nix check or use the Swift dev shell
for a direct build and unit tests. Apple CI also builds each Apple destination.

```sh
make -C packages/nhost-swift check
nix develop .#nhost-swift -c swift build --package-path packages/nhost-swift
nix develop .#nhost-swift -c swift test --package-path packages/nhost-swift --disable-swift-testing --filter NhostTests
```

## Integration tests

The tests in `Tests/NhostIntegrationTests` create users, change credentials,
and upload and delete files. If another local backend is running, use an
[isolated backend](#run-an-isolated-backend) instead. The default commands
use Docker project `backend` and ports 443 and 5432. `dev-env-down` removes
that project's volumes.

On a host with no other backend, run the same commands as CI:

```sh
nix develop .#nhost-swift -c make -C packages/nhost-swift dev-env-up
nix develop .#nhost-swift -c swift test --package-path packages/nhost-swift --disable-swift-testing --filter NhostIntegrationTests
nix develop .#nhost-swift -c make -C packages/nhost-swift dev-env-down
```

The default local URLs are:

- `https://local.auth.local.nhost.run/v1`
- `https://local.storage.local.nhost.run/v1`
- `https://local.graphql.local.nhost.run/v1`
- `https://local.functions.local.nhost.run/v1`

By default, the tests create unique email/password users automatically. If
`NHOST_SWIFT_TEST_EMAIL` already exists, the suite signs in with
`NHOST_SWIFT_TEST_PASSWORD` and reuses that user. Override URLs or inputs when
testing another Nhost environment:

```sh
NHOST_AUTH_URL=https://<subdomain>.auth.<region>.nhost.run/v1 \
NHOST_STORAGE_URL=https://<subdomain>.storage.<region>.nhost.run/v1 \
NHOST_GRAPHQL_URL=https://<subdomain>.graphql.<region>.nhost.run/v1 \
NHOST_FUNCTIONS_URL=https://<subdomain>.functions.<region>.nhost.run/v1 \
NHOST_SWIFT_TEST_EMAIL=ada@example.com \
NHOST_SWIFT_TEST_PASSWORD=password123 \
NHOST_SWIFT_STORAGE_BUCKET_ID=default \
NHOST_SWIFT_GRAPHQL_QUERY='query { users(limit: 1) { id } }' \
NHOST_SWIFT_FUNCTION_PATH=/echo \
nix develop .#nhost-swift -c swift test --package-path packages/nhost-swift --disable-swift-testing --filter NhostIntegrationTests
```

### Run an isolated backend

From the repository root, enter the SDK shell with `nix develop .#nhost-swift`.
Keep this shell open through cleanup. Check that ports 18443 and 15432 are free
and that no containers, volumes, or networks already use `swift-sdk-test`:

```sh
docker ps -a --format '{{.ID}} {{.Names}} {{.Status}} {{.Ports}}'
docker volume ls --filter name=swift-sdk-test
docker network ls --filter name=swift-sdk-test
```

If anything conflicts, choose another name or ports throughout. Leave the other
backend running. Copy the committed fixture into a fresh directory so the CLI
cannot reuse an existing `.nhost` directory or `.secrets` file. The project name
isolates the Docker network and `--branch` gives the volumes a fixed suffix.

```sh
fixture=$(mktemp -d)
git archive HEAD:packages/nhost-swift/build/backend | tar -xf - -C "$fixture"
cp "$fixture/.secrets.example" "$fixture/.secrets"
sdk_backend() (
  cd "${fixture:?}" || exit 1
  nhost --project-name swift-sdk-test --branch isolated "$@"
)
sdk_backend up --http-port 18443 --postgres-port 15432
```

Before running tests, check the project, mounts, and proxy. Expect only
`swift-sdk-test` containers on `swift-sdk-test_default`, Traefik on 18443,
PostgreSQL on 15432, and volumes `swift-sdk-test_pgdata_isolated` and
`swift-sdk-test_minio_isolated`. The Traefik constraint must select the
`swift-sdk-test` Compose project.

```sh
docker ps --filter label=com.docker.compose.project=swift-sdk-test \
  --format '{{.Names}} {{.Networks}} {{.Ports}}'
docker inspect swift-sdk-test-postgres-1 swift-sdk-test-minio-1 \
  --format '{{.Name}} {{range .Mounts}}{{.Source}} {{end}}'
docker inspect swift-sdk-test-traefik-1 --format '{{json .Config.Cmd}}'
```

Set **all four** URLs. An omitted URL targets port 443. Keep HTTPS enabled for
`BoundedURLSessionTransport` on Apple platforms. Check the routes without
writing data:

```sh
export NHOST_AUTH_URL=https://local.auth.local.nhost.run:18443/v1
export NHOST_STORAGE_URL=https://local.storage.local.nhost.run:18443/v1
export NHOST_GRAPHQL_URL=https://local.graphql.local.nhost.run:18443/v1
export NHOST_FUNCTIONS_URL=https://local.functions.local.nhost.run:18443/v1

curl -fsS "$NHOST_AUTH_URL/healthz"
curl -fsS "$NHOST_STORAGE_URL/version"
curl -fsS -H 'Accept: application/json' "$NHOST_FUNCTIONS_URL/helloworld"
curl -fsS -H 'Content-Type: application/json' \
  -d '{"query":"{ movies(order_by: {title: asc}) { title } }"}' "$NHOST_GRAPHQL_URL"
```

Stop if any check fails. Expect `OK`, a Storage version, `Hello, World!`, and
five fixture movies from `Inception` through `The Matrix`. Only then run:

```sh
swift test --package-path packages/nhost-swift --disable-swift-testing --filter NhostIntegrationTests
```

Even if tests fail, remove only the disposable project and its volumes. Check
that the other backend still has the same container IDs and hasn't restarted.
Exit the SDK shell to discard the URL overrides.

```sh
sdk_backend down --volumes && rm -rf "${fixture:?}"
docker ps --format '{{.ID}} {{.Names}} {{.Status}} {{.Ports}}'
```

## Generated code

Auth and Storage clients under `Sources/Nhost/Generated/` are generated from:

- `services/auth/docs/openapi.yaml`
- `services/storage/controller/openapi.yaml`

Regenerate them with:

```sh
nix develop .#nhost-swift -c ./packages/nhost-swift/gen.sh
```

The Nix check verifies generated output idempotence by regenerating in the build
sandbox and diffing against the committed `Sources/Nhost/Generated` files. Do not
edit generated files by hand.
