import {
  ArrowLeft,
  ArrowUpRight,
  ChevronRight,
  Loader2,
  MessageSquare,
} from 'lucide-react';
import { useRef } from 'react';
import { Button } from '@/components/ui/v3/button';
import { DialogDescription } from '@/components/ui/v3/dialog';
import type {
  ChatOptions,
  ChatSummary,
  SavedChat,
} from '@/features/ask-ai/hooks/useAskAI';
import { useChatHistory } from '@/features/ask-ai/hooks/useChatHistory';
import {
  type DashboardScope,
  sameScope,
} from '@/features/ask-ai/utils/buildChatMessage';
import { chatDestination } from '@/features/ask-ai/utils/chatDestination';
import type { Org } from '@/features/orgs/projects/hooks/useOrgs';
import { Messages } from './Transcript';

interface ChatHistoryProps {
  options: ChatOptions;
  orgs: Org[];
  maximized: boolean;
  currentId?: string;
  onOpen: (chat: SavedChat) => void;
  onBack: VoidFunction;
}

function scopeLabel(scope?: DashboardScope) {
  if (!scope) {
    return 'Unknown context';
  }
  return (
    [
      scope.organizationSlug || scope.organizationId,
      scope.projectSubdomain || scope.projectId,
    ]
      .filter(Boolean)
      .join(' / ') || 'Dashboard'
  );
}

interface SessionRowProps {
  item: ChatSummary;
  current: boolean;
  navigates: boolean;
  loading: boolean;
  disabled: boolean;
  onClick: VoidFunction;
}

function SessionRow({
  item,
  current,
  navigates,
  loading,
  disabled,
  onClick,
}: SessionRowProps) {
  return (
    <Button
      variant="ghost"
      size="inline"
      className="flex w-full justify-start gap-3 p-3 text-left"
      onClick={onClick}
      disabled={disabled}
      aria-current={current}
    >
      <MessageSquare className="text-muted-foreground" />
      <span className="min-w-0 flex-1">
        <span className="block truncate">{item.title}</span>
        <span className="block truncate text-muted-foreground text-xs">
          {current && 'Current · '}
          {scopeLabel(item.scope)} · {new Date(item.updatedAt).toLocaleString()}
        </span>
      </span>
      {loading ? (
        <Loader2 className="animate-spin" />
      ) : navigates ? (
        <ArrowUpRight aria-label="Switch context" />
      ) : (
        <ChevronRight />
      )}
    </Button>
  );
}

interface ListProps extends ChatHistoryProps {
  history: ReturnType<typeof useChatHistory>;
}

function ChatList({ options, currentId, onBack, history, orgs }: ListProps) {
  const { chats, session, selected, open, navigation } = history;
  const busy = session.isFetching || navigation === 'pending';
  const items = chats.data?.pages.flatMap((page) => page.items) ?? [];

  function row(item: ChatSummary) {
    const current = item.id === currentId;
    return (
      <SessionRow
        key={item.id}
        item={item}
        current={current}
        onClick={() => (current ? onBack() : open(item))}
        navigates={
          !sameScope(item.scope, options.scope) &&
          !!chatDestination(item.scope, orgs)
        }
        disabled={busy}
        loading={selected?.id === item.id && busy}
      />
    );
  }

  const here = items.filter((item) => sameScope(item.scope, options.scope));
  const others = items.filter((item) => !sameScope(item.scope, options.scope));
  return (
    <>
      {(session.isError || navigation === 'failed') && (
        <p role="alert" className="p-2 text-destructive">
          Couldn’t open this chat. Select it to try again.
        </p>
      )}
      <h4 className="font-medium">Sessions for this context</h4>
      {here.map(row)}
      {!here.length && (
        <p className="py-2 text-muted-foreground">
          {chats.hasNextPage
            ? 'No matches in the sessions loaded so far.'
            : 'No sessions in this context yet.'}
        </p>
      )}
      {others.length > 0 && (
        <>
          <h4 className="mt-4 border-t pt-4 font-medium">Other sessions</h4>
          {others.map(row)}
        </>
      )}
      <HistoryPager chats={chats} />
    </>
  );
}

interface PagerProps {
  chats: ReturnType<typeof useChatHistory>['chats'];
}

function HistoryPager({ chats }: PagerProps) {
  if (chats.isError) {
    return (
      <p role="alert">
        Couldn’t load chats.{' '}
        <Button size="inline" variant="link" onClick={() => chats.refetch()}>
          Try again
        </Button>
      </p>
    );
  }
  if (!chats.hasNextPage) {
    return null;
  }
  return (
    <Button
      variant="ghost"
      className="w-full"
      disabled={chats.isFetching}
      onClick={() => chats.fetchNextPage()}
    >
      {chats.isFetchingNextPage ? 'Loading…' : 'Load older chats'}
    </Button>
  );
}

interface PreviewProps {
  selected: ChatSummary;
  chat: SavedChat;
  onBack: VoidFunction;
}

function ChatPreview({ selected, chat, onBack }: PreviewProps) {
  return (
    <>
      <div className="p-4">
        <Button size="xs" variant="ghost" onClick={onBack}>
          <ArrowLeft /> Back to history
        </Button>
        <DialogDescription className="mt-2 text-xs [overflow-wrap:anywhere]">
          Read-only.{' '}
          {selected.scope
            ? `You no longer have access to ${scopeLabel(selected.scope)}.`
            : 'This chat has no saved context.'}
        </DialogDescription>
      </div>
      <div className="min-h-0 flex-1 space-y-4 overflow-y-auto px-5 pb-4 text-sm">
        <Messages messages={chat.messages} />
      </div>
    </>
  );
}

export default function ChatHistory(props: ChatHistoryProps) {
  const region = useRef<HTMLElement>(null);
  const history = useChatHistory(
    props.options,
    props.onOpen,
    props.orgs,
    props.maximized,
  );
  const { chats, session, selected, navigation } = history;

  // Opening a chat disables its row and leaving a preview removes the button,
  // so move focus off them first.
  function open(item?: ChatSummary) {
    region.current?.focus();
    history.open(item);
  }

  return (
    <section
      ref={region}
      tabIndex={-1}
      aria-label="Chat history"
      className="flex min-h-0 flex-1 flex-col outline-none"
    >
      {selected && session.data && navigation === 'preview' ? (
        <ChatPreview
          selected={selected}
          chat={session.data}
          onBack={() => open()}
        />
      ) : (
        <div className="min-h-0 flex-1 overflow-y-auto p-4 text-sm">
          <h3 className="font-semibold">Chat history</h3>
          <DialogDescription className="mb-4 text-xs">
            Chats marked with an arrow (↗) open in their original context.
          </DialogDescription>
          {chats.isLoading ? (
            <p role="status">Loading chats…</p>
          ) : chats.data ? (
            <ChatList {...props} history={{ ...history, open }} />
          ) : (
            <HistoryPager chats={chats} />
          )}
        </div>
      )}
    </section>
  );
}
