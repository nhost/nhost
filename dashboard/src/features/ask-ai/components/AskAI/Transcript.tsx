import { Loader2, Sparkles } from 'lucide-react';
import { memo, useEffect, useRef, useState } from 'react';
import Markdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { Button } from '@/components/ui/v3/button';
import type { SavedChat, useAskAI } from '@/features/ask-ai/hooks/useAskAI';
import Question from './TurnDetails';

interface TranscriptProps {
  chat: ReturnType<typeof useAskAI>;
  onDecide: (approved: boolean) => void;
}

interface ReplyProps {
  content: string;
}

function AssistantReply({ content }: ReplyProps) {
  return (
    <div className="prose prose-sm dark:prose-invert max-w-none prose-pre:overflow-x-auto [overflow-wrap:anywhere]">
      <Markdown
        remarkPlugins={[remarkGfm]}
        disallowedElements={['img']}
        components={{
          a: ({ href, children }) =>
            href ? (
              <a href={href} target="_blank" rel="noopener noreferrer">
                {children}
              </a>
            ) : (
              <span>{children}</span>
            ),
        }}
      >
        {content}
      </Markdown>
    </div>
  );
}

const Reply = memo(AssistantReply);

export function Messages({ messages }: Pick<SavedChat, 'messages'>) {
  return messages.map((message) =>
    message.role === 'user' ? (
      <Question key={message.id} {...message} />
    ) : (
      <Reply key={message.id} content={message.content} />
    ),
  );
}

function Approval({ chat: { calls, activity }, onDecide }: TranscriptProps) {
  return (
    <div className="space-y-3 rounded-lg border p-4">
      <h3 className="font-semibold">Review proposed changes</h3>
      <p>
        These actions will run with your permissions. Check the target and
        arguments before approving.
      </p>
      {calls.map((call) => (
        <div key={call.id}>
          <strong className="break-all">{call.name}</strong>
          <pre className="mt-1 whitespace-pre-wrap rounded-md bg-muted p-3 text-xs [overflow-wrap:anywhere]">
            {call.rawArguments || 'Arguments unavailable'}
          </pre>
        </div>
      ))}
      <div className="flex justify-end gap-2">
        <Button
          variant="outline"
          disabled={!!activity}
          onClick={() => onDecide(false)}
        >
          Deny all
        </Button>
        <Button
          disabled={
            !!activity || calls.some((call) => !call.rawArguments?.trim())
          }
          onClick={() => onDecide(true)}
        >
          Approve all
        </Button>
      </div>
    </div>
  );
}

function ElapsedTime() {
  const [seconds, setSeconds] = useState(0);
  useEffect(() => {
    const start = performance.now();
    const timer = window.setInterval(() => {
      setSeconds(Math.floor((performance.now() - start) / 1000));
    }, 1000);
    return () => window.clearInterval(timer);
  }, []);

  return seconds > 0 ? (
    <span aria-hidden="true" className="tabular-nums">
      {seconds}s
    </span>
  ) : null;
}

function Welcome() {
  return (
    <div className="mx-auto flex min-h-full max-w-xs flex-col items-center justify-center gap-3 py-6 text-center">
      <Sparkles className="size-7 text-primary" />
      <h2 className="font-semibold text-lg">How can I help?</h2>
      <p className="text-muted-foreground">
        Ask about a setting, investigate a deployment, or check your project’s
        health. I’ll ask before making changes.
      </p>
    </div>
  );
}

function useFollowReplies() {
  const container = useRef<HTMLDivElement>(null);
  const follow = useRef(true);

  useEffect(() => {
    const node = container.current;
    if (node && follow.current) {
      node.scrollTop = node.scrollHeight;
    }
  });

  return { container, follow };
}

export default function Transcript({ chat, onDecide }: TranscriptProps) {
  const { messages, calls, activity, error } = chat;
  const { container, follow } = useFollowReplies();
  return (
    <div
      ref={container}
      role="log"
      aria-label="Conversation"
      className="min-h-0 flex-1 space-y-4 overflow-y-auto px-5 py-4 text-sm"
      onScroll={({ currentTarget: node }) => {
        follow.current =
          node.scrollHeight - node.clientHeight - node.scrollTop < 48;
      }}
    >
      {!messages.length && <Welcome />}
      <Messages messages={messages} />
      {activity && (
        <div
          role="status"
          className="flex items-center gap-2 text-muted-foreground text-xs [overflow-wrap:anywhere]"
        >
          <Loader2 className="size-3 motion-safe:animate-spin" /> {activity}
          <ElapsedTime key={activity} />
        </div>
      )}
      {error && (
        <p role="alert" className="text-destructive">
          {error}
        </p>
      )}
      {calls.length > 0 && <Approval chat={chat} onDecide={onDecide} />}
    </div>
  );
}
