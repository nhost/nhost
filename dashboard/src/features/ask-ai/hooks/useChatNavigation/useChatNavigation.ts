import type { NextRouter } from 'next/router';
import { useEffect, useSyncExternalStore } from 'react';
import type { SavedChat } from '@/features/ask-ai/hooks/useAskAI';
import type { ChatDestination } from '@/features/ask-ai/utils/chatDestination';

export interface ChatTransfer {
  userId: string;
  destination: ChatDestination;
  chat: SavedChat;
  maximized: boolean;
}

// Project changes clear the query cache, and changing layouts remounts the
// header. Hand off once in memory, never through the URL or browser storage.
let pending: ChatTransfer | undefined;
let expiry: number | undefined;
const listeners = new Set<VoidFunction>();

function subscribe(listener: VoidFunction) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

function update(transfer?: ChatTransfer) {
  window.clearTimeout(expiry);
  pending = transfer;
  // Expire even if a redirect lands on a page without a dashboard header.
  if (transfer) {
    expiry = window.setTimeout(() => update(), 30000);
  }
  for (const listener of listeners) {
    listener();
  }
}

export async function navigateToChat(
  router: NextRouter,
  transfer: ChatTransfer,
) {
  update(transfer);
  try {
    if (await router.push(transfer.destination.href)) {
      return true;
    }
  } catch {
    // Stay in history if a route guard cancels the navigation.
  }
  if (pending === transfer) {
    update();
  }
  return false;
}

export function useChatNavigation(
  userId?: string,
  orgSlug?: string,
  appSubdomain?: string,
) {
  const transfer = useSyncExternalStore(
    subscribe,
    () => pending,
    () => undefined,
  );
  useEffect(() => {
    if (transfer && transfer === pending && transfer.userId !== userId) {
      update();
    }
  }, [transfer, userId]);

  return transfer &&
    transfer.userId === userId &&
    transfer.destination.orgSlug === orgSlug &&
    transfer.destination.appSubdomain === appSubdomain
    ? transfer
    : undefined;
}

export function useConsumeChat(transfer: ChatTransfer | undefined) {
  useEffect(() => {
    if (transfer && transfer === pending) {
      update();
    }
  }, [transfer]);
}
