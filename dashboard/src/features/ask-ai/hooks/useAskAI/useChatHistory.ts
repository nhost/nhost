import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { useNhostClient } from '@/providers/nhost';
import { AGENT_ID } from './agent';
import { listChats, loadChat, type SavedChat } from './history';
import type { ChatOptions } from './useAskAI';

export function useChatHistory(
  options: ChatOptions,
  onOpen: (chat: SavedChat) => void,
) {
  const nhost = useNhostClient();
  const [selected, setSelected] = useState('');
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
    queryKey: [...key, 'messages', selected],
    queryFn: ({ signal }) => loadChat(nhost, options, selected, signal),
    enabled: !!selected,
    onSuccess: onOpen,
  });

  return {
    chats,
    session,
    selected,
    open: (id: string) => {
      if (id === selected) {
        void session.refetch();
      } else {
        setSelected(id);
      }
    },
  };
}
