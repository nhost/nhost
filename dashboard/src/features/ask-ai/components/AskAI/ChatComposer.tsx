import { ArrowUp, Square } from 'lucide-react';
import { type UseFormReturn, useWatch } from 'react-hook-form';
import { Button } from '@/components/ui/v3/button';
import { Textarea } from '@/components/ui/v3/textarea';
import type { useAskAI } from '@/features/ask-ai/hooks/useAskAI';

interface ChatComposerProps {
  form: UseFormReturn<{ message: string }>;
  chat: ReturnType<typeof useAskAI>;
}

export default function ChatComposer({ form, chat }: ChatComposerProps) {
  const draft = useWatch({ control: form.control, name: 'message' });
  const pending = chat.calls.length > 0 || chat.blocked;
  const busy = !!chat.activity;
  const submit = form.handleSubmit(({ message }) => {
    if (!pending && !busy) {
      chat.send(message);
      form.reset();
      form.setFocus('message');
    }
  });

  return (
    <form
      className="m-4 flex items-end rounded-xl border p-2 focus-within:border-primary"
      onSubmit={submit}
    >
      <Textarea
        {...form.register('message')}
        aria-label="Message"
        placeholder={
          chat.blocked
            ? 'Start a new chat to continue'
            : pending
              ? 'Review the proposed changes first'
              : 'Ask about Nhost…'
        }
        disabled={pending}
        rows={2}
        className="max-h-48 min-h-12 resize-y border-0 px-2 py-1"
        onKeyDown={(event) => {
          if (
            event.key === 'Enter' &&
            !event.shiftKey &&
            !event.nativeEvent.isComposing
          ) {
            event.preventDefault();
            if (!busy) {
              event.currentTarget.form?.requestSubmit();
            }
          }
        }}
      />
      {busy ? (
        <Button
          size="icon-sm"
          variant="outline"
          aria-label="Stop reply"
          onClick={chat.stop}
        >
          <Square className="size-3 fill-current" />
        </Button>
      ) : (
        <Button
          type="submit"
          size="icon-sm"
          aria-label="Send message"
          disabled={pending || !draft.trim()}
        >
          <ArrowUp />
        </Button>
      )}
    </form>
  );
}
