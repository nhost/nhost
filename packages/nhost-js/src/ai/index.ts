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
 * The SDK works with any provider configured on the AI service. Your app
 * supplies an agent ID, not a provider name or credentials. For a self-hosted
 * service, set `aiUrl` to the public API base URL, such as
 * `https://ai.example.com/v1`.
 *
 * Create a session for an existing agent and stream typed events back from a
 * `sendMessage` call:
 *
 * {@includeCode ./__tests__/docstrings.test.ts:88-108}
 *
 * A `done` event confirms the service finished the turn, not that it succeeded.
 * The service can emit `error` and then `done` when it hits the iteration limit.
 * Without `done`, the turn may have failed, paused for approval, or lost its
 * connection. Handle `stop_reason` separately for truncated replies or refusals.
 * Let the iterator finish before sending another request on the same session;
 * the service can still hold the session lock when it sends `done`.
 *
 * ## Tool approval
 *
 * If any tool call requires approval, the service pauses the entire batch.
 * The `approval_required` event lets you approve or deny each call. Await the
 * decision method before advancing the iterator to continue streaming. Use
 * `rawArguments` to inspect the original string before approving:
 *
 * {@includeCode ./__tests__/docstrings.test.ts:170-185}
 *
 * ## Resuming an existing session
 *
 * Use `resumeSession` to fetch the stored messages of a session and continue
 * the conversation. The returned session has a populated `history` field
 * plus the same `sendMessage` as a new session:
 *
 * {@includeCode ./__tests__/docstrings.test.ts:267-292}
 *
 * If the last history entry is a `tool_call`, all tool calls with the same `id`
 * belong to the pending batch. The `id` groups calls from one assistant message;
 * use `toolCallID` to identify each call in your decisions. Review the batch
 * before submitting one decision per call. The service checks that the batch
 * is still pending. This continues the turn without sending a new user message:
 *
 * {@includeCode ./__tests__/docstrings.test.ts:355-382}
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
  UserHistoryMessage,
} from './client';
export { AgentSession, createAPIClient } from './client';
