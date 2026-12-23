import { Check, Copy } from 'lucide-react';
import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useFormContext } from 'react-hook-form';
import { Button } from '@/components/ui/v3/button';
import { Textarea } from '@/components/ui/v3/textarea';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/v3/tooltip';
import {
  type RuleNode,
  serializeNode,
  wrapPermissionsInAGroup,
} from '@/features/orgs/projects/database/dataGrid/utils/permissionUtils';
import { cn } from '@/lib/utils';
import { copy } from '@/utils/copy';

export interface JsonRuleEditorProps {
  name: string;
}

function serializeRule(value: unknown): string {
  if (!value || typeof value !== 'object') {
    return '{}';
  }

  if (!('type' in (value as object))) {
    return JSON.stringify(value, null, 2);
  }

  try {
    return JSON.stringify(serializeNode(value as RuleNode), null, 2);
  } catch {
    return '{}';
  }
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function JsonRuleEditor({ name }: JsonRuleEditorProps) {
  const {
    setValue,
    watch,
    setError,
    clearErrors,
    formState: { errors },
  } = useFormContext();
  const value = watch(name);

  const [draft, setDraft] = useState<string | null>(null);
  const [overflowing, setOverflowing] = useState(false);
  const [copied, setCopied] = useState(false);
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const copyResetTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  const displayed = draft ?? serializeRule(value);
  const error = errors[name]?.message as string | undefined;

  // biome-ignore lint/correctness/useExhaustiveDependencies: run only on unmount — name prop and clearErrors reference are stable
  useEffect(
    () => () => {
      clearErrors(name);
      if (copyResetTimerRef.current) {
        clearTimeout(copyResetTimerRef.current);
      }
    },
    [],
  );

  function handleCopy() {
    copy(displayed);
    setCopied(true);
    if (copyResetTimerRef.current) {
      clearTimeout(copyResetTimerRef.current);
    }
    copyResetTimerRef.current = setTimeout(() => setCopied(false), 1500);
  }

  // biome-ignore lint/correctness/useExhaustiveDependencies: re-run on `displayed` so the textarea resizes whenever its rendered content changes
  useLayoutEffect(() => {
    const el = textareaRef.current;
    if (!el) {
      return;
    }
    el.style.height = 'auto';
    const maxHeight = 384;
    const next = Math.min(el.scrollHeight, maxHeight);
    el.style.height = `${next}px`;
    setOverflowing(el.scrollHeight > maxHeight);
  }, [displayed]);

  function handleChange(event: React.ChangeEvent<HTMLTextAreaElement>) {
    const next = event.target.value;
    setDraft(next);

    const trimmed = next.trim();
    if (trimmed === '') {
      clearErrors(name);
      setValue(name, wrapPermissionsInAGroup({}), { shouldDirty: true });
      return;
    }

    let parsed: unknown;
    try {
      parsed = JSON.parse(trimmed);
    } catch {
      setError(name, { type: 'manual', message: 'Invalid JSON' });
      return;
    }

    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      setError(name, {
        type: 'manual',
        message: 'Rule must be a JSON object',
      });
      return;
    }

    const tree = wrapPermissionsInAGroup(parsed as Record<string, unknown>);
    clearErrors(name);
    setValue(name, tree, { shouldDirty: true });
  }

  return (
    <div className="relative mb-2">
      <Textarea
        ref={textareaRef}
        aria-label="Permission rule JSON"
        rows={1}
        spellCheck={false}
        value={displayed}
        onChange={handleChange}
        className={cn(
          'min-h-10 resize-none overflow-x-auto whitespace-pre py-2.5 pr-10 font-mono text-base leading-5 md:text-xs md:leading-5',
          overflowing ? 'overflow-y-auto' : 'overflow-y-hidden',
          error && 'border-destructive focus-visible:ring-destructive',
        )}
      />
      <Tooltip>
        <TooltipTrigger asChild>
          <Button
            type="button"
            variant="subtle"
            size="icon-sm"
            onClick={handleCopy}
            aria-label={copied ? 'Copied' : 'Copy JSON'}
            className="absolute top-1 right-3"
          >
            {copied ? (
              <Check className="h-4 w-4 text-[hsl(var(--color-success))]" />
            ) : (
              <Copy className="h-4 w-4" />
            )}
          </Button>
        </TooltipTrigger>
        <TooltipContent>{copied ? 'Copied' : 'Copy JSON'}</TooltipContent>
      </Tooltip>
    </div>
  );
}
