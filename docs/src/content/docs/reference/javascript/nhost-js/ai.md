---
title: AI
---

This is the main module to interact with Nhost's AI agents.
Typically you would use this module via the main [Nhost client](/reference/javascript/nhost-js/main#createclient)
but you can also use it directly if you have a specific use case.

# Import

```ts
import { createClient } from "@nhost/nhost-js";
import type { AgentEvent } from "@nhost/nhost-js/ai";
```

# Usage

[Deploy the current AI service](/products/ai#deploy-the-current-service)
and pass its public API base URL as `aiUrl` to `createClient` or
`createServerClient`. Include the API prefix (`/v1` by default), as in
`https://ai.example.com/v1`. The derived project URL does not target this
separate deployment, and the legacy Graphite API is not compatible.
Your app supplies an agent ID, not a provider name or credentials.

Create a session for an existing agent and stream typed events back from a
`sendMessage` call:

```ts
const nhost = createClient({
  subdomain: "local",
  region: "local",
  aiUrl: "https://ai.example.com/v1",
});

const session = await nhost.ai.newAgentSession({ agentID: "agent-uuid" });

const collected: AgentEvent[] = [];
for await (const event of session.sendMessage("Hello agent")) {
  collected.push(event);

  if (event.type === "content_delta") {
    // Stream a token to stdout, build up an in-progress reply, etc.
  } else if (event.type === "tool_call") {
    // The agent is invoking a tool — `event.input` is the parsed arguments.
  } else if (event.type === "tool_result") {
    // Result of the tool call — `event.content` is whatever the tool returned.
  } else if (event.type === "done") {
    // The service finished the turn. Check for any earlier error event.
  }
}
```

A `done` event confirms the service finished the turn, not that it succeeded.
The service can emit `error` and then `done` when it hits the iteration limit.
Without `done`, the turn may have failed, paused for approval, or lost its
connection. Handle `stop_reason` separately for truncated replies or refusals.
Let the iterator finish before sending another request on the same session;
the service can still hold the session lock when it sends `done`.

# Context and usage

With [context management](/products/ai/agents/context-management), each model
request starts with a `context_usage` estimate. A `context_compacted` event
comes first if the service compacted more history. Use the latest estimate
for a context meter. A separate `usage` event reports provider metrics when
available, even without context management. A single turn can include several
model requests, including after tool approval.

Call `session.getContextUsage()` to restore the most recent saved estimate.
Use `session.getUsageSummary()` for totals with reporting coverage and
`session.getTurnMetrics()` for individual requests and tools. These opt-in
[GraphQL reads](/products/ai/agents/sessions-and-streaming#saved-session-metrics)
don't change the permissions required to resume a session.

# Tool approval

If any tool call requires approval, the service pauses the entire batch.
The `approval_required` event lets you approve or deny each call. Await the
decision method before advancing the iterator to continue streaming. Use
`rawArguments` to inspect the original string before approving:

```ts
const nhost = createClient({
  subdomain: "local",
  region: "local",
  aiUrl: "https://ai.example.com/v1",
});
const session = await nhost.ai.newAgentSession({ agentID: "agent-uuid" });

const seen: string[] = [];
for await (const event of session.sendMessage("Search for X")) {
  seen.push(event.type);

  if (event.type === "approval_required") {
    // Inspect event.toolCalls and decide. Other options:
    //   - event.denyAll()
    //   - event.approve(['tc_1'])
    //   - event.deny(['tc_1'])
    //   - event.respond([{ toolCallID: 'tc_1', approved: true }])
    await event.approveAll();
  }
}
```

# Resuming an existing session

Use `resumeSession` to fetch the stored messages of a session and continue
the conversation. This requires [permission to read `tool_calls`](/products/ai/agents#aiagent_messages).
The returned session has a populated `history` field plus the same
`sendMessage` as a new session:

```ts
const nhost = createClient({
  subdomain: "local",
  region: "local",
  aiUrl: "https://ai.example.com/v1",
});

const session = await nhost.ai.resumeSession({
  sessionID: "existing-session-id",
});

// Inspect past messages — assistant text and tool calls are flattened into
// separate entries so `history` can be iterated with the same switch as
// live events.
for (const msg of session.history) {
  if (msg.type === "user") {
    // render the user bubble
  } else if (msg.type === "assistant") {
    // render the assistant bubble
  } else if (msg.type === "tool_call") {
    // render the tool invocation — msg.name, msg.input
  } else if (msg.type === "tool_result") {
    // render the tool result — msg.toolName, msg.content
  }
}

// The session continues — sendMessage targets the same conversation.
const stream = session.sendMessage("anything else?");
for await (const _event of stream) {
  /* drain */
}
```

If the last history entry is a `tool_call`, all tool calls with the same `id`
belong to the pending batch. The `id` groups calls from one assistant message;
use `toolCallID` to identify each call in your decisions. Review the batch
before submitting one decision per call. The service checks that the batch
is still pending. This continues the turn without sending a new user message:

```ts
const nhost = createClient({
  subdomain: "local",
  region: "local",
  aiUrl: "https://ai.example.com/v1",
});
const session = await nhost.ai.resumeSession({
  sessionID: "existing-session-id",
});

const seen: AgentEvent["type"][] = [];
const last = session.history.at(-1);
if (last?.type === "tool_call") {
  const pending = session.history
    .filter((entry) => entry.type === "tool_call")
    .filter((entry) => entry.id === last.id);

  // Review each call's name and rawArguments. This example denies all calls.
  const decisions = pending.map(({ toolCallID }) => {
    if (!toolCallID) {
      throw new Error("Pending tool call has no ID");
    }
    return { toolCallID, approved: false };
  });

  for await (const event of session.resumeToolDecisions(decisions)) {
    seen.push(event.type);
    if (event.type === "approval_required") {
      // Review the next batch; this example also denies it.
      await event.denyAll();
    }
  }
}
```

# Classes

## AgentSession

A handle to an existing agent session. Create one with `Client.newAgentSession`,
`Client.resumeSession`, or `Client.agentSession`.

### Constructors

#### Constructor

```ts
new AgentSession(params: object): AgentSession;
```

##### Parameters

| Parameter               | Type                                                                                                                                                                                                                                                            |
| ----------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `params`                | \{ `agentID?`: `string`; `baseURL`: `string`; `enhancedFetch`: [`FetchFunction`](./fetch#fetchfunction); `graphqlClient?`: [`Client`](./graphql#client); `history?`: [`AgentHistoryMessage`](#agenthistorymessage)[]; `id`: `string`; `userID?`: `string`; \} |
| `params.agentID?`       | `string`                                                                                                                                                                                                                                                        |
| `params.baseURL`        | `string`                                                                                                                                                                                                                                                        |
| `params.enhancedFetch`  | [`FetchFunction`](./fetch#fetchfunction)                                                                                                                                                                                                                       |
| `params.graphqlClient?` | [`Client`](./graphql#client)                                                                                                                                                                                                                                   |
| `params.history?`       | [`AgentHistoryMessage`](#agenthistorymessage)[]                                                                                                                                                                                                                 |
| `params.id`             | `string`                                                                                                                                                                                                                                                        |
| `params.userID?`        | `string`                                                                                                                                                                                                                                                        |

##### Returns

[`AgentSession`](#agentsession)

### Properties

| Property                                 | Modifier   | Type                                            | Description                                                                                                                                                                                                      |
| ---------------------------------------- | ---------- | ----------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| <a id="property-agentid"></a> `agentID?` | `readonly` | `string`                                        | -                                                                                                                                                                                                                |
| <a id="property-history"></a> `history`  | `readonly` | [`AgentHistoryMessage`](#agenthistorymessage)[] | Messages already persisted on this session. Empty for sessions returned by `newAgentSession`; populated for sessions returned by `resumeSession`. Live events from `sendMessage` are not appended to this array. |
| <a id="property-id"></a> `id`            | `readonly` | `string`                                        | -                                                                                                                                                                                                                |
| <a id="property-userid"></a> `userID?`   | `readonly` | `string`                                        | Hasura user id stored on the session row, when available.                                                                                                                                                        |

### Methods

#### getContextUsage()

```ts
getContextUsage(options?: RequestInit): Promise<ContextUsageEvent | null>;
```

Read the last saved assistant request's pre-request estimate. Returns null
when no request is visible or the latest one has no snapshot.

##### Parameters

| Parameter  | Type          |
| ---------- | ------------- |
| `options?` | `RequestInit` |

##### Returns

`Promise`&lt;[`ContextUsageEvent`](#contextusageevent) \| `null`&gt;

#### getTurnMetrics()

```ts
getTurnMetrics(input?: TurnMetricsOptions, options?: RequestInit): Promise<TurnMetricsPage>;
```

Read saved model and tool steps newest first. A turn can span pages.
Group steps by turnID, not by assistant message or approval request.

##### Parameters

| Parameter  | Type                                        |
| ---------- | ------------------------------------------- |
| `input?`   | [`TurnMetricsOptions`](#turnmetricsoptions) |
| `options?` | `RequestInit`                               |

##### Returns

`Promise`&lt;[`TurnMetricsPage`](#turnmetricspage)&gt;

#### getUsageSummary()

```ts
getUsageSummary(options?: RequestInit): Promise<SessionUsageSummary>;
```

Sum reported usage across visible saved requests, without reading message
content. Requires aggregation permission on ai.agent_messages.

##### Parameters

| Parameter  | Type          |
| ---------- | ------------- |
| `options?` | `RequestInit` |

##### Returns

`Promise`&lt;[`SessionUsageSummary`](#sessionusagesummary)&gt;

#### resumeToolDecisions()

```ts
resumeToolDecisions(decisions: readonly ApprovalDecision[], options?: RequestInit): AgentResponseStream;
```

Submit decisions for a pending tool batch after leaving the original stream.
Pass one explicit decision per currently pending tool call. An empty list
or a duplicate tool call ID throws before any request is made. The service
checks that the batch is still pending and rejects missing or stale IDs.
This continues the same turn without sending another user message.

The request starts when you begin iterating the stream. Read until the
iterator ends. If you stop early, the SDK cancels the request, which can
interrupt the turn.

##### Parameters

| Parameter   | Type                                               |
| ----------- | -------------------------------------------------- |
| `decisions` | readonly [`ApprovalDecision`](#approvaldecision)[] |
| `options?`  | `RequestInit`                                      |

##### Returns

[`AgentResponseStream`](#agentresponsestream)

#### sendMessage()

```ts
sendMessage(message: string, options?: RequestInit): AgentResponseStream;
```

Send a message to the agent and stream back typed events.

The request starts when you begin iterating the stream. Read until the
iterator ends. If you stop early, the SDK cancels the request, which can
interrupt the turn.

When an `approval_required` event arrives, call one of its decision
methods before advancing the iterator. The same iterator then continues
with events from the approval response.

##### Parameters

| Parameter  | Type          |
| ---------- | ------------- |
| `message`  | `string`      |
| `options?` | `RequestInit` |

##### Returns

[`AgentResponseStream`](#agentresponsestream)

# Interfaces

## AgentResponseStream

The stream returned by [AgentSession.sendMessage](#sendmessage) or [AgentSession.resumeToolDecisions](#resumetooldecisions).

### Extends

- `AsyncIterable`&lt;[`AgentEvent`](#agentevent)&gt;

---

## ApprovalDecision

An explicit decision for a single tool call in a pending batch.

### Properties

#### approved

```ts
approved: boolean;
```

#### toolCallID

```ts
toolCallID: string;
```

---

## ApprovalRequiredEvent

Approval request for one or more pending tool calls.

The SDK yields this event after the HTTP response that requested approval
closes. Await one of the `approve*` / `deny*` / `respond` methods before
advancing the iterator to continue streaming the same turn.

If you leave the iterator or advance without submitting decisions, the
agent remains waiting. Use `resumeToolDecisions` to submit decisions later.

### Properties

#### toolCalls

```ts
toolCalls: object[];
```

| Name               | Type      | Description                                                         |
| ------------------ | --------- | ------------------------------------------------------------------- |
| `id`               | `string`  | -                                                                   |
| `input`            | `unknown` | -                                                                   |
| `name`             | `string`  | -                                                                   |
| `rawArguments`     | `string`  | Original argument string for review or validation before approving. |
| `requiresApproval` | `boolean` | -                                                                   |

#### type

```ts
type: "approval_required";
```

### Methods

#### approve()

```ts
approve(toolCallIDs: string[]): Promise<void>;
```

Approve the listed tool call ids; any not listed are denied.

##### Parameters

| Parameter     | Type       |
| ------------- | ---------- |
| `toolCallIDs` | `string`[] |

##### Returns

`Promise`&lt;`void`&gt;

#### approveAll()

```ts
approveAll(): Promise<void>;
```

Approve every pending tool call in this event.

##### Returns

`Promise`&lt;`void`&gt;

#### deny()

```ts
deny(toolCallIDs: string[]): Promise<void>;
```

Deny the listed tool call ids; any not listed are approved.

##### Parameters

| Parameter     | Type       |
| ------------- | ---------- |
| `toolCallIDs` | `string`[] |

##### Returns

`Promise`&lt;`void`&gt;

#### denyAll()

```ts
denyAll(): Promise<void>;
```

Deny every pending tool call in this event.

##### Returns

`Promise`&lt;`void`&gt;

#### respond()

```ts
respond(decisions: readonly ApprovalDecision[]): Promise<void>;
```

Submit exactly one decision for every tool call in this event.

##### Parameters

| Parameter   | Type                                               |
| ----------- | -------------------------------------------------- |
| `decisions` | readonly [`ApprovalDecision`](#approvaldecision)[] |

##### Returns

`Promise`&lt;`void`&gt;

---

## AssistantHistoryMessage

A persisted assistant message, which may have no text.

### Properties

#### content

```ts
content: string;
```

#### createdAt

```ts
createdAt: string;
```

#### id

```ts
id: string;
```

#### type

```ts
type: "assistant";
```

---

## Client

AI client interface.

### Properties

#### baseURL

```ts
baseURL: string;
```

Public API base URL for the AI service, such as `https://ai.example.com/v1`.

### Methods

#### agentSession()

```ts
agentSession(sessionID: string, agentID?: string): AgentSession;
```

Get a handle when you already know the session ID and don't need its
stored history. To load the history, use [Client.resumeSession](#resumesession).

##### Parameters

| Parameter   | Type     |
| ----------- | -------- |
| `sessionID` | `string` |
| `agentID?`  | `string` |

##### Returns

[`AgentSession`](#agentsession)

#### newAgentSession()

```ts
newAgentSession(input: NewAgentSessionInput, options?: RequestInit): Promise<AgentSession>;
```

Create a new agent session via GraphQL and return a handle for sending
messages to it.

`options` is forwarded to the underlying GraphQL request — e.g. pass
`{ headers: { 'x-hasura-role': 'user' } }` to impersonate a role for
this single call without installing role middleware globally.

##### Parameters

| Parameter  | Type                                            |
| ---------- | ----------------------------------------------- |
| `input`    | [`NewAgentSessionInput`](#newagentsessioninput) |
| `options?` | `RequestInit`                                   |

##### Returns

`Promise`&lt;[`AgentSession`](#agentsession)&gt;

#### pushChainFunction()

```ts
pushChainFunction(chainFunction: ChainFunction): void;
```

Add a middleware function to the AI client's fetch chain. The main Nhost
client uses this to attach authentication and admin-session middleware.

##### Parameters

| Parameter       | Type                                      |
| --------------- | ----------------------------------------- |
| `chainFunction` | [`ChainFunction`](./fetch#chainfunction) |

##### Returns

`void`

#### resumeSession()

```ts
resumeSession(input: ResumeSessionInput, options?: RequestInit): Promise<AgentSession>;
```

Resume an existing agent session: fetch its stored messages via GraphQL
and return an [AgentSession](#agentsession) whose `history` field is populated
with the past exchange. The returned session's `sendMessage` continues
the same conversation. If the last history entry is a `tool_call`, all
tool calls with the same `id` are the pending batch. Review them and use
`resumeToolDecisions` before sending a new message.

The role needs `select` on the [message history columns](/products/ai/agents#aiagent_messages),
including `seq` for ordering, plus `ai.agent_messages.tool_calls` for tool calls
and pending approvals. Only grant access to `tool_calls` to trusted clients:
it can contain private provider data. Otherwise, use `agentSession(sessionID)`
and query only the history fields you need.

`options` is forwarded to the GraphQL query — useful for per-call role
impersonation or an `AbortSignal`. Pass request options separately to
`sendMessage` or `resumeToolDecisions` for streaming requests.

##### Parameters

| Parameter  | Type                                        |
| ---------- | ------------------------------------------- |
| `input`    | [`ResumeSessionInput`](#resumesessioninput) |
| `options?` | `RequestInit`                               |

##### Returns

`Promise`&lt;[`AgentSession`](#agentsession)&gt;

---

## ContentDeltaEvent

A chunk of streamed text from the agent's reply.

### Properties

#### content

```ts
content: string;
```

#### type

```ts
type: "content_delta";
```

---

## ContextCompactedEvent

The service compacted earlier turns before this request's `context_usage`.
Reusing an existing checkpoint alone does not produce this event.

### Properties

#### durationMs

```ts
durationMs: number;
```

#### estimatedTokensAfter

```ts
estimatedTokensAfter: number;
```

#### estimatedTokensBefore

```ts
estimatedTokensBefore: number;
```

#### messagesCompacted

```ts
messagesCompacted: number;
```

Messages newly compacted for this request, not a session total.

#### messagesRetained

```ts
messagesRetained: number;
```

#### strategy

```ts
strategy: "vcc";
```

#### type

```ts
type: "context_compacted";
```

---

## ContextUsageEvent

Estimated input for one model request, sent when the agent has a context window.

### Properties

#### availableTokens

```ts
availableTokens: number;
```

Remaining input budget after reserving space for the reply.

#### contextWindow

```ts
contextWindow: number;
```

#### estimatedInputTokens

```ts
estimatedInputTokens: number;
```

#### reservedOutputTokens

```ts
reservedOutputTokens: number;
```

#### type

```ts
type: "context_usage";
```

---

## DoneEvent

The service finished the turn. This does not imply success: an `error`
can precede `done`. A closed stream without `done` does not confirm completion.

Let the iterator finish before sending another request on the same session.
The service may still hold the session lock when it sends `done`. If you
stop reading early and the next request returns `409 session is busy`,
retry after the previous request has had time to release the lock.

### Properties

#### type

```ts
type: "done";
```

---

## ErrorEvent

A failure reported after the stream has started. The iteration-limit error
can be followed by `done`; other errors end the stream without `done`.

### Properties

#### error

```ts
error: string;
```

#### type

```ts
type: "error";
```

---

## MetricTotal

A sum over just the requests that reported this field.

### Type Parameters

| Type Parameter                    | Default type |
| --------------------------------- | ------------ |
| <a id="type-parameter-t"></a> `T` | `number`     |

### Properties

#### reported

```ts
reported: number;
```

Compare with SessionUsageSummary.requests to identify partial sums.

#### total

```ts
total: T | null;
```

Null if no request reported this metric. A reported zero counts.

---

## NewAgentSessionInput

Input for [Client.newAgentSession](#newagentsession).

### Properties

#### agentID

```ts
agentID: string;
```

The agent to create a session for.

---

## ResumeSessionInput

Input for [Client.resumeSession](#resumesession).

### Properties

#### sessionID

```ts
sessionID: string;
```

The existing session to resume.

---

## SessionUsageSummary

Consumption across saved requests, not the current context size or a billing ledger.

### Properties

#### cacheReadTokens

```ts
cacheReadTokens: MetricTotal;
```

#### cacheWriteTokens

```ts
cacheWriteTokens: MetricTotal;
```

#### costUSD

```ts
costUSD: MetricTotal<string>;
```

#### inputTokens

```ts
inputTokens: MetricTotal;
```

#### outputTokens

```ts
outputTokens: MetricTotal;
```

#### reasoningTokens

```ts
reasoningTokens: MetricTotal;
```

#### requests

```ts
requests: number;
```

#### toolCalls

```ts
toolCalls: number;
```

Saved tool results, including denied and skipped calls.

#### totalTokens

```ts
totalTokens: MetricTotal;
```

---

## StopReasonEvent

Emitted when the agent's response was cut short for a non-normal reason.

Currently fires for `max_tokens` (response was truncated at the model's
output limit) and `refusal` (the model declined to answer). Normal
completions (`end_turn`) and tool-use turns do not emit this event.

### Properties

#### reason

```ts
reason: "max_tokens" | "refusal";
```

#### type

```ts
type: "stop_reason";
```

---

## ToolCallEvent

A complete tool invocation prepared by the agent.

### Properties

#### input

```ts
input: unknown;
```

#### name

```ts
name: string;
```

#### rawArguments?

```ts
rawArguments?: string;
```

Original argument string, if the service supplied one.

#### toolCallID

```ts
toolCallID: string;
```

#### type

```ts
type: "tool_call";
```

---

## ToolCallHistoryMessage

A tool call stored on a persisted assistant message.

### Properties

#### createdAt

```ts
createdAt: string;
```

#### id

```ts
id: string;
```

Database id of the assistant message that carried this tool call.

#### input

```ts
input: unknown;
```

#### name

```ts
name: string;
```

#### rawArguments?

```ts
rawArguments?: string;
```

Original argument string, if it was stored with the tool call.

#### toolCallID?

```ts
toolCallID?: string;
```

#### type

```ts
type: "tool_call";
```

---

## ToolDeniedEvent

A tool call denied by the user.

### Properties

#### content

```ts
content: string;
```

#### toolCallID

```ts
toolCallID: string;
```

#### toolName

```ts
toolName: string;
```

#### type

```ts
type: "tool_denied";
```

---

## ToolResultEvent

The result returned from executing a tool.

### Properties

#### content

```ts
content: string;
```

#### toolCallID

```ts
toolCallID: string;
```

#### toolName

```ts
toolName: string;
```

#### type

```ts
type: "tool_result";
```

---

## ToolResultHistoryMessage

A persisted tool result.

### Properties

#### content

```ts
content: string;
```

#### createdAt

```ts
createdAt: string;
```

#### id

```ts
id: string;
```

#### toolCallID?

```ts
toolCallID?: string;
```

#### toolName

```ts
toolName: string;
```

#### type

```ts
type: "tool_result";
```

---

## ToolUseStartEvent

Emitted when the agent starts using a tool, before arguments are known.

### Properties

#### name

```ts
name: string;
```

#### type

```ts
type: "tool_use_start";
```

---

## TurnMetric

One saved model request or tool result. Does not include message content.

### Properties

#### compaction

```ts
compaction: ContextCompactedEvent | null;
```

#### context

```ts
context: ContextUsageEvent | null;
```

#### createdAt

```ts
createdAt: string;
```

#### durationMs

```ts
durationMs: number | null;
```

#### id

```ts
id: string;
```

#### model

```ts
model: string | null;
```

#### provider

```ts
provider: string | null;
```

#### role

```ts
role: "assistant" | "tool";
```

#### status

```ts
status: string | null;
```

#### stopReason

```ts
stopReason: string | null;
```

#### timeToFirstTokenMs

```ts
timeToFirstTokenMs: number | null;
```

#### toolName

```ts
toolName: string | null;
```

#### turnID

```ts
turnID: string;
```

#### usage

```ts
usage: UsageEvent | null;
```

---

## TurnMetricsCursor

Position in the session's message order. Keep the sequence as a decimal string.

### Properties

#### createdAt

```ts
createdAt: string;
```

#### seq

```ts
seq: string;
```

---

## TurnMetricsOptions

### Properties

#### before?

```ts
before?: TurnMetricsCursor;
```

Pass the previous page's nextCursor to load older steps.

#### limit?

```ts
limit?: number;
```

Maximum number of steps, not turns. Defaults to 20, at most 100.

---

## TurnMetricsPage

### Properties

#### nextCursor

```ts
nextCursor: TurnMetricsCursor | null;
```

#### steps

```ts
steps: TurnMetric[];
```

---

## UsageEvent

Provider-reported usage for one model request. A turn can make several
requests. Missing fields mean the provider did not report those metrics.

### Properties

#### cacheReadTokens?

```ts
cacheReadTokens?: number;
```

#### cacheWriteTokens?

```ts
cacheWriteTokens?: number;
```

#### costUSD?

```ts
costUSD?: string;
```

Reported USD cost as a decimal string, without rounding.

#### inputTokens?

```ts
inputTokens?: number;
```

Includes cache reads and writes.

#### outputTokens?

```ts
outputTokens?: number;
```

Includes reasoning tokens.

#### reasoningTokens?

```ts
reasoningTokens?: number;
```

#### totalTokens?

```ts
totalTokens?: number;
```

#### type

```ts
type: "usage";
```

---

## UserHistoryMessage

A user message already persisted in an agent session.

### Properties

#### content

```ts
content: string;
```

#### createdAt

```ts
createdAt: string;
```

#### id

```ts
id: string;
```

#### type

```ts
type: "user";
```

# Type Aliases

## AgentEvent

```ts
type AgentEvent =
  | ContextUsageEvent
  | ContextCompactedEvent
  | ContentDeltaEvent
  | UsageEvent
  | ToolUseStartEvent
  | ToolCallEvent
  | ToolResultEvent
  | ApprovalRequiredEvent
  | ToolDeniedEvent
  | StopReasonEvent
  | ErrorEvent
  | DoneEvent;
```

---

## AgentHistoryMessage

```ts
type AgentHistoryMessage =
  | UserHistoryMessage
  | AssistantHistoryMessage
  | ToolCallHistoryMessage
  | ToolResultHistoryMessage;
```

# Functions

## createAPIClient()

```ts
function createAPIClient(
  baseURL: string,
  graphqlClient: Client,
  chainFunctions?: ChainFunction[],
): Client;
```

Create an AI API client.

The client uses GraphQL to create sessions and load conversation history.
It uses the AI service to stream agent responses and submit tool decisions.

### Parameters

| Parameter         | Type                                        | Default value | Description                                                                          |
| ----------------- | ------------------------------------------- | ------------- | ------------------------------------------------------------------------------------ |
| `baseURL`         | `string`                                    | `undefined`   | Public API base URL for the AI service, including its API prefix (`/v1` by default). |
| `graphqlClient`   | [`Client`](./graphql#client)               | `undefined`   | The GraphQL client used to create and load sessions.                                 |
| `chainFunctions?` | [`ChainFunction`](./fetch#chainfunction)[] | `[]`          | Initial middleware chain for the AI HTTP fetcher.                                    |

### Returns

[`Client`](#client)
