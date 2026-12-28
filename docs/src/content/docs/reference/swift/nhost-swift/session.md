---
title: Sessions in Swift
description: Read, observe, and refresh a Nhost session, choose session storage, and coordinate Keychain access across an app and its extensions.
sidebar:
  label: Session
---

A [managed client](./main#client-factories) saves the session that [Auth](./auth) returns. On Apple platforms, the private default uses a Keychain item scoped to the resolved Auth origin and base path. Clients for the same Auth URL share coordination in one process. On Linux, the default store keeps the session in memory only.

## Read and observe the session

[`getUserSession()`](./api/client#getusersession) reads storage without refreshing the token. It returns `nil` if there is no session and throws if storage fails. [`StoredSession`](./api/session#storedsession) includes the optional `user`, the underlying credentials, and a `decodedToken` with expiration dates and Hasura claims. Decoding the token doesn't verify its signature. Use the claims for display, not as a substitute for server permissions.

```swift
let stored = try await nhost.getUserSession()
let role = stored?.decodedToken.hasuraClaims?["x-hasura-default-role"]?.stringValue
print(role ?? "No default role")
```

Subscribe to changes on the same `SessionStore`. Retain the returned `SessionStoreSubscription` for as long as you need updates.

```swift
let subscription = nhost.sessionStore.subscribe { session in
    print(session == nil ? "Signed out" : "Session updated")
}
```

Call `await subscription.cancel()` to stop listening. Dropping the last reference also cancels it. The store delivers changes in order after it releases coordination. Writes don't wait for callbacks to finish. A subscription doesn't replay the initial value or receive pushes from another store or process. Read the session again when your app becomes active.

## Refresh, sign out, or clear locally

| Call | Effect |
| --- | --- |
| `try await nhost.refreshSession()` | Returns the current session, refreshing it if it expires within 60 seconds, has expired, or lacks expiration data. Returns `nil` only for an empty store. |
| `try await nhost.refreshSession(marginSeconds: 0)` | Forces refresh. Overlapping callers can reuse the same newly rotated credential. |
| `try await nhost.auth.signOut(body: AuthSignOutRequest())` | Signs out remotely and clears the managed session on success. |
| `try await nhost.clearSession()` | Removes the local session without contacting Auth. |
| `nhost.sessionStore` | Provides throwing, asynchronous `get()`, `set(_:)`, and `remove()` methods. `set` accepts an `AuthSession` or a `StoredSession`. |

`createClient` checks expiration before ordinary service requests, not on a background timer. Set `sessionRefreshMarginSeconds` to change the automatic margin. `refreshSession(marginSeconds:)` has its own default. On ordinary requests, the client preserves an explicit `Authorization` header, but session checks can still run. Use `createNhostClient` to opt out of all automatic session handling.

Public sign-in and sign-up calls don't require the previous session to refresh. Managed sign-out uses the current stored session, and a successful password change also clears it. Prefer `refreshSession` over calling `auth.refreshToken` directly. A direct managed exchange requires the current refresh token and throws `ManagedSessionError.noSession` or `.refreshTokenMismatch` if it can't use it.

### Refresh failures

The SDK coordinates refresh and persistence so two callers don't spend the same rotating token. Cancelling a task stops its wait. After an exchange starts, the SDK holds the lock until the exchange and conditional write finish.

- The refresher retries a transport failure, HTTP `408`, or a `5xx` response once. It retries `429` only if `Retry-After` specifies a delay of at most one second. A transient failure can reuse a still-valid access token, never an expired one.
- A storage or coordination failure, a non-transient refresh failure, or a failed refresh with an expired token prevents the pending service request. For `FetchError.http`, check `error.origin == .sessionRefresh`. A `401` alone doesn't mean a refresh token is invalid. Only a decoded `invalid-refresh-token` rejection can clear the matching credential during refresh.
- `SessionRefreshError.persistenceAfterRotation` means Auth rotated the token but the SDK couldn't confirm the write. Ask the user to sign in again. Don't retry the old token.
- `ManagedSessionError.localSessionStateUncertain` means the remote operation succeeded but local clearing failed. Resolve the storage error and clear the local session before relying on it again.

## Choose session storage

`SessionManagementConfiguration` couples a `SessionStorageBackend`, a `SessionCoordinator`, and the session acquisition policy. For tests or a process that shouldn't save credentials across launches, use a memory store:

```swift
let transient = createClient(
    NhostClientOptions(
        subdomain: "my-project",
        region: "eu-central-1",
        sessionManagement: .processLocal(storage: MemorySessionStorageBackend())
    )
)
```

For custom persistence, implement `SessionStorageBackend` or pass asynchronous `get`, `set`, and `remove` closures to `CustomSessionStorageBackend`. Protect credentials at rest. Reuse one configuration for clients sharing a process-local backend. If multiple processes share storage, use a coordinator that covers all of them.

### Unsigned macOS executables

The data-protection Keychain requires signing and entitlements. In an unsigned or ad hoc SwiftPM executable, an operation can fail with OSStatus `-34018`. The SDK doesn't downgrade storage automatically. Use the memory configuration above or explicitly select the login Keychain for a local CLI:

```swift
#if os(macOS)
let cliStorage = KeychainSessionStorageBackend(
    options: KeychainSessionStorageOptions(
        accountPrefix: "my-project-cli",
        useDataProtectionKeychain: false
    )
)
let cliSessions = SessionManagementConfiguration.processLocal(storage: cliStorage)
#endif
```

Pass `cliSessions` as `sessionManagement`. The login Keychain ignores `accessGroup` and `accessibility`. Keep data protection enabled for signed apps.

### Share a session with an app extension

Configure matching Keychain access group and App Group entitlements in both signed targets. Supply the expanded identifiers, not build-setting placeholders. Use the same Keychain service, account prefix, and groups in both processes, and choose a different account prefix for each project.

```swift
#if canImport(Security) && canImport(Darwin)
let shared = try SessionManagementConfiguration.sharedKeychain(
    options: KeychainSessionStorageOptions(
        service: "io.example.app.session",
        accountPrefix: "my-project",
        accessGroup: "TEAMID.io.example.shared"
    ),
    appGroupIdentifier: "group.io.example",
    acquisitionTimeout: 0.5
)
let app = createClient(
    NhostClientOptions(
        subdomain: "my-project", region: "eu-central-1", sessionManagement: shared
    )
)
#endif
```

The [`sharedKeychain` factory](./api/apple#sharedkeychain) derives a lock from the Keychain item's identity and uses the App Group container for coordination. It throws for invalid identifiers or an unavailable container instead of switching to private storage. A lock timeout throws `SessionCoordinationError.timedOut`. Test on a signed app and extension. **Don't share a [GraphQL cache directory](./graphql-cache#persistence-and-troubleshooting) across processes**, even when they share the session.

### Recover or migrate Keychain data

A corrupt item throws `KeychainSessionStorageError.decoding`. Reading it doesn't delete it. Clear it explicitly or replace it with a valid session.

If the SDK finds only the old unscoped `default.nhostSession` item, the default `.requireExplicitDecision` policy throws `legacyDefaultSessionMigrationRequired`. After confirming the project that owned it, pass `SessionManagementConfiguration(legacyDefaultSessionMigration: .migrateToCurrentAuthOrigin)` to that client. This moves the item to the scoped account. Choose `.ignore` to leave the old item untouched and start without it.

## Server clients

Create the client and storage per request or per user. `createServerClient` saves and attaches sessions, but never refreshes them automatically. For example, given the current request's `StoredSession?` as `incomingSession`:

```swift
let storage = MemorySessionStorageBackend(session: incomingSession)
let server = createServerClient(
    NhostServerClientOptions(
        subdomain: "my-project",
        region: "eu-central-1",
        sessionManagement: .server(storage: storage)
    )
)
```

A memory backend doesn't write back to the caller's session. Use a request-scoped custom backend when your server needs to persist changes. Never share one user's client or credential store with another user.
