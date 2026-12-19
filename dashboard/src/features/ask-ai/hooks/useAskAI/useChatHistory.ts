import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { sameScope } from '@/features/ask-ai/utils/buildChatMessage';
import { useNhostClient } from '@/providers/nhost';
import { AGENT_ID } from './agent';
import {
  type ChatSummary,
  listChats,
  loadChat,
  type SavedChat,
} from './history';
import type { ChatOptions } from './useAskAI';

export function useChatHistory(
  options: ChatOptions,
  onOpen: (chat: SavedChat) => void,
) {
  const nhost = useNhostClient();
  const [selected, setSelected] = useState<ChatSummary>();
  const { userId, scope } = options;
  const key = [
    'ask-ai',
    AGENT_ID,
    userId,
    scope.organizationId,
    scope.projectId,
  ];
  const common = { cacheTime: 0, retry: false, refetchOnWindowFocus: false };
  const chats = useInfiniteQuery({
    ...common,
    queryKey: [...key, 'sessions'],
    queryFn: ({ pageParam = 0, signal }) =>
      listChats(nhost, options, pageParam, signal),
    getNextPageParam: (last) => last.next,
  });
  const session = useQuery({
    ...common,
    queryKey: [...key, 'messages', selected?.id],
    queryFn: selected
      ? ({ signal }) => loadChat(nhost, options, selected, signal)
      : undefined,
    enabled: !!selected,
    onSuccess: sameScope(selected?.scope, scope) ? onOpen : undefined,
  });

  function open(item?: ChatSummary) {
    if (item && item.id === selected?.id) {
      void session.refetch();
    } else {
      setSelected(item);
    }
  }

  return { chats, session, selected, open };
}
