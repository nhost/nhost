---
title: GraphQL in Swift
description: Run queries and mutations with the Nhost Swift SDK, decode typed results, and handle GraphQL execution errors and partial data.
sidebar:
  label: GraphQL
---

Use [`nhost.graphql.request`](./api/graphql#request) on the [Nhost client](./main#quick-start) to send a query or mutation over HTTP. Pass the Swift type for the **contents of the GraphQL `data` field**, not the entire response. The SDK supplies the outer `GraphQLResponse`.

## Query with variables

This example requires a role that can read `users.id` and `users.displayName`. Match optional properties to nullable fields in your schema.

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
    variables: ["limit": .integer(10)],
    operationName: "Users"
)

for user in users.body.data?.users ?? [] {
    print(user.displayName)
}
```

The result is an `NhostResponse<GraphQLResponse<UsersData>>`. Read `users.status` and `users.headers` for HTTP details. To reuse a document, pass `request: GraphQLRequest(query:variables:operationName:)` instead of separate query arguments.

| Argument | Type and behavior |
| --- | --- |
| Response type | A `Decodable & Sendable` type, or `JSONValue.self` for a dynamic result. |
| `query` | GraphQL document as a `String`. The client sends a POST, not a WebSocket subscription. |
| `variables` | Optional `[String: JSONValue]`. Use keys without the `$` prefix. `.null` sends a JSON null rather than omitting a variable. |
| `operationName` | Name of the selected operation, required when the document has multiple operations. |
| `headers` | Per-request headers, such as `["x-hasura-role": "editor"]`. The session must allow that role. |
| `decoder` | A closure returning a `JSONDecoder`. The default doesn't apply the Auth and Storage date format. Use `{ NhostJSON.restDecoder }` only for matching data. |
| `cacheOptions` | Defaults to `.networkOnly`. See the [response cache](./graphql-cache) for offline reads and `staleWhileRevalidate`. |

For a JSON number, `.integer` preserves a signed 64-bit integer and `.number` holds a `Double`. The `JSONValue` decoder rejects integral values outside the signed 64-bit range rather than rounding them. Use a string if your schema represents a large identifier as text.

## Run a mutation

Use the same method for a mutation. Pass values as variables, not by inserting them into the query string. This example needs permission to update the signed-in user's display name.

```swift
struct UpdateNameData: Decodable, Sendable {
    let updateUser: UserRow?
}

if let id = try await nhost.getUserSession()?.user?.id {
    let updated = try await nhost.graphql.request(
        UpdateNameData.self,
        query: """
        mutation ChangeName($id: uuid!, $name: String!) {
          updateUser(pk_columns: { id: $id }, _set: { displayName: $name }) {
            id
            displayName
          }
        }
        """,
        variables: ["id": .string(id), "name": .string("Ada King")]
    )
    print(updated.body.data?.updateUser?.displayName ?? "No matching row")
}
```

Mutations don't populate the GraphQL cache or update existing entries. If you cache user queries, [invalidate the affected entries](./graphql-cache#invalidate-after-a-write) after a successful change.

## Handle partial data and errors

A GraphQL server can return HTTP `200` and a nonempty `errors` array. The SDK throws `GraphQLExecutionError` before decoding into your model. Its `data` is the partial result as an optional `JSONValue`, not `UsersData`.

```swift
do {
    let response = try await nhost.graphql.request(
        UsersData.self, query: "query Users { users { id displayName } }"
    )
    print(response.status)
} catch let error as GraphQLExecutionError {
    print("GraphQL errors:", error.errors.count, "Partial data:", error.data != nil)
    throw error
}
```

Inspect each `GraphQLError` for `message`, `path`, `locations`, and `extensions`. The execution error also carries `status`, `headers`, and `rawBody`. If a non-2xx response decodes as a GraphQL envelope without execution errors, the client can return it with its original status. Check `status` if you require a 2xx response. A body that doesn't decode throws `FetchError.decoding`. See [shared errors](./fetch#handle-errors) for transport and refresh failures.
