---
title: Nhost Swift SDK
description: Install the Nhost Swift package, create a client, and make authenticated requests on Apple platforms and Linux.
sidebar:
  label: Main
---

The `Nhost` module gives you one Swift client for Auth, Storage, GraphQL, and Functions. A managed client saves the session when you sign in and uses it for subsequent requests. You don't need to copy access tokens between services.

## Installation

Use Swift 6 or later. The package supports iOS 15, macOS 12, tvOS 15, watchOS 8, and Linux. It has no third-party package dependencies.

Check out the [Nhost repository](https://github.com/nhost/nhost). In Xcode, add `packages/nhost-swift` as a local package and select the `Nhost` library for your target. With Swift Package Manager, point to the same directory in `Package.swift`. This example assumes that `nhost` and `MyApp` are sibling directories:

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

Replace the subdomain and region with your project's values. Keep the client for the lifetime of your app. The examples on the other pages use this `nhost` client, `import Foundation`, and `import Nhost` in an `async throws` context.

```swift
import Foundation
import Nhost

let nhost = createClient(
    NhostClientOptions(subdomain: "my-project", region: "eu-central-1")
)
```

Pass credentials from your sign-in form. This example queries files visible to a user who signs in without a second factor. The user's role needs permission to select `files.id` and `files.name`.

```swift
struct FileList: Decodable, Sendable {
    struct File: Decodable, Sendable {
        let id: String
        let name: String
    }
    let files: [File]
}

func signInAndListFiles(client: NhostClient, email: String, password: String) async throws {
    let signIn = try await client.auth.signInEmailPassword(
        body: AuthSignInEmailPasswordRequest(email: email, password: password)
    )
    guard signIn.body.session != nil else {
        // Handle signIn.body.mfa before requesting protected data.
        return
    }

    let result = try await client.graphql.request(
        FileList.self,
        query: "query Files { files(limit: 10) { id name } }"
    )
    print(result.body.data?.files.count ?? 0)
}
```

On macOS, the default Keychain requires a signed app. For an unsigned SwiftPM executable, [choose session storage](./session#unsigned-macos-executables) before signing in.

## Modules

See the [client API reference](./api/client) for factory signatures, default arguments, and public types. The guides below show how to use them.

| API | Use it to |
| --- | --- |
| [`nhost.auth`](./auth) | Sign up, handle MFA or a provider redirect, and sign out. |
| [`nhost.functions`](./functions) | Send JSON or raw bytes and read JSON, text, or binary responses. |
| [`nhost.graphql`](./graphql) | Run typed queries and mutations and handle partial results. |
| [`nhost.graphql.cache`](./graphql-cache) | Read offline, refresh a view, and invalidate cached queries. |
| [`nhost.storage`](./storage) | Upload data or files, download bytes, and check an ETag. |
| [`nhost.sessionStore`](./session) | Observe changes, refresh a session, and share it with an extension. |
| [Fetch and middleware](./fetch) | Set headers, limit response sizes, handle errors, and stub requests. |

## Client factories

All three functions return an `NhostClient`. They differ in how they handle sessions, not which services you can call.

| Factory | Session behavior |
| --- | --- |
| `createClient(_:)` | Saves Auth sessions, attaches the stored token, and refreshes it before requests by default. |
| `createNhostClient(_:)` | Installs no session middleware. Use explicit credentials or manage `sessionStore` yourself. |
| `createServerClient(_:)` | Saves and attaches sessions without automatic refresh. Pass `NhostServerClientOptions` with explicit `sessionManagement`. Isolate storage per request or user. |

## Client options

`createClient()` with no options connects to the [local development environment](/platform/cli/local-development). `generateServiceURL` uses `https://local.{service}.local.nhost.run/v1` if either `subdomain` or `region` is missing or blank. Otherwise it uses `https://{subdomain}.{service}.{region}.nhost.run/v1`.

Set `authURL`, `storageURL`, `graphqlURL`, or `functionsURL` to override individual services, including their base paths. Check the resolved URLs on `nhost.serviceURLs`. Only point a managed client at services you trust to receive the user's token.

```swift
let custom = createClient(
    NhostClientOptions(
        subdomain: "my-project",
        region: "eu-central-1",
        functionsURL: URL(string: "https://functions.example.com/v1")!,
        defaultHeaders: ["x-app-version": "1.0"],
        role: "user"
    )
)
```

| `NhostClientOptions` | Default and purpose |
| --- | --- |
| `sessionManagement` | Private Keychain on Apple platforms, memory elsewhere. Couples storage with coordination and refresh policy. |
| `sessionRefreshMarginSeconds` | `60`. How early to refresh before sending a request. Zero forces refresh. Server options omit this field. |
| `transport`, `middleware` | `URLSessionTransport()` and no custom middleware. |
| `defaultHeaders`, `role` | No extra headers or role override. A per-request `x-hasura-role` takes precedence. |
| `graphqlCache` | `nil`. Enable a store and choose a [request policy](./graphql-cache#choose-a-policy) to cache a query. |
| `adminSession` | `nil`. For trusted servers only. `AdminSessionOptions` adds an admin secret and optional role and session variables to GraphQL, Storage, and Functions requests, not Auth. |

Never embed an admin secret in a distributed app. For a trusted service that needs admin access without user sessions, use `createNhostClient` and load the secret from server configuration.
