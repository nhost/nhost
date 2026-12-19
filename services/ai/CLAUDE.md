# CLAUDE.md

This file provides project-specific guidance for the Nhost AI service.

## Project overview

The service is written in Go and provides three features:

- **Auto-embeddings** — generates embeddings for database rows with each configuration's `provider` (`openai` by default, `gemini`, or any other name for an OpenAI-compatible server; providers are declared in `EMBEDDING_PROVIDERS`), keeps vector columns synchronized, and deploys permission-aware search functions.
- **Knowledge** — searches documents, memories, existing auto-embedded rows, and optional Storage files with caller permissions. Agents can also edit memories and receive pinned notes.
- **Multi-provider agents** — streams agent responses through explicitly configured OpenAI Chat Completions, OpenAI Responses, Anthropic Messages, and Google Gemini adapter instances and supports GraphQL, MCP, web search, and web fetch tools.

## Build and development commands

The service uses the monorepo Nix flake. Run these commands from `services/ai` (or enter the shell from the repository root with `nix develop .#ai`).

```bash
make develop
make check
make build
make build-docker-image
make dev-env-up
make dev-env-up-short
make dev-env-down
make migrations-add MIGRATION_NAME=xxx
```

### Tests

```bash
go test ./...
go test -v ./path/to/package
go test -run TestName ./...
```

Tests that need PostgreSQL require the development environment. The full CI check runs linting, tests, and code-generation verification.

## Architecture

### Code generation

- **gqlgenc** (`gqlgenc.yml`) generates the Hasura client and models from `hasura/client.graphqls`. After starting a clean development environment and applying the service migrations and metadata, run `GOEXPERIMENT= go generate .` from `services/ai`. Clearing `GOEXPERIMENT` keeps generated JSON fields compatible with standard Go builds. `make check` runs the same directive and fails if generation changes tracked files. Keep the explicit `package: hasura` settings: generation removes its output files before recreating them, and package inference can otherwise select the black-box test package.
- Generate against the migrated live schema, not a schema file or stale Hasura container. Provider identity is a bounded string throughout PostgreSQL, Hasura, GraphQL, and Go; there is no provider catalog, foreign key, tracked enum table, generated enum, or provider-specific metadata reload. After migration changes, perform the documented full volume reset, verify the live schema and metadata, run generation twice to prove stability, and never hand-edit generated files.
- **mockgen** generates package-local mocks for retained boundary interfaces.

### Key packages

- `cmd/` — CLI commands, HTTP routing, auto-embeddings webhooks, and service startup.
- `agents/` — multi-provider agent orchestration, SSE streaming, approval flow, and tools.
- `agents/provider/` — strict aggregate configuration plus OpenAI Chat Completions, OpenAI Responses, Anthropic Messages, and Google Gemini adapters. Each instance owns one trusted startup endpoint and header set and never supplies auto-embedding configuration.
- `agents/tool/` — GraphQL, MCP, web search, and web fetch tools.
- `knowledge/` — caller-only Hasura discovery, retrieval, and memory operations. `knowledge/index/` optionally embeds documents and memories and extracts text from Storage files. Extracted text stays private. Storage returns the metadata ETag, so check the caller's downloaded bytes against the current extraction after each GET. Never use the worker credentials for retrieval.
- `autoai/` — auto-embeddings configuration and database functionality.
- `autoai/embeddings/` — background embedding synchronization.
- `openai/` — narrow OpenAI embedding client built on `github.com/openai/openai-go`. `NewCompatible` points the same client at an OpenAI-compatible server and sends `dimensions` for any model.
- `gemini/` — narrow Gemini embedding client built on `google.golang.org/genai`, pinned to the production Gemini API endpoint and backend regardless of SDK environment variables.
- `hasura/` — generated GraphQL client plus metadata helpers.
- `migrations/` — PostgreSQL migrations and Hasura table, relationship, and event-trigger setup.

### Request flow

1. Gin serves health/version routes, agent SSE routes, and auto-embeddings webhooks.
2. Hasura event triggers notify the service when auto-embeddings configuration changes.
3. The background synchronization process fetches pending rows through Hasura, generates vectors through the generator registered for the configuration's `provider`, and writes results through the configured mutation.
4. Agent routes load agent/session/message data through Hasura and stream provider events to clients.

### Database

Tables live in the `ai` schema. Auto-embeddings use `auto_embeddings_configuration`; agents use `agents`, `agent_sessions`, `agent_messages`, and `agent_context_checkpoints`. Provider declarations are configuration-only and are never persisted. PostgreSQL requires `vector`, `http`, and `pg_jsonschema`.

The down migrations for legacy versions 1 and 5 intentionally retain these database-global extensions. Their executable `DO` blocks and notices are frozen compatibility behavior, not placeholders for `DROP EXTENSION` statements.

`make migrations-add MIGRATION_NAME=xxx` creates empty up and down files. This leaves the strict PostgreSQL migration bundle intentionally invalid until both files contain executable SQL; implement both bodies before running or shipping the service.

Migration integration tests create and drop an isolated, cryptographically random per-run database on the server selected by `POSTGRES_CONNECTION`; the connection role must be allowed to create databases. Keep destructive migration cases in that isolated database rather than in the selected database itself.

## Code standards

- Follow the repository Go rules in `.claude/docs/go-design-rules.md`.
- Use the root `go.mod` and `vendor/`; never add service-local dependency files.
- Do not hand-edit generated files; regenerate them from their source definitions.
- Handle errors with call-site context.
- `AGENT_PROVIDERS` is the sole authority for agent-provider identity. Keep registry keys and persisted provider values as strings; do not add built-in identities, provider tables, foreign keys, or GraphQL/Go enums.
- Construct configured provider clients once in `cmd.buildAgentProviders`, store them in `provider.Registry`, and keep per-agent models request-scoped in `provider.StreamRequest`; do not add models to reusable provider clients.
- Agent adapters must use only declared endpoints and headers, refuse redirects, pin OpenAI and Anthropic retry counts explicitly, and sanitize SDK errors. Do not permit SDK ambient credentials, endpoints, backends, projects, locations, or ADC behavior to affect requests.
- Build every Google instance from a fresh explicit client config. Preserve the private sentinel-removal transport, clone requests and headers before scrubbing the generated key, and never mutate `http.DefaultTransport`.
- Before passing per-request options such as `option.WithResponseInto` to a shared `openai-go` service, clone the service's `Options` slice. The SDK appends request options and can otherwise mutate shared slice storage during concurrent streams.
- Keep usage and execution metrics on `agents.messageRecord`, outside replayable `provider.Message` values. Adapters report cumulative `provider.EventUsage` snapshots. Drain the stream after `EventComplete` because Chat Completions can send usage in a trailing chunk. Record usage once per assistant invocation and reuse the turn ID across tool approval requests.
- Compile context before each model request, including after approvals. Keep the original `messageRecord` values and IDs for persistence. Prune only the request copy and keep each call with its results.
- Read pins with the current caller before each model invocation, including approval resumes. Add them only to the compiled request, never to records, recall, or checkpoints. Count their full quoted cost before reporting context usage. Use `provider.WithPrivateInput` even when the caller has pins but no Knowledge tools.
- Save the public context estimate and any compaction event on the assistant record for that model request, separately from provider usage. Never derive them from current settings or replay them to the model.
- Keep context checkpoints private and disposable. Use the same `(created_at, seq)` order for replay, checkpoints, and recall. Scope every archive page to the authorized session. Save only with the session revision read before replay, even on a cache miss. Bump the compiler version in `checkpointHash` when changing the summary format.
- Treat `provider.ToolCall.ProviderMetadata` as opaque adapter continuation state: persist and replay it with tool calls, but never expose or log it; build SSE payloads from explicit `{id, name, arguments}` projections and never marshal `provider.ToolCall` directly.
- If a second adapter needs private continuation state, replace the tool-call carrier with a versioned, message-level provider-state envelope persisted separately from public SSE DTOs; do not add more adapter-specific state to `provider.ToolCall`.
- Prefer table-driven parallel tests and `cmp.Diff`.
- Avoid `//nolint` except for justified false positives or external types.

## Validation workflow

1. Update schemas or migrations.
2. Regenerate the Hasura client when its operations or schema change.
3. Add or update tests.
4. From the repository root run `golines -w --base-formatter=gofumpt .`.
5. From the repository root run `golangci-lint run --fix ./...`.
6. Run `go test ./services/ai/...` and `make check` when the required development services are available.
