import {
  formatShortcutForOS,
  pick,
  useGraphiQL,
  useGraphiQLActions,
  useOperationsEditorState,
} from '@graphiql/react';
import { PlayIcon, Square } from 'lucide-react';
import { Button } from '@/components/ui/v3/button';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/v3/tooltip';
import { cn } from '@/lib/utils';

interface RunButtonProps {
  className?: string;
  /** Called on each press that runs the query, before the run starts. */
  onRun: VoidFunction;
}

/**
 * Runs the query; a query in progress is stopped first. While a subscription
 * is open it is a Stop button instead, as GraphiQL's run shortcut stops it
 * then. Off while the editor holds nothing to run: empty, or only comments
 * (like GraphiQL's welcome text).
 */
export default function RunButton({ className, onRun }: RunButtonProps) {
  const { run, stop } = useGraphiQLActions();
  const { isFetching, subscription, executingOperation } = useGraphiQL(
    pick('isFetching', 'subscription', 'executingOperation'),
  );
  // GraphiQL streams every request through its transport, queries too, so
  // an open stream alone doesn't mean a subscription.
  const isSubscribed =
    subscription !== null && executingOperation?.operation === 'subscription';
  const [query] = useOperationsEditorState();
  const hasQuery = query.replace(/#.*$/gm, '').trim() !== '';
  const shortcut = formatShortcutForOS('Ctrl+Enter');

  function executeQuery() {
    onRun();

    if (isFetching) {
      stop();
    }

    run();
  }

  if (isSubscribed) {
    return (
      <Tooltip>
        <TooltipTrigger asChild>
          <span className={cn('inline-flex', className)}>
            <Button
              size="xs"
              variant="outline"
              onClick={stop}
              aria-label="Stop subscription"
              className="gap-1.5 px-2.5"
            >
              <Square className="h-3.5 w-3.5 fill-current" />
              Stop
            </Button>
          </span>
        </TooltipTrigger>
        <TooltipContent side="top">{`Stop (${shortcut})`}</TooltipContent>
      </Tooltip>
    );
  }

  return (
    <Tooltip>
      <TooltipTrigger asChild>
        {/* A disabled button gets no hover, so the span carries the tooltip. */}
        <span className={cn('inline-flex', className)}>
          <Button
            size="xs"
            onClick={executeQuery}
            disabled={!hasQuery}
            aria-label="Execute GraphQL query"
            className="gap-1.5 px-2.5"
          >
            <PlayIcon className="h-3.5 w-3.5" />
            Run
          </Button>
        </span>
      </TooltipTrigger>
      <TooltipContent side="top">
        {hasQuery ? `Run (${shortcut})` : 'Write a query to run it'}
      </TooltipContent>
    </Tooltip>
  );
}
