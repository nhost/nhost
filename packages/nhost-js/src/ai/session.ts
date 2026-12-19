import { FetchError, type FetchFunction } from '../fetch';
import type { Client as GraphQLClient } from '../graphql';
import {
  type AgentEvent,
  type ApprovalDecision,
  type ApprovalRequiredEvent,
  type ContextUsageEvent,
  mapPlainEvent,
  parseApprovalToolCalls,
} from './events';
import type { AgentHistoryMessage } from './history';
import {
  getContextUsage,
  getTurnMetrics,
  getUsageSummary,
  type SessionUsageSummary,
  type TurnMetricsOptions,
  type TurnMetricsPage,
} from './metrics';

/** The stream returned by {@link AgentSession.sendMessage} or {@link AgentSession.resumeToolDecisions}. */
export interface AgentResponseStream extends AsyncIterable<AgentEvent> {}

interface WireApprovalDecision {
  tool_call_id: string;
  approved: boolean;
}

type StreamRequest = (signal: AbortSignal) => Promise<Response>;

/**
 * A handle to an existing agent session. Create one with `Client.newAgentSession`,
 * `Client.resumeSession`, or `Client.agentSession`.
 */
export class AgentSession {
  readonly id: string;
  readonly agentID?: string;
  /** Hasura user id stored on the session row, when available. */
  readonly userID?: string;
  /**
   * Messages already persisted on this session. Empty for sessions returned
   * by `newAgentSession`; populated for sessions returned by `resumeSession`.
   * Live events from `sendMessage` are not appended to this array.
   */
  readonly history: AgentHistoryMessage[];

  private readonly enhancedFetch: FetchFunction;
  private readonly baseURL: string;
  private readonly graphqlClient?: GraphQLClient;

  constructor(params: {
    id: string;
    agentID?: string;
    userID?: string;
    baseURL: string;
    enhancedFetch: FetchFunction;
    history?: AgentHistoryMessage[];
    graphqlClient?: GraphQLClient;
  }) {
    this.id = params.id;
    this.agentID = params.agentID;
    this.userID = params.userID;
    this.baseURL = params.baseURL;
    this.enhancedFetch = params.enhancedFetch;
    this.history = params.history ?? [];
    this.graphqlClient = params.graphqlClient;
  }

  /**
   * Read the last saved assistant request's pre-request estimate. Returns null
   * when no request is visible or the latest one has no snapshot.
   */
  getContextUsage(options?: RequestInit): Promise<ContextUsageEvent | null> {
    return getContextUsage(this.graphqlClient, this.id, options);
  }

  /**
   * Sum reported usage across visible saved requests, without reading message
   * content. Requires aggregation permission on ai.agent_messages.
   */
  getUsageSummary(options?: RequestInit): Promise<SessionUsageSummary> {
    return getUsageSummary(this.graphqlClient, this.id, options);
  }

  /**
   * Read saved model and tool steps newest first. A turn can span pages.
   * Group steps by turnID, not by assistant message or approval request.
   */
  getTurnMetrics(
    input: TurnMetricsOptions = {},
    options?: RequestInit,
  ): Promise<TurnMetricsPage> {
    return getTurnMetrics(this.graphqlClient, this.id, input, options);
  }

  /**
   * Send a message to the agent and stream back typed events.
   *
   * The request starts when you begin iterating the stream. Read until the
   * iterator ends. If you stop early, the SDK cancels the request, which can
   * interrupt the turn.
   *
   * When an `approval_required` event arrives, call one of its decision
   * methods before advancing the iterator. The same iterator then continues
   * with events from the approval response.
   */
  sendMessage(message: string, options?: RequestInit): AgentResponseStream {
    return this.stream('messages', { message }, options);
  }

  /**
   * Submit decisions for a pending tool batch after leaving the original stream.
   * Pass one explicit decision per currently pending tool call. An empty list
   * or a duplicate tool call ID throws before any request is made. The service
   * checks that the batch is still pending and rejects missing or stale IDs.
   * This continues the same turn without sending another user message.
   *
   * The request starts when you begin iterating the stream. Read until the
   * iterator ends. If you stop early, the SDK cancels the request, which can
   * interrupt the turn.
   */
  resumeToolDecisions(
    decisions: readonly ApprovalDecision[],
    options?: RequestInit,
  ): AgentResponseStream {
    validateApprovalDecisions(decisions);
    return this.stream(
      'approve-tools',
      { decisions: toWireDecisions(decisions) },
      options,
    );
  }

  private stream(
    path: 'messages' | 'approve-tools',
    body: { message: string } | { decisions: WireApprovalDecision[] },
    options?: RequestInit,
  ): AgentResponseStream {
    const sessionURL = `${this.baseURL.replace(/\/+$/, '')}/agents/sessions/${this.id}`;
    const post = (
      endpoint: 'messages' | 'approve-tools',
      payload: typeof body,
      signal: AbortSignal,
    ): Promise<Response> => {
      const headers = new Headers(options?.headers);
      headers.set('Content-Type', 'application/json');
      headers.set('Accept', 'text/event-stream');

      return this.enhancedFetch(`${sessionURL}/${endpoint}`, {
        ...options,
        method: 'POST',
        headers,
        body: JSON.stringify(payload),
        signal,
      });
    };

    return iterateAgentStream(
      (signal) => post(path, body, signal),
      (decisions, signal) => post('approve-tools', { decisions }, signal),
      options?.signal,
    );
  }
}

function toWireDecisions(
  decisions: readonly ApprovalDecision[],
): WireApprovalDecision[] {
  return decisions.map(({ toolCallID, approved }) => ({
    tool_call_id: toolCallID,
    approved,
  }));
}

async function ensureEventStream(response: Response): Promise<Response> {
  if (response.ok) {
    const mediaType = response.headers.get('Content-Type')?.split(';', 1)[0];
    if (mediaType?.trim().toLowerCase() === 'text/event-stream') {
      return response;
    }

    await response.body?.cancel().catch(() => undefined);
    throw new FetchError(
      'Expected a text/event-stream response from the AI service',
      response.status,
      response.headers,
    );
  }

  const text = await response.text().catch(() => '');
  let body: unknown = text;

  try {
    body = text ? JSON.parse(text) : text;
  } catch {
    body = text;
  }

  throw new FetchError(body, response.status, response.headers);
}

function parseSSEPayload(eventType: string, data: string): AgentEvent | null {
  if (eventType === 'content_delta') {
    return { type: 'content_delta', content: data };
  }

  if (eventType === 'tool_use_start') {
    return { type: 'tool_use_start', name: data };
  }

  if (eventType === 'error') {
    return { type: 'error', error: data };
  }

  let parsed: unknown;
  try {
    parsed = JSON.parse(data);
  } catch {
    return null;
  }

  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
    return null;
  }

  return mapPlainEvent(eventType, parsed as Record<string, unknown>);
}

function validateApprovalDecisions(
  decisions: readonly ApprovalDecision[],
  toolCalls?: ApprovalRequiredEvent['toolCalls'],
): void {
  const decisionIDs = new Set(decisions.map(({ toolCallID }) => toolCallID));
  const pendingIDs = toolCalls && new Set(toolCalls.map(({ id }) => id));
  const matchesPendingBatch =
    !pendingIDs ||
    (decisionIDs.size === pendingIDs.size &&
      decisions.length === toolCalls?.length &&
      [...decisionIDs].every((id) => pendingIDs.has(id)));

  if (
    decisions.length === 0 ||
    decisionIDs.size !== decisions.length ||
    !matchesPendingBatch
  ) {
    throw new Error(
      'Approval decisions must include every pending tool call exactly once',
    );
  }
}

function createApprovalEvent(
  toolCalls: ApprovalRequiredEvent['toolCalls'],
  submitDecisions: (decisions: readonly ApprovalDecision[]) => Promise<void>,
): ApprovalRequiredEvent {
  const respond = async (
    decisions: readonly ApprovalDecision[],
  ): Promise<void> => {
    validateApprovalDecisions(decisions, toolCalls);
    await submitDecisions(decisions);
  };

  const decideSelected = async (
    selectedIDs: string[],
    selectedApproval: boolean,
  ): Promise<void> => {
    const pendingIDs = new Set(toolCalls.map(({ id }) => id));
    const selected = new Set(selectedIDs);
    if (
      selected.size !== selectedIDs.length ||
      selectedIDs.some((id) => !pendingIDs.has(id))
    ) {
      throw new Error(
        'Selected tool call IDs must be unique and belong to the approval request',
      );
    }

    await respond(
      toolCalls.map(({ id }) => ({
        toolCallID: id,
        approved: selected.has(id) ? selectedApproval : !selectedApproval,
      })),
    );
  };

  return {
    type: 'approval_required',
    toolCalls,
    approveAll: () =>
      respond(toolCalls.map(({ id }) => ({ toolCallID: id, approved: true }))),
    denyAll: () =>
      respond(toolCalls.map(({ id }) => ({ toolCallID: id, approved: false }))),
    approve: (toolCallIDs) => decideSelected(toolCallIDs, true),
    deny: (toolCallIDs) => decideSelected(toolCallIDs, false),
    respond,
  };
}

/** Consumes the initial SSE response and any response created by tool approval. */
function iterateAgentStream(
  initialRequest: StreamRequest,
  submitApproval: (
    decisions: WireApprovalDecision[],
    signal: AbortSignal,
  ) => Promise<Response>,
  externalSignal?: AbortSignal | null,
): AgentResponseStream {
  const gen = (async function* (): AsyncGenerator<AgentEvent> {
    const controller = new AbortController();
    const forwardAbort = (): void => controller.abort(externalSignal?.reason);

    if (externalSignal?.aborted) {
      forwardAbort();
    } else {
      externalSignal?.addEventListener('abort', forwardAbort, { once: true });
    }

    const continuation: { request?: Promise<Response>; response?: Response } =
      {};

    try {
      let response = await ensureEventStream(
        await initialRequest(controller.signal),
      );

      while (true) {
        let toolCalls: ApprovalRequiredEvent['toolCalls'] | undefined;
        for await (const { eventType, data } of parseSSEStream(response)) {
          if (eventType === 'done') {
            yield { type: 'done' };
          } else if (eventType === 'tool_approval_required') {
            toolCalls = parseApprovalToolCalls(data);
          } else {
            const event = parseSSEPayload(eventType, data);
            if (event) {
              yield event;
            }
          }
        }

        if (!toolCalls) {
          return;
        }

        let active = true;
        const submitDecisions = async (
          decisions: readonly ApprovalDecision[],
        ): Promise<void> => {
          if (!active) {
            throw new Error(
              'This approval event is no longer active; use resumeToolDecisions',
            );
          }
          if (continuation.request) {
            throw new Error(
              'Tool approval decisions have already been submitted',
            );
          }
          controller.signal.throwIfAborted();

          try {
            continuation.request = submitApproval(
              toWireDecisions(decisions),
              controller.signal,
            )
              .then(ensureEventStream)
              .then(async (nextResponse) => {
                if (controller.signal.aborted) {
                  await nextResponse.body?.cancel().catch(() => undefined);
                  controller.signal.throwIfAborted();
                }

                continuation.response = nextResponse;
                return nextResponse;
              });

            await continuation.request;
          } catch (error: unknown) {
            continuation.request = undefined;
            throw error;
          }
        };

        // The approval event ends the HTTP response, but the service holds the
        // session lock until EOF. Only expose the decision methods after EOF.
        try {
          yield createApprovalEvent(toolCalls, submitDecisions);
        } finally {
          active = false;
        }

        if (!continuation.request) {
          return;
        }

        response = await continuation.request;
        continuation.request = undefined;
        continuation.response = undefined;
      }
    } finally {
      externalSignal?.removeEventListener('abort', forwardAbort);
      controller.abort();
      await continuation.response?.body?.cancel().catch(() => undefined);
    }
  })();

  return {
    [Symbol.asyncIterator]() {
      return gen;
    },
  };
}

interface LineBreak {
  index: number;
  length: number;
}

function findLineBreak(value: string, endOfStream: boolean): LineBreak | null {
  for (let index = 0; index < value.length; index += 1) {
    if (value[index] === '\n') {
      return { index, length: 1 };
    }

    if (value[index] !== '\r') {
      continue;
    }

    if (index + 1 < value.length) {
      return { index, length: value[index + 1] === '\n' ? 2 : 1 };
    }

    return endOfStream ? { index, length: 1 } : null;
  }

  return null;
}

/** Parses a fetch response according to the WHATWG event-stream line format. */
async function* parseSSEStream(
  response: Response,
): AsyncGenerator<{ eventType: string; data: string }> {
  const reader = response.body?.getReader();
  if (!reader) {
    throw new Error('Response has no readable body');
  }

  const decoder = new TextDecoder();
  let buffer = '';
  let currentEventType = '';
  let dataLines: string[] = [];

  const dispatch = (): { eventType: string; data: string } | null => {
    if (dataLines.length === 0) {
      currentEventType = '';
      return null;
    }

    const event = {
      eventType: currentEventType || 'message',
      data: dataLines.join('\n'),
    };
    currentEventType = '';
    dataLines = [];
    return event;
  };

  const consumeLine = (
    line: string,
  ): { eventType: string; data: string } | null => {
    if (line === '') {
      return dispatch();
    }

    if (line.startsWith(':')) {
      return null;
    }

    const colonIndex = line.indexOf(':');
    const field = colonIndex === -1 ? line : line.slice(0, colonIndex);
    const rawValue = colonIndex === -1 ? '' : line.slice(colonIndex + 1);
    const value = rawValue.startsWith(' ') ? rawValue.slice(1) : rawValue;

    if (field === 'event') {
      currentEventType = value;
    } else if (field === 'data') {
      dataLines.push(value);
    }

    return null;
  };

  try {
    while (true) {
      const { done, value } = await reader.read();
      buffer += done
        ? decoder.decode()
        : decoder.decode(value, { stream: true });

      let lineBreak = findLineBreak(buffer, done);
      while (lineBreak) {
        const line = buffer.slice(0, lineBreak.index);
        buffer = buffer.slice(lineBreak.index + lineBreak.length);

        const event = consumeLine(line);
        if (event) {
          yield event;
          const confirmed = event.eventType === 'done';
          if (confirmed || event.eventType === 'tool_approval_required') {
            try {
              while (!done && !(await reader.read()).done) {
                // Discard any bytes after the final event.
              }
            } catch (error: unknown) {
              // A read failure after `done` doesn't undo confirmed completion.
              if (!confirmed) {
                throw error;
              }
            }
            return;
          }
        }

        lineBreak = findLineBreak(buffer, done);
      }

      if (done) {
        // EOF may be a disconnect. Only a blank line can complete an event.
        break;
      }
    }
  } finally {
    await reader.cancel().catch(() => undefined);
    reader.releaseLock();
  }
}
