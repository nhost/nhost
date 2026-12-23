import { ArrowUp, Square } from 'lucide-react';
import { useEffect } from 'react';
import { type UseFormReturn, useWatch } from 'react-hook-form';
import { Button } from '@/components/ui/v3/button';
import { Textarea } from '@/components/ui/v3/textarea';
import type { useAskAI } from '@/features/ask-ai/hooks/useAskAI';

interface ReplyButtonProps {
  busy: boolean;
  disabled: boolean;
  onStop: VoidFunction;
}

// The keys keep these as separate elements. Reusing one would turn Stop into
// the submit button during its own click and send the draft.
function ReplyButton({ busy, disabled, onStop }: ReplyButtonProps) {
  return busy ? (
    <Button
      key="stop"
      size="icon-sm"
      variant="outline"
      aria-label="Stop reply"
      onClick={onStop}
    >
      <Square className="size-3 fill-current" />
    </Button>
  ) : (
    <Button
      key="send"
      type="submit"
      size="icon-sm"
      aria-label="Send message"
      disabled={disabled}
    >
      <ArrowUp />
    </Button>
  );
}

interface ChatComposerProps {
  form: UseFormReturn<{ message: string }>;
  chat: ReturnType<typeof useAskAI>;
}

export default function ChatComposer({ form, chat }: ChatComposerProps) {
  const draft = useWatch({ control: form.control, name: 'message' });
  const pending = chat.calls.length > 0 || chat.blocked;
  const busy = !!chat.activity;
  const { setFocus } = form;

  // The composer mounts when the chat opens and when a saved chat replaces the
  // history list, which takes the focused row with it.
  useEffect(() => setFocus('message'), [setFocus]);

  const submit = form.handleSubmit(async ({ message }) => {
    if (pending || busy) {
      return;
    }
    form.reset();
    setFocus('message');
    const accepted = await chat.send(message);
    if (!accepted) {
      const typed = form.getValues('message');
      form.setValue('message', typed ? `${message}\n${typed}` : message);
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
        // Disabling it would drop focus out of the chat and break Escape.
        readOnly={pending}
        rows={2}
        className="max-h-48 min-h-12 resize-y border-0 px-2 py-1 read-only:cursor-not-allowed read-only:opacity-50"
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
      <ReplyButton
        busy={busy}
        disabled={pending || !draft.trim()}
        onStop={() => {
          chat.stop();
          setFocus('message');
        }}
      />
    </form>
  );
}
