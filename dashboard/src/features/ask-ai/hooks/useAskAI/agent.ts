import type { NhostClient } from '@nhost/nhost-js';
import {
  type AgentResponseStream,
  type ApprovalRequiredEvent,
  createAPIClient,
} from '@nhost/nhost-js-ai/ai';
import { FetchError } from '@nhost/nhost-js-ai/fetch';
import { v4 as uuidv4 } from 'uuid';
import type { PageContext } from '@/features/ask-ai/utils/buildChatMessage';
import type {
  DetailEvent,
  TurnActivity,
} from '@/features/ask-ai/utils/turnActivity';

// The console-next user role only permits sessions with the dashboard companion.
export const AGENT_ID = 'e412de63-afb8-45bc-80dd-bdbc30189d5d';

export type PendingCalls = ApprovalRequiredEvent['toolCalls'];
export type ChatAction =
  { message: string } | { calls: PendingCalls; approved: boolean };

export type ChatMessage =
  | {
      id: string;
      role: 'user';
      content: string;
      context?: PageContext;
      details?: TurnActivity;
    }
  | { id: string; role: 'assistant'; content: string };

interface ChatRequest {
  nhost: NhostClient;
  userId: string;
  aiUrl: string;
  sessionId?: string;
  signal: AbortSignal;
  action: ChatAction;
}

export async function userOptions(
  nhost: NhostClient,
  userId: string,
  signal?: AbortSignal,
) {
  const refreshed = await nhost.refreshSession(60);
  signal?.throwIfAborted();
  const active = refreshed && nhost.getUserSession();
  if (!active?.accessToken || active.user?.id !== userId) {
    throw new Error('Your session changed.');
  }
  return {
    signal,
    headers: {
      Authorization: `Bearer ${active.accessToken}`,
      'x-hasura-role': 'user',
    },
  };
}

export async function startTurn({
  nhost,
  userId,
  aiUrl,
  sessionId,
  signal,
  action,
}: ChatRequest) {
  const options = await userOptions(nhost, userId, signal);
  const client = createAPIClient(aiUrl, nhost.graphql);
  const agent = sessionId
    ? client.agentSession(sessionId, AGENT_ID)
    : await client.newAgentSession({ agentID: AGENT_ID }, options);
  signal.throwIfAborted();
  const stream =
    'message' in action
      ? agent.sendMessage(action.message, options)
      : agent.resumeToolDecisions(
          action.calls.map(({ id }) => ({
            toolCallID: id,
            approved: action.approved,
          })),
          options,
        );
  return { agent, stream };
}

// Refusals the service sends before it saves a message or runs a tool. Other
// 400 responses, such as an invalid decision, don't say which state it is in.
export function refusal(error: unknown) {
  if (!(error instanceof FetchError)) {
    return undefined;
  }
  const body: unknown = error.body;
  if (!body || typeof body !== 'object' || !('error' in body)) {
    return undefined;
  }
  if (
    error.status === 409 &&
    body.error === 'session has pending tool approvals'
  ) {
    return 'pending';
  }
  if (error.status === 409 && body.error === 'session is busy') {
    return 'busy';
  }
  if (error.status === 400 && body.error === 'no pending tool approvals') {
    return 'resolved';
  }
  return undefined;
}

// Its message is written for the user. Other errors may hold internal details.
export class StoppedReplyError extends Error {}

// Keyed by the text of the service's stop_reason and error events.
const STOP_MESSAGES: Record<string, string> = {
  max_tokens:
    'The reply reached its length limit. Ask me to continue in this chat.',
  refusal: 'The assistant declined to answer this request.',
  'context budget exceeded':
    'Your message is too long for the assistant. Send a shorter one in this chat.',
};

function reportDetail(
  event: DetailEvent,
  onActivity: (status: string) => void,
  onDetail: (event: DetailEvent) => void,
) {
  if (event.type === 'tool_call') {
    onActivity(`Calling ${event.name}…`);
  } else if (event.type === 'tool_result' || event.type === 'tool_denied') {
    onActivity('Thinking…');
  }
  onDetail(event);
}

function firstResponse(onDetail: (event: DetailEvent) => void) {
  const started = performance.now();
  let first = true;
  return (type: string) => {
    if (
      first &&
      ['content_delta', 'tool_use_start', 'tool_call'].includes(type)
    ) {
      onDetail({
        type: 'first_response',
        elapsedMs: performance.now() - started,
      });
      first = false;
    }
  };
}

// Drain the stream: the session lock can outlive done, and a service
// error can be followed by done. An approval pauses instead of completing.
export async function readReply(
  stream: AgentResponseStream,
  onMessage: (message: ChatMessage) => void,
  onActivity: (status: string) => void,
  onDetail: (event: DetailEvent) => void,
  onStarted?: VoidFunction,
) {
  const measure = firstResponse(onDetail);
  let notifyStarted = onStarted;
  let reply: ChatMessage | undefined;
  let calls: PendingCalls = [];
  let done = false;
  let failed = false;
  let stopped = '';

  for await (const event of stream) {
    notifyStarted?.();
    notifyStarted = undefined;
    measure(event.type);
    switch (event.type) {
      case 'content_delta':
        reply = {
          id: reply?.id ?? uuidv4(),
          role: 'assistant',
          content: (reply?.content ?? '') + event.content,
        };
        onMessage(reply);
        onActivity('Replying…');
        break;
      case 'tool_use_start':
        reply = undefined;
        onActivity(`Preparing ${event.name}…`);
        break;
      case 'approval_required':
        calls = event.toolCalls;
        onDetail(event);
        break;
      case 'error':
        failed = true;
        stopped = event.error;
        break;
      case 'stop_reason':
        stopped = event.reason;
        break;
      case 'done':
        done = true;
        break;
      default:
        if (event.type.startsWith('tool_')) {
          reply = undefined;
        }
        reportDetail(event, onActivity, onDetail);
    }
  }
  const message = STOP_MESSAGES[stopped];
  if (message) {
    throw new StoppedReplyError(message);
  }
  if (failed || (!done && calls.length === 0)) {
    throw new Error('Incomplete reply.');
  }
  return calls;
}
