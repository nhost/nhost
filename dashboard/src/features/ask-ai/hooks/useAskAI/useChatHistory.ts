import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { useRouter } from 'next/router';
import { useState } from 'react';
import { navigateToChat } from '@/features/ask-ai/hooks/useChatNavigation';
import { sameScope } from '@/features/ask-ai/utils/buildChatMessage';
import { chatDestination } from '@/features/ask-ai/utils/chatDestination';
import type { Org } from '@/features/orgs/projects/hooks/useOrgs';
import { useNhostClient } from '@/providers/nhost';
import { AGENT_ID } from './agent';
import {
  type ChatSummary,
  listChats,
  loadChat,
  type SavedChat,
} from './history';
import type { ChatOptions } from './useAskAI';

const common = { cacheTime: 0, retry: false, refetchOnWindowFocus: false };

function useSessions(options: ChatOptions) {
  const nhost = useNhostClient();
  const { userId, scope } = options;
  const key = [
    'ask-ai',
    AGENT_ID,
    userId,
    scope.organizationId,
    scope.projectId,
  ];
  const chats = useInfiniteQuery({
    ...common,
    queryKey: [...key, 'sessions'],
    queryFn: ({ pageParam = 0, signal }) =>
      listChats(nhost, options, pageParam, signal),
    getNextPageParam: (last) => last.next,
  });
  return { chats, key, nhost };
}

export function useChatHistory(
  options: ChatOptions,
  onOpen: (chat: SavedChat) => void,
  orgs: Org[],
  maximized: boolean,
) {
  const router = useRouter();
  const { chats, key, nhost } = useSessions(options);
  const [selected, setSelected] = useState<ChatSummary>();
  const [navigation, setNavigation] = useState<
    'pending' | 'failed' | 'preview'
  >();
  const session = useQuery({
    ...common,
    queryKey: [...key, 'messages', selected?.id],
    queryFn: selected
      ? ({ signal }) => loadChat(nhost, options, selected, signal)
      : undefined,
    enabled: !!selected,
    async onSuccess(chat) {
      if (sameScope(selected?.scope, options.scope)) {
        onOpen(chat);
        return;
      }
      const destination = chatDestination(selected?.scope, orgs);
      if (!destination) {
        setNavigation('preview');
        return;
      }
      setNavigation('pending');
      const moved = await navigateToChat(router, {
        userId: options.userId,
        destination,
        chat,
        maximized,
      });
      if (!moved) {
        setNavigation('failed');
      }
    },
  });

  function open(item?: ChatSummary) {
    setNavigation(undefined);
    if (item && item.id === selected?.id) {
      void session.refetch();
    } else {
      setSelected(item);
    }
  }

  return { chats, session, selected, open, navigation };
}
