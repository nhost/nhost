/**
 * This is the main module to interact with Nhost's AI agents.
 * Typically you would use this module via the main [Nhost client](/reference/javascript/nhost-js/main#createclient)
 * but you can also use it directly if you have a specific use case.
 *
 * ## Import
 *
 * ```ts
 * import { createClient } from '@nhost/nhost-js';
 * import type { AgentEvent } from '@nhost/nhost-js/ai';
 * ```
 *
 * ## Usage
 *
 * [Deploy the current AI service](/products/ai#deploy-the-current-service)
 * and pass its public API base URL as `aiUrl` to `createClient` or
 * `createServerClient`. Include the API prefix (`/v1` by default), as in
 * `https://ai.example.com/v1`. The derived project URL does not target this
 * separate deployment, and the legacy Graphite API is not compatible.
 * Your app supplies an agent ID, not a provider name or credentials.
 *
 * Create a session for an existing agent and stream typed events back from a
 * `sendMessage` call:
 *
 * {@includeCode ./__tests__/docstrings.test.ts:88-109}
 *
 * A `done` event confirms the service finished the turn, not that it succeeded.
 * The service can emit `error` and then `done` when it hits the iteration limit.
 * Without `done`, the turn may have failed, paused for approval, or lost its
 * connection. Handle `stop_reason` separately for truncated replies or refusals.
 * Let the iterator finish before sending another request on the same session;
 * the service can still hold the session lock when it sends `done`.
 *
 * ## Context and usage
 *
 * With [context management](/products/ai/agents/context-management), each model
 * request starts with a `context_usage` estimate. A `context_compacted` event
 * comes first if the service compacted more history. Use the latest estimate
 * for a context meter. A separate `usage` event reports provider metrics when
 * available, even without context management. A single turn can include several
 * model requests, including after tool approval.
 *
 * Call `session.getContextUsage()` to restore the most recent saved estimate.
 * Use `session.getUsageSummary()` for totals with reporting coverage and
 * `session.getTurnMetrics()` for individual requests and tools. These opt-in
 * [GraphQL reads](/products/ai/agents/sessions-and-streaming#saved-session-metrics)
 * don't change the permissions required to resume a session.
 *
 * ## Tool approval
 *
 * If any tool call requires approval, the service pauses the entire batch.
 * The `approval_required` event lets you approve or deny each call. Await the
 * decision method before advancing the iterator to continue streaming. Use
 * `rawArguments` to inspect the original string before approving:
 *
 * {@includeCode ./__tests__/docstrings.test.ts:175-194}
 *
 * ## Resuming an existing session
 *
 * Use `resumeSession` to fetch the stored messages of a session and continue
 * the conversation. This requires [permission to read `tool_calls`](/products/ai/agents#aiagent_messages).
 * The returned session has a populated `history` field plus the same
 * `sendMessage` as a new session:
 *
 * {@includeCode ./__tests__/docstrings.test.ts:276-305}
 *
 * If the last history entry is a `tool_call`, all tool calls with the same `id`
 * belong to the pending batch. The `id` groups calls from one assistant message;
 * use `toolCallID` to identify each call in your decisions. Review the batch
 * before submitting one decision per call. The service checks that the batch
 * is still pending. This continues the turn without sending a new user message:
 *
 * {@includeCode ./__tests__/docstrings.test.ts:368-399}
 *
 * @module ai
 * @packageDocumentation
 */

export type {
  AgentEvent,
  AgentHistoryMessage,
  AgentResponseStream,
  ApprovalDecision,
  ApprovalRequiredEvent,
  AssistantHistoryMessage,
  Client,
  ContentDeltaEvent,
  ContextCompactedEvent,
  ContextUsageEvent,
  DoneEvent,
  ErrorEvent,
  NewAgentSessionInput,
  ResumeSessionInput,
  StopReasonEvent,
  ToolCallEvent,
  ToolCallHistoryMessage,
  ToolDeniedEvent,
  ToolResultEvent,
  ToolResultHistoryMessage,
  ToolUseStartEvent,
  UsageEvent,
  UserHistoryMessage,
} from './client';
export { AgentSession, createAPIClient } from './client';
export type {
  MetricTotal,
  SessionUsageSummary,
  TurnMetric,
  TurnMetricsCursor,
  TurnMetricsOptions,
  TurnMetricsPage,
} from './metrics';
