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
  refusal,
  StoppedReplyError,
  startTurn,
} from './agent';
import type { SavedChat } from './history';

export interface ChatOptions {
  aiUrl: string;
  userId: string;
  scope: DashboardScope;
}

interface TurnFailure {
  message: string;
  reason?: ReturnType<typeof refusal>;
}

function turnFailure(
  cause: unknown,
  action: ChatAction,
  aborted: boolean,
): TurnFailure {
  const reason = refusal(cause);
  if (reason === 'busy') {
    return {
      reason,
      message:
        'Not sent. The previous reply is still finishing. Try again in a moment.',
    };
  }
  if ('message' in action && reason === 'pending') {
    return {
      reason,
      message:
        'Message not sent. This chat is waiting for a tool approval that isn’t available here. Choose New chat to continue.',
    };
  }
  if ('calls' in action && reason === 'resolved') {
    return {
      reason,
      message:
        'This decision was already resolved. Check the result before requesting another change.',
    };
  }
  if ('approved' in action && action.approved) {
    return {
      message:
        'The changes may have run. Check the result before trying again.',
    };
  }
  if (cause instanceof StoppedReplyError) {
    return { message: cause.message };
  }
  return {
    message: aborted
      ? 'Reply stopped.'
      : 'Could not finish the reply. Check your connection or start a new chat.',
  };
}

function useAgent(
  { aiUrl, userId }: ChatOptions,
  append: (message: ChatMessage) => void,
  record: (event: DetailEvent) => void,
  initial?: SavedChat,
) {
  const nhost = useNhostClient();
  const [sessionId, setSessionId] = useState(initial?.id);
  const request = useRef<AbortController | null>(null);
  const [calls, setCalls] = useState<PendingCalls>(initial?.calls ?? []);
  const [activity, setActivity] = useState('');
  const [failure, setFailure] = useState<TurnFailure>();

  useEffect(() => () => request.current?.abort(), []);

  async function run(action: ChatAction) {
    const controller = new AbortController();
    request.current = controller;
    const { signal } = controller;
    setFailure(undefined);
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
      // The SDK starts the decision POST on iteration. Keep the batch until
      // the stream actually responds; a failed connection must not lose it.
      const pending = await readReply(
        turn.stream,
        append,
        setActivity,
        record,
        'calls' in action ? () => setCalls([]) : undefined,
      );
      setCalls(pending);
    } catch (cause: unknown) {
      const problem = turnFailure(cause, action, signal.aborted);
      if (problem.reason === 'resolved') {
        setCalls([]);
      }
      setFailure(problem);
      return problem.reason;
    } finally {
      request.current = null;
      setActivity('');
    }
  }

  function reset(saved?: SavedChat) {
    setSessionId(saved?.id);
    setCalls(saved?.calls ?? []);
    setFailure(undefined);
  }

  return { calls, activity, failure, sessionId, reset, run, request };
}

function useTranscript(initial?: SavedChat) {
  const [messages, setMessages] = useState<ChatMessage[]>(
    initial?.messages ?? [],
  );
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

  function retract() {
    setMessages((items) => items.slice(0, -1));
  }

  return { append, record, retract, messages, replace };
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
              details:
                item.details ??
                cache.get(saved.id)?.get(item.context.timestamp),
            }
          : item,
      ) ?? [],
    );
  };
}

export function useAskAI(options: ChatOptions, initial?: SavedChat) {
  const { append, record, retract, messages, replace } = useTranscript(initial);
  const { run, request, reset, failure, ...chat } = useAgent(
    options,
    append,
    record,
    initial,
  );

  /** Resolves to `false` if the service refused the message without saving it. */
  async function send(content: string) {
    if (request.current) {
      return false;
    }
    const context = currentPage(options.scope);
    const message = buildChatMessage(content, context);
    append({ id: uuidv4(), role: 'user', content, context });
    const refused = await run({ message });
    if (refused) {
      retract();
    }
    return !refused;
  }

  function decide(approved: boolean) {
    if (!request.current) {
      void run({ calls: chat.calls, approved });
    }
  }

  return {
    ...chat,
    error: failure?.message,
    blocked: failure?.reason === 'pending',
    messages,
    switchChat(saved?: SavedChat) {
      reset(saved);
      replace(chat.sessionId, saved);
    },
    send,
    decide,
    stop: () => request.current?.abort(),
  };
}
