import { ChevronRight, Loader2, MessageSquare } from 'lucide-react';
import { Button } from '@/components/ui/v3/button';
import { DialogDescription } from '@/components/ui/v3/dialog';
import {
  type ChatOptions,
  type SavedChat,
  useChatHistory,
} from '@/features/ask-ai/hooks/useAskAI';

interface ChatHistoryProps {
  options: ChatOptions;
  currentId?: string;
  onOpen: (chat: SavedChat) => void;
  onBack: VoidFunction;
}

interface SessionRowProps {
  title: string;
  updatedAt: string;
  current: boolean;
  loading: boolean;
  disabled: boolean;
  onClick: VoidFunction;
}

function SessionRow({
  title,
  updatedAt,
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
        <span className="block truncate">{title}</span>
        <span className="text-muted-foreground text-xs">
          {current && 'Current · '}
          {new Date(updatedAt).toLocaleString()}
        </span>
      </span>
      {loading ? <Loader2 className="animate-spin" /> : <ChevronRight />}
    </Button>
  );
}

function ChatList({ options, currentId, onOpen, onBack }: ChatHistoryProps) {
  const { chats, session, selected, open } = useChatHistory(options, onOpen);
  const items = chats.data?.pages.flatMap((page) => page.items) ?? [];

  if (chats.isLoading) {
    return <p role="status">Loading chats…</p>;
  }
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
  return (
    <>
      {session.isError && (
        <p role="alert" className="p-2 text-destructive">
          Couldn’t open this chat. Select it to try again.
        </p>
      )}
      {!items.length && (
        <p className="p-2 text-muted-foreground">No matching chats here yet.</p>
      )}
      {items.map(({ id, title, updatedAt }) => (
        <SessionRow
          key={id}
          title={title}
          updatedAt={updatedAt}
          onClick={() => (id === currentId ? onBack() : open(id))}
          disabled={session.isFetching}
          current={id === currentId}
          loading={selected === id && session.isFetching}
        />
      ))}
      {chats.hasNextPage && (
        <Button
          variant="ghost"
          className="w-full"
          disabled={chats.isFetching}
          onClick={() => chats.fetchNextPage()}
        >
          {chats.isFetchingNextPage ? 'Loading…' : 'Load older chats'}
        </Button>
      )}
    </>
  );
}

export default function ChatHistory(props: ChatHistoryProps) {
  const { projectSubdomain, organizationSlug } = props.options.scope;
  return (
    <div className="min-h-0 flex-1 overflow-y-auto p-4 text-sm">
      <h3 className="font-semibold">Chat history</h3>
      <DialogDescription className="mb-3 break-words text-xs">
        {projectSubdomain || organizationSlug
          ? `Your conversations in ${[organizationSlug, projectSubdomain].filter(Boolean).join(' / ')}.`
          : 'Your conversations outside organizations and projects.'}{' '}
        Tool activity and token counts are only available during this visit.
      </DialogDescription>
      <ChatList {...props} />
    </div>
  );
}
