---
title: Fetch, middleware, and errors in Swift
description: Choose an HTTP transport, set response limits on Apple platforms, add middleware, handle errors, and stub Nhost requests in Swift.
sidebar:
  label: Fetch
---

The [client factories](./main#client-factories) use the same [`HTTPTransport`](./api/fetch#httptransport) for Auth, GraphQL, Storage, and Functions. Middleware prepares a request before the transport sends it. Each service then decodes the raw response.

## Requests and responses

- `NhostRequest` carries `method`, `url`, `headers`, and either an in-memory `body` or a `bodyFileURL` for a streamed upload. Keep the file available until the request finishes.
- `NhostRawResponse` carries the HTTP `status`, `headers`, and raw `Data`. Its `isSuccess` property covers status codes 200 through 299.
- `NhostResponse<Body>` keeps the status and headers alongside the decoded `body`. Both response types support case-insensitive lookup with `header(named:)`. For example, `response.header(named: "ETag")` works even if the transport returned `etag`.

Use `extraHeaders:` on Auth and Storage calls, or `headers:` on GraphQL and Functions calls, for per-request overrides. `NhostRequest` normalizes header names to lowercase. Use `setHeader(_:_:)` to replace or remove a value and `addingHeader(_:_:)` for a modified copy. Prohibited control characters in header values throw `NhostRequestValidationError.prohibitedHeaderValue` before transport.

## Choose a transport

| Transport | Behavior |
| --- | --- |
| `URLSessionTransport()` | Default on Apple platforms and Linux. Supports memory and file uploads. Disables URL caching and shared cookie and credential stores. Explicit headers still work. |
| `URLSessionTransport(session:)` | Uses your session's configuration, including any cookie, credential, and cache behavior you enable. |
| [`BoundedURLSessionTransport`](./api/apple#boundedurlsessiontransport) | Apple only. Rejects redirects, non-HTTPS URLs, file-backed bodies, and responses over the configured limit. |
| `StubTransport` | Runs your closure instead of making a network request. |

Foundation's URL cache, the SDK's [GraphQL response cache](./graphql-cache), and [session storage](./session) are independent. Changing the transport doesn't turn off GraphQL persistence or remove a Keychain session.

### Limit response sizes on Apple platforms

For sensitive requests with in-memory bodies, configure an ephemeral session with a response byte limit. The limit applies to **every service on this client**, including sign-in and token refresh. It doesn't limit upload size.

```swift
#if canImport(Darwin)
let bounded = createClient(
    NhostClientOptions(
        subdomain: "my-project",
        region: "eu-central-1",
        transport: BoundedURLSessionTransport(
            maximumResponseBytes: 2 * 1_024 * 1_024,
            requestTimeout: 15,
            resourceTimeout: 60
        )
    )
)
#endif
```

The transport sets `Cache-Control: no-store`, disables shared stores, and checks both the declared length and the bytes it receives. A missing `Content-Length` doesn't remove the limit. An oversized response throws `FetchError.invalidResponse`. Use [in-memory uploads](./storage#upload-and-download-bytes) with this transport.

| Option | Behavior |
| --- | --- |
| `maximumResponseBytes` | Required nonnegative limit. The transport skips the body for HEAD, `204`, and `304` responses. |
| `allowedMIMETypes` | Optional set of accepted MIME types for successful responses with a body. Include all expected types, not just file types, if the client also calls Auth. |
| `discardErrorBodies` | Defaults to `false`. Setting it to `true` keeps the status and headers but discards non-2xx bodies. Keep it off for Auth so refresh can identify typed rejections. |
| `requestTimeout`, `resourceTimeout` | Default to 60 and 300 seconds, respectively. |

## Middleware

A `ChainFunction` takes an `NhostRequest` and the next `FetchFunction`. The first configured function runs first on the way out and last on the way back. Use `defaultHeaders` for fixed headers or middleware for values you compute per request.

```swift
let addVersion: ChainFunction = { request, next in
    let updated = request.addingHeader("x-app-version", "1.0")
    return try await next(updated)
}
let client = createClient(
    NhostClientOptions(
        subdomain: "my-project", region: "eu-central-1", middleware: [addVersion]
    )
)
```

`headersMiddleware` and `roleMiddleware` set missing headers. For service requests, the role precedence is the per-call `x-hasura-role`, admin session role, default header, configured `role`, then the token's default role. Use `adminSessionMiddleware` only in trusted server code. Never log request bodies, tokens, cookies, or admin secrets.

Don't repeat, redirect, or rewrite managed Auth operations, or call the managed client recursively during a session transaction. The SDK can reject these calls with `ManagedSessionError.managedRequestWasRewritten` or `.reentrantManagedOperation`. Custom middleware also affects [GraphQL cache eligibility](./graphql-cache#users-roles-and-middleware).

## Handle errors

Use `NhostServiceError` to handle a mix of services. It exposes `statusCode`, `responseHeaders`, and `messages`. Catch more specific errors first. Storage, coordination, cache, and cancellation errors can propagate separately.

```swift
do {
    _ = try await nhost.auth.getUser()
} catch is CancellationError {
    throw CancellationError()
} catch let FetchError.transport(_, code) where code == .notConnectedToInternet {
    print("Connect to the internet to refresh your profile")
} catch let error as NhostServiceError {
    if let status = error.statusCode {
        print("Request failed with status", status)
    }
    throw error
}
```

| Error | What to inspect |
| --- | --- |
| `FetchError.http(let error)` | Auth or Storage returned a non-2xx status. `NhostHTTPError` has `status`, `headers`, `body`, `rawBody`, and `messages`. Use `decodedBody(_:)` for a typed error. `origin` distinguishes `.request` from `.sessionRefresh`. |
| `FetchError.transport(let message, let code)` | The optional `URLError.Code` distinguishes connectivity problems and timeouts. Custom transports may omit it. URL session cancellation throws `CancellationError` instead. |
| `FetchError.encoding`, `.decoding`, `.invalidResponse` | Check the request format, response model, and transport restrictions. |
| `GraphQLExecutionError` | Inspect [GraphQL errors and partial data](./graphql#handle-partial-data-and-errors), even on HTTP `200`. |
| `FunctionsHTTPError` | Inspect the [function's error body](./functions#handle-function-errors) and status. |

## Test without a network

Inject a `StubTransport` to exercise request creation and decoding. Use `createNhostClient` if the test doesn't need session middleware. For session tests, use `createClient` with [memory storage](./session#choose-session-storage).

```swift
let stub = StubTransport { request in
    guard request.method == "GET", request.url.path.hasSuffix("/healthz") else {
        return NhostRawResponse(status: 404)
    }
    return NhostRawResponse(status: 200, body: Data(#""OK""#.utf8))
}
let testClient = createNhostClient(NhostClientOptions(transport: stub))
let health = try await testClient.auth.healthCheckGet()
assert(health.body == .ok)
```

For a custom transport, conform to `HTTPTransport` and implement `fetch(_:) async throws -> NhostRawResponse`. Return HTTP responses, including non-2xx statuses, so each client can decode service errors. Use `NhostFetchPipeline(transport:middleware:).send(_:)` to run a raw request through your own chain.
