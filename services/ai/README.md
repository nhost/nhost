# Nhost AI

The Nhost AI service adds auto-embeddings, Knowledge search, and multi-provider agents to the Nhost stack.

## Features

### Auto-embeddings

Auto-embeddings keep vector columns synchronized with source data. Each configuration specifies the source schema and table, the destination vector column, the embedding `provider` and `model` with optional `dimensions`, and GraphQL operations used to read pending rows and persist generated vectors.

The service deploys permission-aware GraphQL functions for natural-language and similarity search.

Each configuration selects a `provider` (`openai` by default, `gemini`, or the name of an OpenAI-compatible server), a `model`, and optional `dimensions` (empty uses the model's default size). Supported OpenAI models include `text-embedding-ada-002`, `text-embedding-3-small`, and `text-embedding-3-large`; Gemini models include `gemini-embedding-001`. The `openai` provider sends `dimensions` only for `text-embedding-3-*` models; older models such as `text-embedding-ada-002` ignore it and always return their native size. The destination vector column must match the size the model returns.

If you index the vector column with HNSW or IVFFlat, pgvector limits indexed vectors to 2,000 dimensions. For models whose default size is larger, such as `gemini-embedding-001` (3,072), use `dimensions` to request a size within that limit.

### Embedding provider configuration

`EMBEDDING_PROVIDERS` (or `--embedding-providers`) is a JSON array. Unset, empty, or whitespace-only values mean `[]`. Each entry's `name` is the value stored in a configuration's `provider` column and selects the client:

```json
[
  { "name": "openai", "api_key": "sk-..." },
  { "name": "gemini", "api_key": "..." },
  { "name": "ollama", "base_url": "http://ollama:11434/v1" },
  { "name": "vllm", "base_url": "https://vllm.internal/v1", "api_key": "..." }
]
```

`openai` and `gemini` use their production endpoints, require `api_key`, and do not accept `base_url`. Any other name is an OpenAI-compatible server such as Ollama or vLLM: it requires an absolute HTTP or HTTPS `base_url` without credentials, a query, or a fragment (requests go to `<base_url>/embeddings`), `api_key` is optional and is the only place for credentials, and `dimensions` is sent whenever the configuration sets it. Invalid declarations stop the service at startup.

When no `openai` entry is declared, `OPENAI_API_KEY` and `OPENAI_ORG` (or `--openai-key` and `--openai-org`) still register `openai` as before. A declared `openai` entry replaces both `OPENAI_API_KEY` and `OPENAI_ORG`, and the service logs a warning when either is set. Declarations cannot set an organization, so keep the legacy variables if you need one. The legacy variables apply only to auto-embeddings. Embedding settings never register or authenticate an agent provider.

### Optional Knowledge index

Knowledge indexing is off by default. To build a private vector index, set `KNOWLEDGE_EMBEDDING` (or `--knowledge-embedding`) to a JSON object:

```json
{"provider":"ollama","model":"nomic-embed-text","dimensions":768}
```

Choose a name from `EMBEDDING_PROVIDERS` and specify the model's output size (1–4,096 dimensions). Use the same settings on every replica. Changing the provider, endpoint, model, or dimensions rebuilds the index.

The last replica to start selects the active configuration. Replicas with different settings pause indexing and log a warning. They resume when the active settings match again. If a rollout stops halfway, restart the replicas with the same intended settings.

**Enabling indexing sends overlapping passages from all documents and memories to that provider.** This includes existing rows and text hidden from application users. The service stores vectors and byte ranges in private PostgreSQL tables. Unset the option on all replicas to stop indexing and semantic search for documents and memories. This leaves existing vectors in place. Keyword search needs no provider.

Semantic search also sends the search query to that provider when the caller can read an indexed row. Grant select access to `id`, `content` and `content_version` for semantic matches. The service checks the version and a hash of the full text that Hasura returns before ranking a passage. Without access to the version, callers can still search the text by keyword.

### Optional Storage file search

Set `KNOWLEDGE_STORAGE_URL` (or `--knowledge-storage-url`) to the trusted Storage API for the same database, for example `http://storage:8000/v1` on a private network. Use the same URL on every replica. **The background worker sends the Hasura admin secret to this endpoint.** Use HTTPS outside a trusted network. Don't point it at a CDN.

The worker scans all buckets for completed UTF-8 `text/plain` and `text/markdown` uploads up to 1 MiB. It skips files with NUL bytes and requires a single-part S3 ETag that matches the content checksum. Some encrypted buckets use ETags that don't match. After eight complete downloads with checksum mismatches, the worker skips that file until its metadata, the Storage URL, or the extractor version changes. Network failures don't count toward this limit. The worker retries them with delays of up to 256 seconds.

The worker stores text in a private PostgreSQL table, not with an embedding provider. It checks for replacements and deletions in batches. Unset the URL to stop processing. To remove cached text, stop all workers and truncate `ai.knowledge_file_jobs`.

Indexing grants no access. Knowledge needs the same `file` query and metadata columns as a Storage download. Search also needs the `files` list with filtering and ordering by ID. For every candidate and read, Knowledge downloads the file with the caller's credentials. It checks the current upload, version, and bytes against the private index. Neither a reference nor a signed link grants access through Knowledge.

File search uses keywords only. When the caller's schema supports it, Knowledge filters uploads by MIME type in Hasura. It scans up to 128 visible records in ID order and downloads up to 8 MiB in four seconds. Search reports `partial` if a limit stops the scan or a download lacks a current extraction. Until indexing catches up, search omits the file and read returns HTTP 404. Without `KNOWLEDGE_STORAGE_URL`, Knowledge skips Storage entirely.

### Multi-provider agents

Agents stream model responses over server-sent events and can use GraphQL, MCP, web search, and web fetch tools. Agent providers are configured only through `AGENT_PROVIDERS` or the equivalent `--agent-providers` flag.

Applications stream a message with:

```text
POST /v1/agents/sessions/:sessionID/messages
```

Pending tool calls can be approved with:

```text
POST /v1/agents/sessions/:sessionID/approve-tools
```

For each decision, copy the call's `id` from `tool_approval_required` into `decisions[].tool_call_id`. Treat the ID as opaque. A Knowledge call gets a fresh ID that matches its `tool_call`, `tool_result` or `tool_denied` event, not the provider ID in the transcript. The service stores pending Knowledge arguments in a private table. Chat history contains placeholders instead.

For a batch that includes Knowledge, send one explicit `approved` boolean per call within 15 minutes. Use the same `Authorization` and `X-Hasura-*` headers as the original request. After a token refresh, a caller who still has session access can deny every call to cancel the batch, then send a new message. Cancellation ends the turn without another model request.

If you lose the approval event, send a new message after expiry. The next request closes expired or interrupted calls without retrying them. An `interrupted` result can mean a write took effect. Check the current data before requesting it again.

Both routes remain registered when no providers are configured. An authorized, resolvable session whose selected provider is unavailable receives the secret-free HTTP 400 response `provider not available`.

### Knowledge tools

Agents discover tools from the caller's Hasura permissions on each message and approval, even with an empty `tools_config`. Without grants or access to schema introspection, the agent continues without Knowledge tools.

- `knowledge_search` and `knowledge_read` take the same inputs and return the same citations as the [Knowledge routes](#http-endpoints). Pass the entire `ref` from search to read.
- `memory_create` takes `content` (up to 8 KiB). `memory_update` takes a memory's `ref.id` as `id` and at least one edit. Use `content` or `always_present` where the role can write those columns. `memory_delete` takes only `id`.
- Set Hasura presets for `user_id` and any group scope. The model can't supply them. On insert, the service adds the current session ID only if the role can write `session_id`. Writes return `affected_rows`, so an insert needs no select permission.

In `tools_config.graphql`, set `require_approval_queries` to `true` to pause for lookups or `require_approval_mutations` to `true` to pause for writes. Omitted settings don't pause execution. Invalid GraphQL settings disable both GraphQL and Knowledge tools. Approval doesn't override Hasura permissions.

### Pinned memories

Grant a role select access to `content` and `always_present` on `ai.knowledge_memories` to share standing notes with its agents. For example, with the [owner permissions](#knowledge-permissions) below, an application can pin a preference through Hasura:

```graphql
mutation PinPreference {
  insertAiKnowledgeMemories(objects: [{content: "I prefer metric units.", alwaysPresent: true}]) {
    affected_rows
  }
}
```

An agent can make the same change with `memory_create` and `{"content":"I prefer metric units.","always_present":true}`. Send `{"message":"How far is a marathon?"}` to the messages route in a new session with the same user's JWT. Before each model call, including after tools and approvals, the service reads the caller's current pins. This automatic read **doesn't require query approval**.

The service skips pins for `X-Hasura-Role: admin`, even without an admin secret. With an admin secret or access key, specify a single non-admin role to include pins. Explicit tools still use the caller's full permissions.

The agent provider receives up to 20 notes as quoted, untrusted text, in ID order or text order if the role can't see every ID. The service skips notes that don't fit within 2,000 estimated tokens. With a context window, it also limits notes to one sixteenth of the input budget and the space left after compiling history. Notes don't trigger compaction. If the read fails, the agent continues without notes.

Pins stay out of chat history, checkpoints, session `recall`, and stream diagnostics. History keeps Knowledge tool names and outcomes, not raw arguments or results. **Ordinary messages and other tools can still quote the data.** Revoking access doesn't erase those copies or data that clients and providers already received.

### Turn usage and tool execution

Each user message starts a turn. In `ai.agent_messages`, the user message, assistant responses and tool results share a `turn_id` (`turnID` in Hasura), even when a tool needs approval. Older rows keep `NULL` values. If an approval predates the migration, the service assigns a turn ID when it resumes.

Each assistant row records one model request, even if the model asks for several tools at once. It stores the configured `provider` and `model`, the provider response ID when available, `duration_ms` and `time_to_first_token_ms`. The first text or tool call event starts the output. Each tool result has its own row.

Use `status` to distinguish a failed request from an interrupted stream. User rows leave `status` as `NULL`.

If a request fails or the client cancels it, the service saves an assistant row only if it received text or usage metrics. For example, a rate limit error before the first chunk leaves no assistant row, so counting rows by `status` can miss failures. A failed request can also have usage in history even though the client never received a `usage` event.

| `status` | Assistant row | Tool row |
| --- | --- | --- |
| `completed` | The stream finished with a stop reason. | The tool ran successfully. |
| `failed` | The provider or stream returned an error. | The tool failed or the service couldn't find it. |
| `interrupted` | The client canceled the request, the adapter finished without a stop reason or an error, or the service couldn't send the `usage` event. | The tool returned an error after request cancellation. |
| `denied` | Not applicable | The user declined the call. |
| `skipped` | Not applicable | The service didn't run the tool because it couldn't send an earlier tool result to the client. |

A tool row has `duration_ms` only if execution started. Denied, skipped and unknown tools have no duration.

When the loop reaches its 25-iteration limit, the last iteration's tools have already run. The client receives an `error` event, but the limit doesn't mark those tools as `skipped`.

On assistant rows, `stop_reason` maps the provider's finish reason to `end_turn`, `tool_use`, `max_tokens` or `refusal`. If the adapter finishes without a stop reason or an error, `stop_reason` stays `NULL` and `status` is `interrupted` even if the client receives `done`. The OpenAI Responses adapter treats a stream that ends without a terminal event as an error. The client receives `error` instead of `done`, and any assistant row for that request has `status` set to `failed`.

When a provider reports usage, the stream can include one `usage` event per model request, before tool execution, an approval pause or `done`. For example:

```text
event: usage
data: {"input_tokens":1200,"output_tokens":85,"total_tokens":1285,"cache_read_tokens":800,"reasoning_tokens":5,"cost_usd":"0.004"}
```

- `input_tokens` includes cache reads and writes. `output_tokens` includes reasoning. Don't add `cache_read_tokens`, `cache_write_tokens` or `reasoning_tokens` again. `total_tokens` is the provider's reported total. The database also stores provider-specific token counts in `usage_details`.
- Tool definitions contribute to input. Generating tool arguments contributes to output. When the model receives the results, they count toward the next request's input. Sum usage across assistant rows for consumption, not for context size.
- The service stores reported costs as PostgreSQL `numeric` with `cost_source` set to `reported`. The event uses a decimal string. OpenAI and Anthropic adapters accept `usage.cost_usd` or `usage.cost` in USD. For `usage.cost`, the service assumes USD if the gateway omits `currency`. It never estimates prices.
- Missing metrics stay `NULL` and don't appear in the event. An interrupted stream can lose the final usage report. The Gemini SDK can't distinguish zero from an absent counter, so the service treats zero as unknown for Gemini. If Gemini reports only thinking tokens as output, `output_tokens` equals `reasoning_tokens`. Message history isn't a billing ledger.

The service doesn't send execution metrics to the model or tools. The `usage` event excludes response IDs, provider-specific details and private continuation state.

### Context budgets

Set `ai.agents.context_config` (`contextConfig` in Hasura) to `{"context_window":128000}` to enable context management for an agent. The default, `{}`, keeps full replay. Set the window to match the model and gateway. For example:

```json
{
  "context_window": 128000,
  "reserve_tokens": 16000,
  "tool_results": {"max_tokens": 8000, "prune_after_turns": 3},
  "recall": {"enabled": true, "max_results": 5, "max_tokens": 8000}
}
```

The service estimates the input before each model request, including instructions, tool definitions, and results. It starts with three bytes per token plus message overhead. These estimates aren't billing data or an exact tokenizer count.

If the provider reports more input tokens than the estimate, the service adjusts the next request in the same loop. For estimates below 1,024 tokens, it subtracts the difference from the input budget. For larger estimates, it divides the budget by the ratio of reported to estimated tokens, up to a factor of three.

Use only the settings in the table. Enter token counts, turn counts, and result limits as whole numbers without decimal points. The two compaction ratios accept decimals. The limits on `recall.max_results` and `recall.max_tokens` apply even when `recall.enabled` is `false`.

| Setting | Range | Effect |
| --- | --- | --- |
| `context_window` | 1,024 to 100,000,000 | Sets the total window in tokens. |
| `reserve_tokens` | 1 to `context_window` minus 1 | The service subtracts this from the window to get the input budget. The default is one eighth of the window. It doesn't set the provider's output limit. |
| `tool_results.max_tokens` | 64 to 100,000,000 | Caps each tool result on every model request, even below budget. The default is 8,000 tokens. |
| `tool_results.prune_after_turns` | 1 to 2,147,483,647 | Sets how many newer user messages make a result eligible for early pruning. The default is 3. Tool calls and approval requests don't start new turns. |
| `compaction.strategy` | `vcc` | Quotes excerpts from earlier turns. The default and only strategy is `vcc`. |
| `compaction.trigger_ratio` | Greater than `target_ratio` and at most 1 | Starts compaction at this fraction of the input budget. The default is 0.85. |
| `compaction.target_ratio` | Greater than 0 and below `trigger_ratio` | Sets the fraction of the input budget to aim for after compaction. The default is 0.35. |
| `compaction.keep_recent_tokens` | 1 to 100,000,000 | Limits how many tokens of recent history to keep, without splitting the current turn. The default is 24,000. |
| `compaction.max_summary_tokens` | 64 to 32,000 | Caps the quoted history. The default is 4,000 tokens. |
| `recall.enabled` | `true` or `false` | Adds the `recall` tool when you set a context window. The default is `true`. |
| `recall.max_results` | 1 to 20 | Limits the number of messages per page. The default is 5. |
| `recall.max_tokens` | 64 to 16,000 | Caps each recall response. The default is 8,000 tokens. The service also caps each page at `tool_results.max_tokens` and a quarter of the initial input budget, with a minimum cap of 64 tokens. |

Above 60% of the input budget, the service shortens eligible results to 64 tokens, oldest first. At the trigger ratio, [automatic compaction](#automatic-compaction) replaces earlier turns with excerpts. If the input still exceeds the budget, the service shortens more results, oldest first, regardless of age. Each shortened result includes the message ID unless the result comes from `recall`. PostgreSQL and SSE keep the full results.

If the service rejects the stored configuration, both `/messages` and `/approve-tools` return HTTP 400 `invalid context configuration` before streaming. Correct the settings or reset `context_config` to `{}`.

If the instructions, tool definitions, and current turn still don't fit, the stream returns `context budget exceeded` without calling the model. The user message stays in history. Try a shorter message in the same session. The service can now compact the oversized turn. If the error persists, shorten the instructions, remove unused tools, or increase `context_window` within the model's limit.

### Automatic compaction

With a context window, the service compacts earlier turns without another model call. You can override any of these defaults inside `contextConfig`. Omitted settings keep their defaults. For example, if you set only `target_ratio` under `compaction`, it must stay below 0.85, the default trigger ratio.

```json
{
  "context_window": 128000,
  "compaction": {
    "strategy": "vcc",
    "trigger_ratio": 0.85,
    "target_ratio": 0.35,
    "keep_recent_tokens": 24000,
    "max_summary_tokens": 4000
  }
}
```

The ratios apply to the input budget after the output reserve. Once the estimate reaches the trigger, the service works back from the latest user message. It keeps whole turns up to the recent token cap and aims for the target ratio. It always keeps the current turn, even across a tool approval. Tool results can still shrink to fit the budget.

The model sees earlier user and assistant excerpts, tool names, outcomes, and original message IDs as quoted history, not system instructions. This view fits the smaller of the summary cap and one eighth of the input budget. The service can omit it when the current turn needs the space. The application still sees the original conversation.

Before each model call, the stream sends `context_usage` with estimates, separate from the provider's `usage` event. The stream sends `context_compacted` first only if the service compacts more messages for that call. Reusing a checkpoint alone sends `context_usage` without `context_compacted`. For example, a call that compacts 87 messages sends both events:

```text
event: context_compacted
data: {"strategy":"vcc","estimated_tokens_before":103420,"estimated_tokens_after":24120,"messages_compacted":87,"messages_retained":12,"duration_ms":4}

event: context_usage
data: {"context_window":128000,"estimated_input_tokens":24120,"reserved_output_tokens":16000,"available_tokens":87880}
```

`messages_compacted` counts the messages the service just folded into the summary. `messages_retained` counts the messages that remain outside it. With a checkpoint, both counts start after the checkpoint, and `estimated_tokens_before` includes the cached summary in place of the earlier messages. After a cache miss, the first compaction counts the entire prefix again. Don't add these counts across calls to get a session total.

### Saved context estimates

Each saved assistant row has the same pre-request estimate as its `context_usage` event.
Read the latest assistant row, even if its estimate is missing:

```graphql
query LastContext($sessionID: uuid!) {
  aiAgentMessages(
    where: {sessionID: {_eq: $sessionID}, role: {_eq: "assistant"}}
    order_by: [{createdAt: desc}, {seq: desc}]
    limit: 1
  ) {
    contextWindow
    estimatedInputTokens
    reservedOutputTokens
    availableTokens
    contextCompaction
  }
}
```

The four token counts stay `NULL` for older rows and requests without context management.
`contextCompaction` holds the public `context_compacted` payload only when that request
compacted more messages. It never contains the excerpts. The estimate excludes the
reply and doesn't predict the next request. Replace it with the next live estimate.

Grant read access only to the necessary columns on the caller's own messages. The
meter doesn't need access to agent settings, checkpoints, or provider usage.
For session consumption, enable aggregates on those rows and query
`aiAgentMessageAggregate` with the session ID, `role: {_eq: "assistant"}` and
`turnID: {_is_null: false}`. Compare `count` with `count(columns: [totalTokens])`
to see how many requests contributed to `sum { totalTokens }`. Count each metric
separately because providers can omit individual fields.

### Context checkpoints

After compaction the service caches one summary per session in `ai.agent_context_checkpoints`. It stores the last covered message ID, timestamp, sequence, and a hash of the compiler version and agent settings. Keep this table private to the service. Its excerpts can include user messages.

Later requests read the checkpoint and the messages after it. The service reads up to 512 rows per page for replay and up to 64 per page for recall. A cold start or a change to the context policy, model, instructions, or tools can require a full replay. A cache failure doesn't stop a turn. Deleting the session removes its checkpoint.

Editing, deleting, or backfilling messages clears the checkpoint and advances the session's transcript revision. Moving a message does this for both sessions. PostgreSQL discards any checkpoint that a turn tries to save from an older revision. Appending new messages leaves the revision unchanged.

### Session recall

When you set a context window, the service adds a `recall` tool by default. Set `recall.enabled` to `false` to disable it without turning off context management. The model can search only the current session, including tool results from the current turn. It can also read a message by its UUID, which stays the same after the service saves it.

Choose one lookup per call. Reading a past search or database result doesn't run that tool again.

| Arguments | Result |
| --- | --- |
| `{"query":"horror 2026","limit":3}` | Up to three messages containing either term. Messages with both terms come first. |
| `{"recent":true,"limit":5}` | The latest five messages, newest first. Use this for follow-ups when you don't know the message IDs. |
| `{"expand":["<message UUID>"]}` | Original text, including public tool arguments. Supply up to 20 IDs in the order you want to read them. |
| `{"range":["<first UUID>","<last UUID>"]}` | Messages in chronological order, including both endpoints. |

Use short, distinctive keywords in `query` (up to 256 bytes). Search splits the query at whitespace and ignores case. It matches parts of words and ranks messages by the number of distinct terms they contain, newest first for ties.

For `query`, `recent`, and `range`, `limit` sets the number of messages per page. The service caps it at `recall.max_results` and may return fewer messages to fit the token budget. When you see `[more: request next page]`, repeat the call with the same limit and increase `page` by one. Pages start at 1.

An excerpt that starts partway through a message shows its starting byte, for example `[from byte_offset: 900]`. To read from the beginning, pass the message ID to `expand` with `byte_offset` set to 0.

To continue a clipped message, pass its ID and the next `byte_offset` to `expand`. For example, `{"expand":["<message UUID>"],"byte_offset":4000,"byte_limit":2000}` reads up to 2,000 bytes starting at byte 4,000. These fields work only with one ID. The default offset is 0. `expand` doesn't accept `offset` or `limit`.

Recall excludes previous recall results and private provider state. The application receives the result over SSE. If the arguments are invalid, the tool returns guidance on how to correct the call.

After the next user message, the service caps each earlier recall result at 64 tokens in model requests, even below budget. This cap applies regardless of `tool_results.max_tokens` and `tool_results.prune_after_turns`. The truncation note tells the model to repeat the lookup instead of showing an ID it can't expand. PostgreSQL and SSE keep the full result.

## Agent provider configuration

`AGENT_PROVIDERS` is a JSON array. Unset, empty, or whitespace-only values mean `[]`. Every declaration has a runtime instance `name`, an adapter `type`, and endpoint `configuration`:

```json
[
  {
    "name": "openai",
    "type": "openai_chat_completions",
    "configuration": {
      "base_url": "https://api.openai.com/v1",
      "headers": {
        "Authorization": "Bearer secret"
      }
    }
  }
]
```

A provider named `openai` exists only when this declaration is present. `OPENAI_API_KEY` and `OPENAI_ORG` remain auto-embeddings-only.

Four adapter types are available:

| Type | Base URL example | Resulting operation |
| --- | --- | --- |
| `openai_chat_completions` | `https://api.openai.com/v1` | `/v1/chat/completions` |
| `openai_responses` | `https://api.openai.com/v1` | `/v1/responses` |
| `anthropic_messages` | `https://api.anthropic.com` | `/v1/messages` |
| `google_gemini` | `https://generativelanguage.googleapis.com` | `/v1beta/models/{model}:streamGenerateContent` |

`name` is the identity stored in `ai.agents.provider`; `type` selects only the protocol adapter. Multiple names may use the same type, and each declaration gets an isolated reusable client, URL, and header set. Names contain 1–63 ASCII bytes and match `^[a-z0-9]+(?:[._-][a-z0-9]+)*$`. Adapter type names are valid instance names and no names are reserved. PostgreSQL enforces only the byte bound, Hasura exposes `provider` as `String!`, and no database table or GraphQL enum catalogs configured names.

Prefer the environment variable because process arguments can be observable. If the CLI flag is supplied, normal CLI precedence makes it override `AGENT_PROVIDERS`. The complete value is redacted from startup flag logs, and successful startup logs only a sorted name/type summary.

For Compose, export the JSON before starting the service; [`build/dev/docker/docker-compose.yaml`](build/dev/docker/docker-compose.yaml) passes it through and defaults to `[]`:

```bash
export AGENT_PROVIDERS='[{"name":"gateway.primary-test","type":"openai_chat_completions","configuration":{"base_url":"http://host.docker.internal:11434/v1"}}]'
make dev-env-up
```

The equivalent direct CLI form is supported but is less private:

```bash
ai serve --agent-providers='[{"name":"openai","type":"openai_chat_completions","configuration":{"base_url":"https://api.openai.com/v1","headers":{"Authorization":"Bearer secret"}}}]'
```

### Validation and wire behavior

- Parsing is strict and atomic. All required fields, duplicate keys, unknown fields, adapter types, names, URLs, and headers are validated before any provider is published or PostgreSQL is opened.
- `configuration.headers` may be omitted or `{}`; explicit `null` is rejected. Header values must be strings and names must be unique case-insensitively.
- Base URLs must be absolute HTTP(S) URLs with a host and without user information, query, or fragment. Trusted loopback, private-network, IPv6, and plain HTTP endpoints are allowed.
- Supply a base, not a complete operation URL. The service appends the canonical operation shown above and fixes Gemini's API version to `v1beta`.
- Common transport-owned headers and adapter SDK-owned headers are rejected. Explicit authentication headers such as `Authorization`, `x-api-key`, and `x-goog-api-key` are allowed.
- Redirects are refused so configured credentials cannot be forwarded to another location. Both OpenAI adapters and Anthropic Messages use two explicit retries.
- The adapters use only the declared endpoint and headers. Ambient SDK credentials, endpoints, Google ADC/Vertex project and location settings, and OpenAI/Anthropic environment settings cannot alter agent requests.
- Configuration and upstream errors are sanitized: raw JSON, complete configured URLs, header values, credentials, response bodies, and SDK configuration are not emitted in events or logs.

Every replica must receive an identical `AGENT_PROVIDERS` value. There is no provider discovery endpoint or cross-replica synchronization; changing declarations requires updating and restarting every replica consistently. Removing a declaration does not mutate or delete stored agents.

First-class injection through Nhost Cloud, `nhost.toml`, and `nhost dev` remains a follow-up in the external configuration surface. Raw service environment/flags and the development Compose pass-through are the supported configuration paths here.

### OpenAI Responses

Use `openai_responses` for OpenAI models served through the Responses API. The adapter is stateless: it sends the stored conversation and sets `store: false` and `include: ["reasoning.encrypted_content"]` on every request. It translates Nhost function calls and results to Responses input items. For reasoning models, encrypted reasoning items are retained with persisted tool calls and replayed during the continuation without being exposed in public SSE events. The adapter streams text, refusals, function calls, and terminal reasons through the same Nhost agent event contract as the other adapters. Before configuring a non-OpenAI target, verify that it supports the streamed Responses subset used by agents: text and refusal deltas, function calls, terminal reasons, and the required `include: ["reasoning.encrypted_content"]` request value.

```json
[
  {
    "name": "openai-responses",
    "type": "openai_responses",
    "configuration": {
      "base_url": "https://api.openai.com/v1",
      "headers": {
        "Authorization": "Bearer secret"
      }
    }
  }
]
```

### OpenAI-compatible gateways and Ollama

Use `openai_chat_completions` for OpenAI itself, OpenAI-compatible gateways, and Ollama unless the target explicitly implements the Responses API. For example, a Cloudflare AI Gateway compatible base is:

```text
https://gateway.ai.cloudflare.com/v1/{account_id}/{gateway_id}/compat
```

For local Ollama, use `http://localhost:11434/v1` when the AI binary runs on the host or `http://host.docker.internal:11434/v1` from the development container. Headers may be omitted for a zero-auth endpoint. Compatibility covers the streamed Chat Completions subset used by agents: text deltas, function tool calls, finish reasons, cancellation, and multi-turn tool execution.

Every Chat Completions request includes `"stream_options": {"include_usage": true}`. The target must accept or ignore this field. Usage can arrive in a final chunk with an empty `choices` array. If the target returns no usage, the token and cost columns stay `NULL` and the service sends no `usage` event.

## HTTP endpoints

- `GET /healthz` — service health
- `GET /v1/version` — service version
- `POST /v1/webhooks/auto-embeddings-configuration` — synchronize configuration changes
- `POST /v1/webhooks/generate-embeddings` — generate an embedding for database functions
- `POST /v1/agents/sessions/:sessionID/messages` — stream an agent response
- `POST /v1/agents/sessions/:sessionID/approve-tools` — approve pending tool calls
- `POST /v1/knowledge/search` — search documents, memories, rows with auto-embeddings, and optional Storage files (5 results by default, up to 20)
- `POST /v1/knowledge/read` — read text using a search result's `ref` (8 KiB by default, up to 32 KiB)

Both Knowledge routes check the caller's current Hasura permissions. For documents and memories, search scans each source for up to 128 keyword matches, then up to 128 rows for semantic matches. The scans share an 8 MiB transfer limit per source. Each replica caches up to 8,192 passages within a 16 MiB budget. A response with `"partial": true` means coverage was incomplete. For example, if the cache lacks a current vector or the provider times out, search still returns keyword matches.

Search includes all available sources by default. To narrow the search, send a nonempty `source_types` list. For example, `{"query":"refund","source_types":["auto_embeddings"]}` searches only application rows. The other values are `document`, `memory`, and `storage`.

To find the pinned preference, post `{"query":"metric","source_types":["memory"]}` to `/v1/knowledge/search` with the caller's JWT. Send the first result's `ref` as the `ref` field in a POST to `/v1/knowledge/read`. Use `next_byte_offset` as `byte_offset` to continue. Offsets count UTF-8 bytes. If the content changed, read returns `"changed":true` and starts at byte zero. A reference grants no access. Hidden and deleted entries both return HTTP 404.

For auto-embeddings, Knowledge reads tracked tables through Hasura, not the existing search functions. The caller needs a list query, a single readable primary key (`uuid`, `Int`, `bigint`, or a nonempty string up to 512 bytes), and at least one readable text field from the worker query. Knowledge supports direct scalar selections and aliases, not nested selections. It joins visible text values with newlines. Pass the entire `ref` back to read the current text.

**Search can send the query to existing auto-embedding providers even when `KNOWLEDGE_EMBEDDING` is unset.** For semantic matches, the caller must also see the vector and every input value. A null value prevents scoring. For `bigint` keys outside the safe integer range, use Hasura's `stringify_numeric_types` setting to avoid rounding in the worker. If the table has an `outdated` flag, the caller must see `false`. Otherwise, freshness depends on the worker. Keyword matches need no provider.

Search checks up to four application tables. Where Hasura supports `_or` and `_ilike`, search first asks for up to 128 keyword matches across the readable text fields. This can find rows beyond the first 1,000. Search then scans in primary key order for semantic matches and other literal matches, including text that spans fields. Both passes share a limit of 32 pages, 1,000 rows, or 16 MiB per table. Each request uses up to three combinations of provider, model, and dimensions across all sources. Search reports incomplete coverage with `partial` when it reaches a scan limit or a provider fails.

The webhook routes require the `X-AI-Webhook-Secret` header to match `AI_WEBHOOK_SECRET` (or `--ai-webhook-secret`). The service refuses to start without it, and Hasura must have the same variable because the auto-embeddings event trigger reads it to authenticate its calls.

## Getting started

The easiest way to run the service is through Nhost. For self-hosting, use [`build/dev/docker/docker-compose.yaml`](build/dev/docker/docker-compose.yaml) as a reference. PostgreSQL needs `vector`, `http`, and `pg_jsonschema`.

### Knowledge permissions

The AI service tracks `ai.knowledge_documents` and `ai.knowledge_memories` in Hasura without granting access to any role. Set permissions for each table separately in Hasura.

For personal memories, use `{"user_id":{"_eq":"X-Hasura-User-Id"}}` as the select, update, and delete filter and the insert and update check. Preset `user_id` from `X-Hasura-User-Id` on insert. Allow `content` and `always_present` for inserts and edits. Grant select on `content` and `always_present` for pins. Add `id` for search and read. Use `session_id` for provenance, not ownership.

For shared documents (up to 1 MiB each), link `group_id` to your membership table with a manual relationship. Filter on the caller's membership through that relationship. Changes take effect without rebuilding the index. Knowledge needs Hasura schema introspection and access to the queries it builds. A strict operation allowlist can block discovery or retrieval.

### Knowledge downgrades

Downgrading below migration 15 closes pending Knowledge approvals. Unstarted calls become `denied` and calls with unknown outcomes become `interrupted`. Check the current data before requesting an interrupted write again. Send a new message for any calls you still need.

Downgrading below migration 14 drops the private index. After you upgrade, the service rebuilds it if you enable indexing.

**Before you downgrade below migration 13**, back up both tables and export your Hasura project metadata. The downgrade drops both tables, and upgrading again creates empty tables. If Hasura reloads metadata while the tables are missing, tracking them again can erase their permissions and relationships. After you upgrade again, restore the data and reapply your project metadata. When you restore rows with `INSERT` or `COPY`, the insert trigger sets `created_at` and `updated_at` to `now()` and resets `content_version` to 1.

## Contributing

Refer to the monorepo [contribution guide](../../CONTRIBUTING.md) and the service [development guide](DEVELOPMENT.md).
