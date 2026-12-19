import type { NhostClient } from '@nhost/nhost-js';
import { chatHistory, recentChats } from '@/features/ask-ai/gql/history';
import { readChatMessage } from '@/features/ask-ai/utils/buildChatMessage';
import { AGENT_ID, type ChatMessage, userOptions } from './agent';
import type { ChatOptions } from './useAskAI';

const PAGE_SIZE = 30;

interface SessionPreview {
  id: string;
  updatedAt: string;
  agentMessages: { content: string }[];
}

interface StoredChat {
  id: string;
  agentID: string;
  userID: string;
  agentMessages: { id: string; role: string; content: string | null }[];
}

export interface SavedChat {
  id: string;
  messages: ChatMessage[];
}

export async function listChats(
  nhost: NhostClient,
  { userId, scope }: ChatOptions,
  offset: number,
  signal?: AbortSignal,
) {
  const options = await userOptions(nhost, userId, signal);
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

  return {
    items: rows.flatMap(({ id, updatedAt, agentMessages }) => {
      const first = readChatMessage(agentMessages[0]?.content ?? '', scope);
      return first ? [{ id, updatedAt, title: first.content }] : [];
    }),
    next: rows.length === PAGE_SIZE ? offset + PAGE_SIZE : undefined,
  };
}

export async function loadChat(
  nhost: NhostClient,
  { userId, scope }: ChatOptions,
  sessionID: string,
  signal?: AbortSignal,
): Promise<SavedChat> {
  const options = await userOptions(nhost, userId, signal);
  const { body } = await nhost.graphql.request<{
    aiAgentSession: StoredChat | null;
  }>({ query: chatHistory, variables: { sessionID } }, options);
  const row = body.data?.aiAgentSession;
  if (
    !row ||
    row.id !== sessionID ||
    row.agentID !== AGENT_ID ||
    row.userID !== userId
  ) {
    throw new Error('Chat unavailable.');
  }

  const messages: ChatMessage[] = [];
  for (const { id, role, content } of row.agentMessages) {
    if (role === 'user') {
      const question = readChatMessage(content ?? '', scope);
      if (!question) {
        throw new Error('Chat belongs to another page context.');
      }
      messages.push({ id, role, ...question });
    } else if (role === 'assistant' && content) {
      messages.push({ id, role, content });
    }
  }
  if (messages[0]?.role !== 'user') {
    throw new Error('No questions in this chat.');
  }
  return { id: row.id, messages };
}
