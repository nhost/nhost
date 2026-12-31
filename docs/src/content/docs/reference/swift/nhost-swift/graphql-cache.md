---
title: GraphQL response cache in Swift
description: Choose a cache policy per query, read data offline, stream updates, and invalidate stored responses without mixing users or roles.
sidebar:
  label: GraphQL cache
---

Use the cache to show a previous query result while a view refreshes or to read data offline. It stores **whole query responses**, not individual records. Two queries that include the same file have separate entries. Updating the file doesn't update or invalidate either entry.

Caching requires **two choices**: [configure a store](./api/graphql-cache#graphqlcacheconfiguration) on the client and select a policy on the request. The default request policy is still `.networkOnly` after you configure a store. It neither reads nor populates the cache.

## Save a result and read it offline

Create this client **instead of** the [quick start client](./main#quick-start). Sign in on this client if your query requires a session. The example uses the `files` query and assumes the current role can read `name` and sort by `createdAt`.

```swift
import Foundation
import Nhost

let nhost = createClient(
    NhostClientOptions(
        subdomain: "my-project",
        region: "eu-central-1",
        graphqlCache: GraphQLCacheConfiguration()
    )
)

struct Files: Decodable, Sendable {
    struct File: Decodable, Sendable { let name: String }
    let files: [File]
}

let recentFiles = GraphQLRequest(
    query: "query Recent($limit: Int!) { files(limit: $limit, order_by: {createdAt: desc}) { name } }",
    variables: ["limit": .integer(10)],
    operationName: "Recent"
)

let options = GraphQLCacheRequestOptions(
    policy: .cacheFirst, namespace: "library", tags: ["files"]
)
let result = try await nhost.graphql.request(
    Files.self, request: recentFiles, cacheOptions: options
)
print(result.body.data?.files.count ?? 0)
```

On a miss, the SDK fetches the result and tries to save it. A successful network response doesn't guarantee a successful write. To read without a network request, reuse the **same request, namespace, and tags**. Only the policy and age limit change:

```swift
do {
    let offline = try await nhost.graphql.request(
        Files.self,
        request: recentFiles,
        cacheOptions: GraphQLCacheRequestOptions(
            policy: .cacheOnly, namespace: "library", tags: ["files"], maximumAge: 300
        )
    )
    print(offline.body.data?.files.count ?? 0)
} catch GraphQLCacheError.miss {
    print("No saved files for this account")
} catch GraphQLCacheError.expired {
    print("Connect to refresh the file list")
}
```

## Choose a policy

`GraphQLClient.request` returns one response. Choose a [`GraphQLCachePolicy`](./api/graphql-cache#graphqlcachepolicy) for each call:

| Policy | When to use it | Behavior |
| --- | --- | --- |
| `.networkOnly` | Sensitive data or a query you don't want to store | Bypasses the GraphQL cache entirely, including diagnostics. Leaves any old entry alone. |
| `.cacheOnly` | Offline view | Returns a compatible fresh or stale entry. Never runs session refresh, request middleware, or a network request. Throws on failure. |
| `.cacheFirst` | Avoid a round trip for recent data | Returns a fresh hit. Otherwise requests the data and tries to cache the result. |
| `.networkFirst` | Refresh now with an offline fallback | Tries the network and updates the cache on eligible success. Only `FetchError.transport` permits a fresh or stale fallback. |

A timeout can trigger `.networkFirst` fallback. An HTTP response (even `401`, `403`, or `500`), a GraphQL error, a decoding failure, or an invalid response can't. If no compatible entry is available, the caller gets the original transport error. Cancellation and a confirmed change of authorization take precedence even during fallback.

Only queries qualify. Select the operation with `operationName` when a document contains multiple operations. Mutations, subscriptions, and documents the SDK can't classify bypass caching on network requests. `.cacheOnly` throws `.ineligibleOperation` instead. The SDK only saves a `2xx` response with no GraphQL execution errors that decodes into the requested model. On a hit, it decodes the original bytes with the current decoder. An incompatible model causes eviction and a `.decoderIncompatible` failure for offline reads.

## Freshness and capacity

`GraphQLCacheConfiguration` uses the following defaults. The file store opens on first use. Call `try configuration.validate()` to check bounds before making a request.

| Option | Default |
| --- | --- |
| `freshnessTTL` | 300 seconds |
| `staleIfErrorInterval` | Another 86,400 seconds after freshness ends |
| `maximumTotalBytes` | 50 MiB |
| `maximumEntryBytes` | 5 MiB |
| `maximumEntries` | 1,000 |
| `directoryURL` | An SDK directory under the system caches directory |
| `fileProtection` | `.completeUntilFirstUserAuthentication` where available |
| `purgePreviousScopeOnSignOut` | `true` |

Age starts at the last successful write, not the last read. With these defaults:

- At five minutes, the entry is still fresh.
- At six minutes, `.cacheFirst` fetches again. `.cacheOnly` still returns the entry unless you set a tighter `maximumAge`, as in the example.
- After 24 hours and five minutes, even an offline read rejects the entry.

`maximumAge` applies only to single-response `.cacheOnly` reads. Use a finite, nonnegative number of seconds. It can shorten the window but can't extend it. Despite the name `staleIfErrorInterval`, offline reads don't require a network error.

## Show cached data while refreshing

`staleWhileRevalidate` returns an `AsyncThrowingStream`. It can emit one `.cached` response within the fresh or stale window, then makes one network request. On success it emits `.fresh`, even if the cached value was fresh. If the refresh fails, the stream throws after any cached value. Keep the existing view visible on a connectivity error, but discard that view's data when the signed-in user changes.

```swift
for try await update in nhost.graphql.staleWhileRevalidate(
    Files.self, request: recentFiles, cacheOptions: options
) {
    switch update {
    case let .cached(response, metadata):
        print("Saved files:", response.body.data?.files.count ?? 0, "Age:", metadata.age)
    case let .fresh(response, metadata):
        print("Current files:", response.body.data?.files.count ?? 0, metadata.persistenceOutcome)
    }
}
```

Use `.cacheFirst` as above to receive both values. With `.networkOnly`, no configured cache, or an ineligible operation, the stream only requests a fresh value. **Even `.cacheOnly` doesn't stop the stream from refreshing.** Use `request` for offline reads.

`GraphQLCacheMetadata` includes `source`, `createdAt`, `lastSuccessfulWriteAt`, `age`, `isExpired`, `status`, and `persistenceOutcome` (`.stored`, `.notAttempted`, `.skipped`, or `.failedAndReported`). For a cached value, `isExpired` means the fresh period has ended. The value can still be within the stale window. In SwiftUI, consume the stream in `.task` so leaving the view cancels the consumer and the producer. Cancellation can't undo a file replacement that already committed.

## Invalidate after a write

After a successful upload, delete, or mutation, remove the affected query results. For example, remove the current scope's file lists, then call `request` again with `.cacheFirst`:

```swift
let removed = try await nhost.graphql.cache.invalidate(
    GraphQLCacheInvalidationFilter(
        endpoint: nhost.serviceURLs.graphql,
        scope: .current,
        namespace: "library",
        tag: "files"
    )
)
print("Removed entries:", removed)
```

All non-`nil` filters must match. You can also filter by `operationName`, `createdAtOrBefore`, or `lastSuccessfulWriteAtOrBefore`. Both date bounds include the specified time. Calling `invalidate()` with no filter removes **every entry in the store**, including other users and endpoints. `try await nhost.graphql.cache.prune()` enforces count and byte limits, evicting the least recently used entries. Pruning isn't a substitute for invalidation.

- `.current` uses the scope of a synthetic `query NhostCacheScope { __typename }` without per-call headers. A role override or a request-dependent resolver can produce a different scope.
- `.user(id)` takes the original Nhost user ID and matches the user's managed-session entries across roles and claims. It doesn't select entries without a managed user, such as requests with explicit authorization.

## Users, roles, and middleware

The key includes the endpoint, selected operation, exact query bytes, canonical variables, namespace, tags, and authorization context. Even whitespace changes in the query, or omitting variables instead of passing `[:]`, can cause a miss. Namespaces and tags can't replace user isolation.

The SDK separates managed users, stable token claims, roles, Hasura session variables, explicit authorization, admin credentials, and other headers that affect a response. Changes to `iat`, `exp`, or the order of `x-hasura-allowed-roles` alone don't invalidate a managed session's scope. Adding a role or changing the default role does. By default, sign-out, `clearSession`, a password change, or a session replacement that changes identity or claims also schedules cleanup of the previous scope. Isolation doesn't depend on cleanup succeeding.

A confirmed authorization change during a cache operation throws `GraphQLCacheError.authorizationScopeChanged`. Discard results from the previous scope. If the SDK can't read the session snapshot, `.cacheOnly` throws `.unavailableScope`. A network-capable call can still return a successful network response without saving it. An offline read reflects local state, not a live check for permission changes on the server.

[Custom middleware](./fetch#middleware) disables caching unless `scopeResolver` returns a `GraphQLCacheCustomScope` before the request. For example, if middleware adds a language header, include its exact value in the scope:

```swift
let language = "en"
let localized = createClient(
    NhostClientOptions(
        subdomain: "my-project",
        region: "eu-central-1",
        middleware: [headersMiddleware(["Accept-Language": language])],
        graphqlCache: GraphQLCacheConfiguration(scopeResolver: { _ in
            GraphQLCacheCustomScope(
                identifier: "localized-files",
                varyHeaders: ["Accept-Language": language]
            )
        })
    )
)
```

The resolver augments the SDK's checks. Return `nil` to skip caching. The SDK compares `protectedHeaders` and `varyHeaders` with the final request. It needs one matching POST to associate the response with the query. Synthetic responses, repeated calls, or changes to the URL, method, or body prevent storage. `GraphQLClient(url:fetch:)` and `GraphQLClient(baseURL:fetch:)` can't verify the final request and remain network-only.

## Persistence and troubleshooting

The file store saves the **raw response body**, status, a validated JSON content type if available, timestamps, and hashed keys and filters. It doesn't retain arbitrary headers. A response body can still contain personal information. Backup exclusion, hashed metadata, and Apple file protection don't encrypt the body. Use `.networkOnly` to avoid writing a query. Setting HTTP `Cache-Control: no-store` or using a bounded transport doesn't disable this cache.

For a memory-only store, pass `GraphQLCacheConfiguration(store: MemoryGraphQLCacheStore())`. Set limits on the memory store itself to customize its capacity. A custom `GraphQLCacheStore` also receives raw bytes and must protect them.

| Symptom | Action |
| --- | --- |
| `.notConfigured` | Check that the request uses the client with `graphqlCache`, not a second client or an opaque `fetch` closure. |
| `.miss` after a successful request | Check the policy, request identity, role, and entry size. The OS can evict cache files. Attach a `diagnosticObserver` to the configuration to inspect sanitized events such as `.oversizedEntry` or `.storeWriteFailure`. |
| `.directoryOwnedByAnotherProcess` | Give each app, widget, extension, or server worker its own `directoryURL`, even if they [share Keychain sessions](./session#share-a-session-with-an-app-extension). Don't delete the lock file. |
| `.invalidConfiguration` or `.storeFailure` | Check limits, file permissions, and directory settings. Clients in one process that share a directory must use compatible settings. |

Offline reads and explicit management surface cache failures. Network-capable policies can bypass an unavailable store, so the app can keep working without persistence.
