import { zodResolver } from '@hookform/resolvers/zod';
import { useState } from 'react';
import { useForm } from 'react-hook-form';
import { z } from 'zod';
import { DialogDescription } from '@/components/ui/v3/dialog';
import {
  type ChatOptions,
  type SavedChat,
  useAskAI,
} from '@/features/ask-ai/hooks/useAskAI';
import {
  type ChatTransfer,
  useConsumeChat,
} from '@/features/ask-ai/hooks/useChatNavigation';
import { sameScope } from '@/features/ask-ai/utils/buildChatMessage';
import { type Org, useOrgs } from '@/features/orgs/projects/hooks/useOrgs';
import ChatComposer from './ChatComposer';
import ChatHistory from './ChatHistory';
import ChatWindow, { type WindowControls } from './ChatWindow';
import Transcript from './Transcript';

interface AskAIChatProps extends WindowControls {
  transfer?: ChatTransfer;
  orgSlug?: string;
  appSubdomain?: string;
  aiUrl: string;
  userId: string;
}

export default function AskAIChat({
  orgSlug,
  appSubdomain,
  aiUrl,
  userId,
  transfer,
  ...controls
}: AskAIChatProps) {
  const { currentOrg, orgs, loading } = useOrgs();
  const org = orgSlug && currentOrg?.slug === orgSlug ? currentOrg : undefined;
  const project = org?.apps.find((app) => app.subdomain === appSubdomain);

  if ((orgSlug && !org) || (appSubdomain && !project)) {
    return (
      <ChatWindow {...controls}>
        <DialogDescription className="p-4">
          {loading
            ? 'Loading page context…'
            : 'Could not load this page’s context. Refresh the page to try again.'}
        </DialogDescription>
      </ChatWindow>
    );
  }

  return (
    <Conversation
      key={JSON.stringify([org?.id, project?.id])}
      controls={controls}
      orgs={orgs}
      transfer={transfer}
      aiUrl={aiUrl}
      userId={userId}
      scope={{
        organizationId: org?.id,
        organizationSlug: org?.slug,
        projectId: project?.id,
        projectSubdomain: project?.subdomain,
        region: project?.region?.name,
      }}
    />
  );
}

interface ConversationProps extends ChatOptions {
  controls: WindowControls;
  orgs: Org[];
  transfer?: ChatTransfer;
}

const messageSchema = z.object({ message: z.string().trim().min(1) });

function ContextNote({
  scope: { organizationSlug, projectSubdomain },
}: Pick<ChatOptions, 'scope'>) {
  return (
    <DialogDescription className="px-5 pt-4 text-xs">
      Chats are saved. Each message shares the current page URL and title
      {organizationSlug ? ' and the IDs for ' : ''}
      <strong className="break-all">
        {[organizationSlug, projectSubdomain].filter(Boolean).join(' / ')}
      </strong>
      . Don’t share secrets.
    </DialogDescription>
  );
}

// Keep the session, stream and draft alive while the window is minimized.
function Conversation({
  controls,
  orgs,
  transfer,
  ...options
}: ConversationProps) {
  const initial =
    transfer && sameScope(transfer.destination.scope, options.scope)
      ? transfer.chat
      : undefined;
  const chat = useAskAI(options, initial);
  useConsumeChat(transfer);
  const [history, setHistory] = useState(false);
  const form = useForm({
    defaultValues: { message: '' },
    resolver: zodResolver(messageSchema),
  });
  // A failed decision may never succeed. The service keeps the batch and history
  // restores it, so leaving the chat loses nothing.
  const locked = !!chat.activity || (!!chat.calls.length && !chat.error);

  function switchChat(saved?: SavedChat) {
    chat.switchChat(saved);
    // A refused question is back in the composer. Let New chat send it.
    if (saved || !chat.blocked) {
      form.reset();
    }
    setHistory(false);
  }

  return (
    <ChatWindow
      {...controls}
      history={history}
      onHistory={locked ? undefined : () => setHistory(!history)}
      onNewChat={locked ? undefined : () => switchChat()}
    >
      {history ? (
        <ChatHistory
          options={options}
          orgs={orgs}
          maximized={controls.maximized}
          currentId={chat.sessionId}
          onOpen={switchChat}
          onBack={() => setHistory(false)}
        />
      ) : (
        <>
          <ContextNote scope={options.scope} />
          <Transcript
            chat={chat}
            onDecide={(approved) => {
              chat.decide(approved);
              form.setFocus('message');
            }}
          />
          <ChatComposer form={form} chat={chat} />
        </>
      )}
    </ChatWindow>
  );
}
