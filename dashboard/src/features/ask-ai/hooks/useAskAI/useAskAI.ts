import { useEffect, useRef, useState } from 'react';
import { v4 as uuidv4 } from 'uuid';
import {
  buildChatMessage,
  currentPage,
  type DashboardScope,
} from '@/features/ask-ai/utils/buildChatMessage';
import {
  type DetailEvent,
  type TurnActivity,
  turnActivity,
} from '@/features/ask-ai/utils/turnActivity';
import { useNhostClient } from '@/providers/nhost';
import {
  type ChatAction,
  type ChatMessage,
  type PendingCalls,
  readReply,
  startTurn,
} from './agent';
import type { SavedChat } from './history';

export interface ChatOptions {
  aiUrl: string;
  userId: string;
  scope: DashboardScope;
}

function useAgent(
  { aiUrl, userId }: ChatOptions,
  append: (message: ChatMessage) => void,
  record: (event: DetailEvent) => void,
) {
  const nhost = useNhostClient();
  const [sessionId, setSessionId] = useState<string>();
  const request = useRef<AbortController | null>(null);
  const [calls, setCalls] = useState<PendingCalls>([]);
  const [activity, setActivity] = useState('');
  const [error, setError] = useState('');

  useEffect(() => () => request.current?.abort(), []);

  async function run(action: ChatAction) {
    const controller = new AbortController();
    request.current = controller;
    const { signal } = controller;
    setError('');
    setActivity('Thinking…');
    try {
      const turn = await startTurn({
        nhost,
        aiUrl,
        userId,
        sessionId,
        signal,
        action,
      });
      setSessionId(turn.agent.id);
      setCalls([]);
      const pending = await readReply(turn.stream, append, setActivity, record);
      setCalls(pending);
    } catch {
      if ('approved' in action && action.approved) {
        setError(
          'The changes may have run. Check the result before trying again.',
        );
      } else {
        setError(
          signal.aborted
            ? 'Reply stopped.'
            : 'Could not finish the reply. Check your connection or start a new chat.',
        );
      }
    } finally {
      request.current = null;
      setActivity('');
    }
  }

  function reset(id?: string) {
    setSessionId(id);
    setCalls([]);
    setError('');
  }

  return { calls, activity, error, sessionId, reset, run, request };
}

function useTranscript() {
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const replace = useSessionActivity(messages, setMessages);

  function append(message: ChatMessage) {
    setMessages((items) => [
      ...(items.at(-1)?.id === message.id ? items.slice(0, -1) : items),
      message,
    ]);
  }

  function record(event: DetailEvent) {
    setMessages((items) => {
      const index = items.findLastIndex((item) => item.role === 'user');
      const question = items[index];
      if (question?.role !== 'user') {
        return items;
      }
      const updated = [...items];
      updated[index] = {
        ...question,
        details: turnActivity(question.details, event),
      };
      return updated;
    });
  }

  return { append, record, messages, replace };
}

// Tool results can be sensitive. Never persist them to browser storage;
// discard this small cache when the account or dashboard scope changes.
function useSessionActivity(
  messages: ChatMessage[],
  setMessages: (items: ChatMessage[]) => void,
) {
  const recent = useRef(new Map<string, Map<string, TurnActivity>>());

  return function replace(currentId?: string, saved?: SavedChat) {
    const cache = recent.current;
    if (currentId) {
      const details = new Map<string, TurnActivity>();
      for (const message of messages) {
        if (message.role === 'user' && message.context && message.details) {
          details.set(message.context.timestamp, message.details);
        }
      }
      cache.set(currentId, details);
      if (cache.size > 10) {
        cache.delete(Array.from(cache.keys())[0]);
      }
    }
    setMessages(
      saved?.messages.map((item) =>
        item.role === 'user' && item.context
          ? {
              ...item,
              details: cache.get(saved.id)?.get(item.context.timestamp),
            }
          : item,
      ) ?? [],
    );
  };
}

export function useAskAI(options: ChatOptions) {
  const { append, record, messages, replace } = useTranscript();
  const { run, request, reset, ...chat } = useAgent(options, append, record);

  function send(content: string) {
    if (request.current || chat.calls.length || !content.trim()) {
      return;
    }
    const context = currentPage(options.scope);
    const message = buildChatMessage(content, context);
    append({ id: uuidv4(), role: 'user', content, context });
    void run({ message });
  }

  function decide(approved: boolean) {
    if (!request.current && chat.calls.length) {
      void run({ calls: chat.calls, approved });
    }
  }

  return {
    ...chat,
    messages,
    switchChat(saved?: SavedChat) {
      reset(saved?.id);
      replace(chat.sessionId, saved);
    },
    send,
    decide,
    stop: () => request.current?.abort(),
  };
}
