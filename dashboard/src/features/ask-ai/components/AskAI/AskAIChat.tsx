import { zodResolver } from '@hookform/resolvers/zod';
import { Box, Info } from 'lucide-react';
import { type ReactNode, useState } from 'react';
import { useForm } from 'react-hook-form';
import { z } from 'zod';
import { DialogDescription } from '@/components/ui/v3/dialog';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/v3/tooltip';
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
      scopeLabel={org && <ChatScope org={org} project={project} />}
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
  scopeLabel: ReactNode;
  transfer?: ChatTransfer;
}

const messageSchema = z.object({ message: z.string().trim().min(1) });

interface ChatScopeProps {
  org: Org;
  project?: Org['apps'][number];
}

function ChatScope({ org, project }: ChatScopeProps) {
  return (
    <Tooltip>
      <TooltipTrigger className="mx-4 flex cursor-help items-center gap-1.5 rounded-sm text-muted-foreground text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
        <Box className="size-3.5 shrink-0 text-primary" />
        <span className="truncate">{org.name}</span>
        {project && (
          <>
            <span className="text-disabled">/</span>
            <span className="max-w-[70%] shrink-0 truncate">
              {project.name}
            </span>
          </>
        )}
      </TooltipTrigger>
      <TooltipContent
        align="start"
        sideOffset={6}
        className="max-w-72 space-y-1 [overflow-wrap:anywhere]"
      >
        <div>
          {org.name} <span className="text-muted-foreground">({org.slug})</span>
        </div>
        {project && (
          <div>
            {project.name}{' '}
            <span className="text-muted-foreground">({project.subdomain})</span>
          </div>
        )}
      </TooltipContent>
    </Tooltip>
  );
}

function ContextNote({ scope }: Pick<ChatOptions, 'scope'>) {
  const ids = scope.projectId
    ? ', plus the project and organization IDs'
    : scope.organizationId
      ? ', plus the organization ID'
      : '';
  return (
    <DialogDescription className="mx-4 mb-3 flex gap-1.5 text-xs">
      <Info className="mt-0.5 size-3 shrink-0" />
      <span>
        Chats are saved. Each message includes the page URL and title{ids}.
        Don’t share secrets.
      </span>
    </DialogDescription>
  );
}

// Keep the session, stream and draft alive while the window is minimized.
function Conversation({
  controls,
  orgs,
  scopeLabel,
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
  // An unanswered approval doesn't lock the chat. The service keeps it, and
  // history restores it.
  const locked = !!chat.activity;

  function switchChat(saved?: SavedChat) {
    chat.switchChat(saved);
    // Keep unsent text for a new chat.
    if (saved) {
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
          <Transcript
            chat={chat}
            onDecide={(approved) => {
              chat.decide(approved);
              form.setFocus('message');
            }}
          />
          {scopeLabel}
          <ChatComposer form={form} chat={chat} />
          <ContextNote scope={options.scope} />
        </>
      )}
    </ChatWindow>
  );
}
