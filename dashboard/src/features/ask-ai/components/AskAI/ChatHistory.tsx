import { ArrowLeft, ChevronRight, Loader2, MessageSquare } from 'lucide-react';
import { Button } from '@/components/ui/v3/button';
import { DialogDescription } from '@/components/ui/v3/dialog';
import {
  type ChatOptions,
  type ChatSummary,
  type SavedChat,
  useChatHistory,
} from '@/features/ask-ai/hooks/useAskAI';
import {
  type DashboardScope,
  sameScope,
} from '@/features/ask-ai/utils/buildChatMessage';
import { Messages } from './Transcript';

interface ChatHistoryProps {
  options: ChatOptions;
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
  loading: boolean;
  disabled: boolean;
  onClick: VoidFunction;
}

function SessionRow({
  item,
  current,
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
      {loading ? <Loader2 className="animate-spin" /> : <ChevronRight />}
    </Button>
  );
}

interface ListProps extends ChatHistoryProps {
  history: ReturnType<typeof useChatHistory>;
}

function ChatList({ options, currentId, onBack, history }: ListProps) {
  const { chats, session, selected, open } = history;
  const items = chats.data?.pages.flatMap((page) => page.items) ?? [];

  function row(item: ChatSummary) {
    const current = item.id === currentId;
    return (
      <SessionRow
        key={item.id}
        item={item}
        current={current}
        onClick={() => (current ? onBack() : open(item))}
        disabled={session.isFetching}
        loading={selected?.id === item.id && session.isFetching}
      />
    );
  }

  const here = items.filter((item) => sameScope(item.scope, options.scope));
  const others = items.filter((item) => !sameScope(item.scope, options.scope));
  return (
    <>
      {session.isError && (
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

export default function ChatHistory(props: ChatHistoryProps) {
  const history = useChatHistory(props.options, props.onOpen);
  const { chats, session, selected, open } = history;
  if (
    selected &&
    session.data &&
    !sameScope(selected.scope, props.options.scope)
  ) {
    return (
      <>
        <div className="p-4">
          <Button size="xs" variant="ghost" onClick={() => open()}>
            <ArrowLeft /> Back to history
          </Button>
          <DialogDescription className="mt-2 text-xs [overflow-wrap:anywhere]">
            Read-only.{' '}
            {selected.scope
              ? `Return to ${scopeLabel(selected.scope)} to continue this chat.`
              : 'This chat has no saved context.'}
          </DialogDescription>
        </div>
        <div className="min-h-0 flex-1 space-y-4 overflow-y-auto px-5 pb-4 text-sm">
          <Messages messages={session.data.messages} />
        </div>
      </>
    );
  }

  return (
    <div className="min-h-0 flex-1 overflow-y-auto p-4 text-sm">
      <h3 className="font-semibold">Chat history</h3>
      <DialogDescription className="mb-4 text-xs">
        Tool activity and token counts are only available during this visit.
      </DialogDescription>
      {chats.isLoading ? (
        <p role="status">Loading chats…</p>
      ) : chats.data ? (
        <ChatList {...props} history={history} />
      ) : (
        <HistoryPager chats={chats} />
      )}
    </div>
  );
}
