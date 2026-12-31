import { ArrowUp, Square } from 'lucide-react';
import { useEffect, useLayoutEffect, useRef } from 'react';
import {
  type UseFormReturn,
  type UseFormSetFocus,
  useWatch,
} from 'react-hook-form';
import { Button } from '@/components/ui/v3/button';
import { Textarea } from '@/components/ui/v3/textarea';
import type { useAskAI } from '@/features/ask-ai/hooks/useAskAI';

interface MessageForm {
  message: string;
}

interface StopButtonProps {
  onStop: VoidFunction;
  setFocus: UseFormSetFocus<MessageForm>;
}

// A separate component, so Send never reuses this element. Browsers would
// otherwise turn Stop into the submit button mid-click and send the draft.
function StopButton({ onStop, setFocus }: StopButtonProps) {
  const button = useRef<HTMLButtonElement>(null);

  // The button goes away when the reply ends. Don't let focus go with it.
  useLayoutEffect(
    () => () => {
      if (button.current === document.activeElement) {
        setFocus('message');
      }
    },
    [setFocus],
  );

  return (
    <Button
      ref={button}
      size="icon-sm"
      variant="outline"
      aria-label="Stop reply"
      onClick={onStop}
    >
      <Square className="size-3 fill-current" />
    </Button>
  );
}

interface ChatComposerProps {
  form: UseFormReturn<MessageForm>;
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
    // Focus first: reset() forgets the field until the next render.
    setFocus('message');
    form.reset();
    const accepted = await chat.send(message);
    if (!accepted) {
      const typed = form.getValues('message');
      form.setValue('message', typed ? `${message}\n${typed}` : message);
    }
  });

  return (
    <form
      className="mx-4 my-2 flex flex-col items-end gap-1 rounded-xl border p-2 focus-within:border-primary"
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
        className="max-h-48 min-h-12 resize-none border-0 px-1 py-1 [field-sizing:content] read-only:cursor-not-allowed read-only:opacity-50"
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
        <StopButton onStop={chat.stop} setFocus={setFocus} />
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
