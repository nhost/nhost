/**
 * Event types yielded while iterating an agent response stream.
 *
 * The AI service sends raw text for content, tool-start, and error events,
 * and JSON objects for tools, approvals, stop reasons, context, and usage.
 */

/** Estimated input for one model request, sent when the agent has a context window. */
export interface ContextUsageEvent {
  type: 'context_usage';
  contextWindow: number;
  estimatedInputTokens: number;
  reservedOutputTokens: number;
  /** Remaining input budget after reserving space for the reply. */
  availableTokens: number;
}

/**
 * The service compacted earlier turns before this request's `context_usage`.
 * Reusing an existing checkpoint alone does not produce this event.
 */
export interface ContextCompactedEvent {
  type: 'context_compacted';
  strategy: 'vcc';
  estimatedTokensBefore: number;
  estimatedTokensAfter: number;
  /** Messages newly compacted for this request, not a session total. */
  messagesCompacted: number;
  messagesRetained: number;
  durationMs: number;
}

/**
 * Provider-reported usage for one model request. A turn can make several
 * requests. Missing fields mean the provider did not report those metrics.
 */
export interface UsageEvent {
  type: 'usage';
  /** Includes cache reads and writes. */
  inputTokens?: number;
  /** Includes reasoning tokens. */
  outputTokens?: number;
  totalTokens?: number;
  cacheReadTokens?: number;
  cacheWriteTokens?: number;
  reasoningTokens?: number;
  /** Reported USD cost as a decimal string, without rounding. */
  costUSD?: string;
}

/** A chunk of streamed text from the agent's reply. */
export interface ContentDeltaEvent {
  type: 'content_delta';
  content: string;
}

/** Emitted when the agent starts using a tool, before arguments are known. */
export interface ToolUseStartEvent {
  type: 'tool_use_start';
  name: string;
}

/** A complete tool invocation prepared by the agent. */
export interface ToolCallEvent {
  type: 'tool_call';
  toolCallID: string;
  name: string;
  input: unknown;
  /** Original argument string, if the service supplied one. */
  rawArguments?: string;
}

/** The result returned from executing a tool. */
export interface ToolResultEvent {
  type: 'tool_result';
  toolCallID: string;
  toolName: string;
  content: string;
}

/** A tool call denied by the user. */
export interface ToolDeniedEvent {
  type: 'tool_denied';
  toolCallID: string;
  toolName: string;
  content: string;
}

/**
 * Emitted when the agent's response was cut short for a non-normal reason.
 *
 * Currently fires for `max_tokens` (response was truncated at the model's
 * output limit) and `refusal` (the model declined to answer). Normal
 * completions (`end_turn`) and tool-use turns do not emit this event.
 */
export interface StopReasonEvent {
  type: 'stop_reason';
  reason: 'max_tokens' | 'refusal';
}

/**
 * The service finished the turn. This does not imply success: an `error`
 * can precede `done`. A closed stream without `done` does not confirm completion.
 *
 * Let the iterator finish before sending another request on the same session.
 * The service may still hold the session lock when it sends `done`. If you
 * stop reading early and the next request returns `409 session is busy`,
 * retry after the previous request has had time to release the lock.
 */
export interface DoneEvent {
  type: 'done';
}

/**
 * A failure reported after the stream has started. The iteration-limit error
 * can be followed by `done`; other errors end the stream without `done`.
 */
export interface ErrorEvent {
  type: 'error';
  error: string;
}

/** An explicit decision for a single tool call in a pending batch. */
export interface ApprovalDecision {
  toolCallID: string;
  approved: boolean;
}

/**
 * Approval request for one or more pending tool calls.
 *
 * The SDK yields this event after the HTTP response that requested approval
 * closes. Await one of the `approve*` / `deny*` / `respond` methods before
 * advancing the iterator to continue streaming the same turn.
 *
 * If you leave the iterator or advance without submitting decisions, the
 * agent remains waiting. Use `resumeToolDecisions` to submit decisions later.
 */
export interface ApprovalRequiredEvent {
  type: 'approval_required';
  toolCalls: Array<{
    id: string;
    name: string;
    input: unknown;
    /** Original argument string for review or validation before approving. */
    rawArguments: string;
    requiresApproval: boolean;
  }>;

  /** Approve every pending tool call in this event. */
  approveAll(): Promise<void>;
  /** Deny every pending tool call in this event. */
  denyAll(): Promise<void>;
  /** Approve the listed tool call ids; any not listed are denied. */
  approve(toolCallIDs: string[]): Promise<void>;
  /** Deny the listed tool call ids; any not listed are approved. */
  deny(toolCallIDs: string[]): Promise<void>;
  /** Submit exactly one decision for every tool call in this event. */
  respond(decisions: readonly ApprovalDecision[]): Promise<void>;
}

export type AgentEvent =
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

/** @internal */
export const asString = (value: unknown): string | undefined =>
  typeof value === 'string' ? value : undefined;

/** @internal */
export const extractToolInput = (raw: unknown): unknown => {
  if (typeof raw !== 'string') {
    return raw;
  }

  try {
    return JSON.parse(raw);
  } catch {
    return raw;
  }
};

function isCount(value: unknown): value is number {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0;
}

/** @internal */
export function mapContextUsage({
  context_window: contextWindow,
  estimated_input_tokens: estimatedInputTokens,
  reserved_output_tokens: reservedOutputTokens,
  available_tokens: availableTokens,
}: Record<string, unknown>): ContextUsageEvent | null {
  if (
    !isCount(contextWindow) ||
    !isCount(estimatedInputTokens) ||
    !isCount(reservedOutputTokens) ||
    !isCount(availableTokens)
  ) {
    return null;
  }
  return {
    type: 'context_usage',
    contextWindow,
    estimatedInputTokens,
    reservedOutputTokens,
    availableTokens,
  };
}

/** @internal */
export function mapContextCompacted({
  strategy,
  estimated_tokens_before: estimatedTokensBefore,
  estimated_tokens_after: estimatedTokensAfter,
  messages_compacted: messagesCompacted,
  messages_retained: messagesRetained,
  duration_ms: durationMs,
}: Record<string, unknown>): ContextCompactedEvent | null {
  if (
    strategy !== 'vcc' ||
    !isCount(estimatedTokensBefore) ||
    !isCount(estimatedTokensAfter) ||
    !isCount(messagesCompacted) ||
    !isCount(messagesRetained) ||
    !isCount(durationMs)
  ) {
    return null;
  }
  return {
    type: 'context_compacted',
    strategy,
    estimatedTokensBefore,
    estimatedTokensAfter,
    messagesCompacted,
    messagesRetained,
    durationMs,
  };
}

const usageCounters = {
  input_tokens: 'inputTokens',
  output_tokens: 'outputTokens',
  total_tokens: 'totalTokens',
  cache_read_tokens: 'cacheReadTokens',
  cache_write_tokens: 'cacheWriteTokens',
  reasoning_tokens: 'reasoningTokens',
} as const;

/** @internal */
export function mapUsage(parsed: Record<string, unknown>): UsageEvent | null {
  const metrics: Omit<UsageEvent, 'type'> = {};
  for (const [wireName, field] of Object.entries(usageCounters)) {
    const value = parsed[wireName];
    if (isCount(value)) {
      metrics[field] = value;
    }
  }

  const cost = asString(parsed['cost_usd']);
  if (cost && /^\d+(?:\.\d+)?(?:[eE][+-]?\d+)?$/.test(cost)) {
    metrics.costUSD = cost;
  }

  return Object.keys(metrics).length ? { type: 'usage', ...metrics } : null;
}

/**
 * Maps a JSON SSE payload to a typed event. Raw-text event types are handled
 * before JSON parsing in the stream reader.
 */
export function mapPlainEvent(
  eventType: string,
  parsed: Record<string, unknown>,
): Exclude<
  AgentEvent,
  | ApprovalRequiredEvent
  | ContentDeltaEvent
  | DoneEvent
  | ErrorEvent
  | ToolUseStartEvent
> | null {
  switch (eventType) {
    case 'context_usage':
      return mapContextUsage(parsed);

    case 'context_compacted':
      return mapContextCompacted(parsed);

    case 'usage':
      return mapUsage(parsed);

    case 'tool_call':
      return {
        type: 'tool_call',
        toolCallID: asString(parsed['id']) ?? '',
        name: asString(parsed['name']) ?? 'unknown',
        input: extractToolInput(parsed['arguments']),
        rawArguments: asString(parsed['arguments']),
      };

    case 'tool_result':
      return {
        type: 'tool_result',
        toolCallID: asString(parsed['tool_call_id']) ?? '',
        toolName: asString(parsed['tool_name']) ?? 'unknown',
        content: asString(parsed['content']) ?? '',
      };

    case 'tool_denied':
      return {
        type: 'tool_denied',
        toolCallID: asString(parsed['tool_call_id']) ?? '',
        toolName: asString(parsed['tool_name']) ?? 'unknown',
        content: asString(parsed['content']) ?? '',
      };

    case 'stop_reason': {
      const reason = asString(parsed['reason']);
      if (reason !== 'max_tokens' && reason !== 'refusal') {
        return null;
      }
      return { type: 'stop_reason', reason };
    }

    default:
      return null;
  }
}

/** Extracts the tool-call list from a tool_approval_required SSE payload. */
export function parseApprovalToolCalls(
  data: string,
): ApprovalRequiredEvent['toolCalls'] {
  const invalidMessage = 'Invalid tool approval payload from the AI service';
  let parsed: unknown;
  try {
    parsed = JSON.parse(data);
  } catch (error: unknown) {
    throw new Error(invalidMessage, { cause: error });
  }

  const calls =
    parsed && typeof parsed === 'object' && 'tool_calls' in parsed
      ? parsed.tool_calls
      : undefined;
  if (!Array.isArray(calls) || calls.length === 0) {
    throw new Error(invalidMessage);
  }

  const ids = new Set<string>();
  return calls.map((call: unknown) => {
    if (!call || typeof call !== 'object') {
      throw new Error(invalidMessage);
    }

    const {
      id,
      name,
      arguments: rawArguments,
      requires_approval: requiresApproval,
    } = call as Record<string, unknown>;
    if (
      typeof id !== 'string' ||
      !id ||
      ids.has(id) ||
      typeof name !== 'string' ||
      !name ||
      typeof rawArguments !== 'string' ||
      typeof requiresApproval !== 'boolean'
    ) {
      throw new Error(invalidMessage);
    }

    ids.add(id);
    return {
      id,
      name,
      input: extractToolInput(rawArguments),
      rawArguments,
      requiresApproval,
    };
  });
}
