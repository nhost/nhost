import { pick, ResponseEditor, useGraphiQL } from '@graphiql/react';
import { Braces } from 'lucide-react';
import { CopyToClipboardButton } from '@/components/presentational/CopyToClipboardButton';
import {
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
} from '@/components/ui/v3/tabs';
import {
  PLAYGROUND_TAB_CLASSES,
  PLAYGROUND_TAB_PANEL_CLASSES,
} from '@/features/orgs/projects/graphql/common/constants/playground';
import { cn } from '@/lib/utils';
import PlaygroundDocs from './PlaygroundDocs';
import QueryHistory, {
  ClearRecentButton,
  useHasRecentHistory,
  useHistoryCount,
} from './QueryHistory';
import ResponseStatus, { useResponseDescription } from './ResponseStatus';
import type { PlaygroundPanelTab } from './types';

interface ResponsePaneProps {
  tab: PlaygroundPanelTab;
  onTabChange: (tab: PlaygroundPanelTab) => void;
  /** Called after History or Docs opened a query, to show it. */
  onOpenQuery: VoidFunction;
}

function ResponseTabs() {
  const historyCount = useHistoryCount();

  return (
    <TabsList
      variant="underline"
      className="hidden h-full min-w-0 items-stretch lg:flex"
    >
      <TabsTrigger
        variant="underline"
        value="response"
        className={PLAYGROUND_TAB_CLASSES}
      >
        Response
      </TabsTrigger>
      <TabsTrigger
        variant="underline"
        value="history"
        className={PLAYGROUND_TAB_CLASSES}
      >
        History
        {historyCount > 0 && (
          <span className="rounded-full bg-primary/10 px-1.5 font-medium text-primary text-xs leading-5">
            {historyCount}
          </span>
        )}
      </TabsTrigger>
      <TabsTrigger
        variant="underline"
        value="docs"
        className={PLAYGROUND_TAB_CLASSES}
      >
        Docs
      </TabsTrigger>
    </TabsList>
  );
}

interface ResponseToolbarProps {
  tab: PlaygroundPanelTab;
  responseText?: string | null;
}

function ResponseToolbar({ tab, responseText }: ResponseToolbarProps) {
  const hasRecent = useHasRecentHistory();

  const status = useResponseDescription();
  const showClear = tab === 'history' && hasRecent;
  const showStatus = tab === 'response' && status !== null;

  return (
    <div
      className={cn(
        'h-12 shrink-0 items-stretch justify-between gap-4 border-b pr-2 pl-4 lg:flex',
        showClear || showStatus ? 'flex' : 'hidden',
      )}
    >
      <ResponseTabs />

      {showClear && (
        <div className="ml-auto flex items-center">
          <ClearRecentButton />
        </div>
      )}

      {tab === 'response' && (
        <div className="ml-auto flex min-w-0 items-center gap-2">
          {status && <ResponseStatus description={status} />}
          {responseText && (
            <span className="hidden lg:inline-flex">
              <CopyToClipboardButton
                textToCopy={responseText}
                title="Response"
              />
            </span>
          )}
        </div>
      )}
    </div>
  );
}

interface ResponsePanelProps {
  isEmpty: boolean;
}

function ResponsePanel({ isEmpty }: ResponsePanelProps) {
  return (
    <TabsContent
      value="response"
      forceMount
      className={cn(
        PLAYGROUND_TAB_PANEL_CLASSES,
        // The status and copy are in the row above, so GraphiQL's own bar
        // for them doesn't show.
        'relative min-h-0 flex-1 [&_.graphiql-response-header]:hidden',
      )}
    >
      <ResponseEditor />

      {isEmpty && (
        <div className="pointer-events-none absolute inset-0 flex flex-col items-center justify-center gap-5 px-4 py-16 text-center">
          <span aria-hidden="true" className="flex shrink-0 text-disabled">
            <Braces strokeWidth={1} className="h-12 w-12" />
          </span>
          <div className="flex w-full flex-col gap-1 sm:max-w-md">
            <h3 className="font-semibold text-foreground text-lg">
              No response yet
            </h3>
            <p className="text-muted-foreground text-sm">
              Run a query to see the response.
            </p>
          </div>
        </div>
      )}
    </TabsContent>
  );
}

/**
 * Response, History and Docs share this pane as tabs. All three stay mounted,
 * so switching back keeps where you were.
 */
export default function ResponsePane({
  tab,
  onTabChange,
  onOpenQuery,
}: ResponsePaneProps) {
  const { tabs, activeTabIndex, isFetching, fetchError, validationErrors } =
    useGraphiQL(
      pick(
        'tabs',
        'activeTabIndex',
        'isFetching',
        'fetchError',
        'validationErrors',
      ),
    );

  // Each query tab keeps its own response.
  const responseText = tabs[activeTabIndex]?.response;
  // A failed schema fetch is written to the editor, not to the tab's response.
  const isEmpty =
    !responseText &&
    !isFetching &&
    !fetchError &&
    validationErrors.length === 0;

  return (
    <Tabs
      value={tab}
      onValueChange={(value) => onTabChange(value as PlaygroundPanelTab)}
      className="flex h-full flex-col overflow-hidden rounded-lg border bg-muted"
    >
      {/* On narrow screens the tabs are in the bar above the panes, so this
          row only shows there for the status or Clear. */}

      <ResponseToolbar tab={tab} responseText={responseText} />
      <ResponsePanel isEmpty={isEmpty} />
      <TabsContent
        value="history"
        forceMount
        className={cn(
          PLAYGROUND_TAB_PANEL_CLASSES,
          'min-h-0 flex-1 overflow-y-auto p-4',
        )}
      >
        <QueryHistory onOpenQuery={onOpenQuery} />
      </TabsContent>
      <TabsContent
        value="docs"
        forceMount
        className={cn(
          PLAYGROUND_TAB_PANEL_CLASSES,
          'min-h-0 flex-1 overflow-y-auto',
        )}
      >
        <PlaygroundDocs onOpenQuery={onOpenQuery} />
      </TabsContent>
    </Tabs>
  );
}
