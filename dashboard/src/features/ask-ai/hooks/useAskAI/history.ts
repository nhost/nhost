import type { NhostClient } from '@nhost/nhost-js';
import { FetchError } from '@nhost/nhost-js/fetch';
import type { GraphQLResponse } from '@nhost/nhost-js/graphql';
import { chatHistory, recentChats } from '@/features/ask-ai/gql/history';
import {
  type DashboardScope,
  readChatMessage,
  sameScope,
} from '@/features/ask-ai/utils/buildChatMessage';
import {
  pendingCalls,
  restoreActivity,
  type StoredMessage,
} from '@/features/ask-ai/utils/restoreActivity';
import {
  AGENT_ID,
  type ChatMessage,
  type PendingCalls,
  userOptions,
} from './agent';
import type { ChatOptions } from './useAskAI';

const PAGE_SIZE = 30;

interface SessionPreview {
  id: string;
  updatedAt: string;
  agentMessages: { content: string }[];
}

export interface ChatSummary {
  id: string;
  updatedAt: string;
  title: string;
  scope?: DashboardScope;
}

interface StoredChat {
  id: string;
  agentID: string;
  userID: string;
  agentMessages: StoredMessage[];
}

export interface SavedChat {
  id: string;
  messages: ChatMessage[];
  calls: PendingCalls;
}

async function fetchPage(
  nhost: NhostClient,
  userId: string,
  offset: number,
  options: RequestInit,
) {
  const { body } = await nhost.graphql.request<{
    aiAgentSessions: SessionPreview[];
  }>(
    {
      query: recentChats,
      variables: {
        agentID: AGENT_ID,
        userID: userId,
        limit: PAGE_SIZE,
        offset,
      },
    },
    options,
  );
  const rows = body.data?.aiAgentSessions;
  if (!rows) {
    throw new Error('Missing chat list.');
  }

  return rows.map(({ id, updatedAt, agentMessages }): ChatSummary => {
    const first = readChatMessage(agentMessages[0]?.content ?? '');
    return {
      id,
      updatedAt,
      title: first.content || 'Untitled chat',
      scope: first.context,
    };
  });
}

// The service pages across scopes. Look ahead for a local session on open,
// but bound requests for users with a large history in other projects.
export async function listChats(
  nhost: NhostClient,
  { userId, scope }: ChatOptions,
  offset: number,
  signal?: AbortSignal,
) {
  const options = await userOptions(nhost, userId, signal);
  const items: ChatSummary[] = [];
  const pageLimit = offset === 0 ? 3 : 1;
  for (let page = 0; page < pageLimit; page += 1) {
    const rows = await fetchPage(nhost, userId, offset + items.length, options);
    items.push(...rows);
    if (rows.length < PAGE_SIZE) {
      return { items, next: undefined };
    }
    if (rows.some((item) => sameScope(item.scope, scope))) {
      break;
    }
  }
  return { items, next: offset + items.length };
}

// Older deployments only expose text. Fall back on missing activity fields,
// never on authentication, transport or other GraphQL errors.
async function fetchChat(
  nhost: NhostClient,
  sessionID: string,
  options: RequestInit,
) {
  function request(withActivity: boolean) {
    return nhost.graphql.request<{ aiAgentSession: StoredChat | null }>(
      { query: chatHistory(withActivity), variables: { sessionID } },
      options,
    );
  }
  try {
    return await request(true);
  } catch (error: unknown) {
    if (
      !(error instanceof FetchError) ||
      error.status === 401 ||
      error.status === 403
    ) {
      throw error;
    }
    const body: GraphQLResponse = error.body;
    if (
      !body?.errors?.length ||
      !body.errors.every(({ message }) =>
        /(?:cannot query field|field .* not found in type).*aiAgentMessages/i.test(
          message,
        ),
      )
    ) {
      throw error;
    }
    return request(false);
  }
}

export async function loadChat(
  nhost: NhostClient,
  { userId }: ChatOptions,
  { id: sessionID, scope }: ChatSummary,
  signal?: AbortSignal,
): Promise<SavedChat> {
  const options = await userOptions(nhost, userId, signal);
  const { body } = await fetchChat(nhost, sessionID, options);
  const row = body.data?.aiAgentSession;
  if (
    !row ||
    row.id !== sessionID ||
    row.agentID !== AGENT_ID ||
    row.userID !== userId
  ) {
    throw new Error('Chat unavailable.');
  }

  const activity = restoreActivity(row.agentMessages);
  const messages: ChatMessage[] = [];
  for (const { id, role, content } of row.agentMessages) {
    if (role === 'user') {
      const question = readChatMessage(content ?? '');
      if (!sameScope(question.context, scope)) {
        throw new Error('Chat belongs to another page context.');
      }
      messages.push({ id, role, ...question, details: activity.get(id) });
    } else if (role === 'assistant' && content) {
      messages.push({ id, role, content });
    }
  }
  if (messages[0]?.role !== 'user') {
    throw new Error('No questions in this chat.');
  }
  return { id: row.id, messages, calls: pendingCalls(row.agentMessages) };
}
