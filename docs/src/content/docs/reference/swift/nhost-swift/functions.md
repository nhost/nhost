---
title: Functions in Swift
description: Call serverless functions with JSON or raw request bodies and handle JSON, text, binary, and error responses in Swift.
sidebar:
  label: Functions
---

Use [`nhost.functions`](./api/functions#functionsclient) on the [Nhost client](./main#quick-start) to call a [serverless function](/products/functions). Paths are relative to the Functions service. The examples assume your project has an `/echo` function that returns the request body under `body` and a `/report` function that returns a file.

## Send JSON with post

`post` encodes an `Encodable & Sendable` body as JSON. The first argument is the type you expect **back** from the function.

```swift
struct Message: Codable, Sendable {
    let message: String
}

struct Echo: Decodable, Sendable {
    let body: Message
}

let echo = try await nhost.functions.post(
    Echo.self,
    path: "/echo",
    body: Message(message: "Hello from Swift")
)

if case let .json(value) = echo.body {
    print(value.body.message)
}
```

Omit `body:` to send a POST without a body. Both overloads default `Accept` and `Content-Type` to `application/json` unless you set them in `headers:`. For a dynamic JSON shape, pass `JSONValue.self`. The default encoder and decoder don't use the REST date strategy. Supply `encoder:` and `decoder:` closures for custom formats.

## Send a raw request with fetch

`fetch` defaults to GET. Pass `method:`, `headers:`, and an optional `Data` body for another HTTP method or content type. It doesn't encode the body for you.

```swift
let report = try await nhost.functions.fetch(
    JSONValue.self,
    path: "/report",
    headers: ["Accept": "application/pdf"]
)

switch report.body {
case let .data(bytes):
    print("Report bytes:", bytes.count)
case let .text(text):
    print("Text length:", text.count)
case .json:
    print("The function returned JSON instead of a PDF")
}
```

Both methods return `NhostResponse<FunctionsResponseBody<T>>`. The **response** `Content-Type` determines the case, even if you requested a different format:

| Media type | Case | Optional accessor |
| --- | --- | --- |
| `application/json` or a subtype ending in `+json` | `.json(T)` | `body.json` |
| `text/*` | `.text(String)` decoded as UTF-8 | `body.text` |
| Other or missing | `.data(Data)` | `body.data` |

## Handle function errors

A non-2xx function response throws `FunctionsHTTPError`. Its `body` is a `FunctionsErrorBody` with `.json(JSONValue)`, `.text(String)`, or `.data(Data)`, independent of the success model. It also exposes `status`, `headers`, `rawBody`, and `messages`.

```swift
do {
    _ = try await nhost.functions.post(JSONValue.self, path: "/helloworld")
} catch let error as FunctionsHTTPError where error.status == 404 {
    print("Check the function path and deployment")
}
```

A successful response with malformed JSON or invalid UTF-8 text throws `FetchError.decoding`. [Transport or session errors](./fetch#handle-errors) can occur before the function returns a response.
