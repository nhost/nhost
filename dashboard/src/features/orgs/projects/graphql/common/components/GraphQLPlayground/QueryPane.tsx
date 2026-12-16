import {
  HeaderEditor,
  pick,
  QueryEditor,
  Spinner,
  tryParseJSONC,
  useDragResize,
  useGraphiQL,
  useGraphiQLActions,
  useMonaco,
  VariableEditor,
} from '@graphiql/react';
import { getSelectedOperationName } from '@graphiql/toolkit';
import { ChevronDown, Copy, WandSparkles } from 'lucide-react';
import { useState } from 'react';
import { Button } from '@/components/ui/v3/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/v3/dropdown-menu';
import {
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
} from '@/components/ui/v3/tabs';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/v3/tooltip';
import {
  PLAYGROUND_ICON_BUTTON_CLASSES as ICON_BUTTON_CLASSES,
  PLAYGROUND_TAB_CLASSES,
  PLAYGROUND_TAB_PANEL_CLASSES,
} from '@/features/orgs/projects/graphql/common/constants/playground';
import {
  buildCurlSnippet,
  buildFetchSnippet,
  getHeaderEnvName,
} from '@/features/orgs/projects/graphql/common/utils/buildRequestSnippet';
import { composeRequestHeaders } from '@/features/orgs/projects/graphql/common/utils/composeRequestHeaders';
import { cn } from '@/lib/utils';
import { copy } from '@/utils/copy';
import { triggerToast } from '@/utils/toast';
import DividerGrip from './DividerGrip';
import RunButton from './RunButton';
import type { PlaygroundRequest } from './types';

// The query editor starts three times as tall as Variables and Headers.
const TOOLS_SIZE_RELATION = 3;
const TOOLS_STORAGE_KEY = 'secondaryEditorFlex';

type ToolsTab = 'variables' | 'headers';

interface QueryPaneHeaderProps {
  request: PlaygroundRequest;
  onRun: VoidFunction;
}

function QueryPaneHeader({ request, onRun }: QueryPaneHeaderProps) {
  const { copyQuery, prettifyEditors } = useGraphiQLActions();
  const {
    queryEditor,
    variableEditor,
    headerEditor,
    operationName,
    operations,
  } = useGraphiQL(
    pick(
      'queryEditor',
      'variableEditor',
      'headerEditor',
      'operationName',
      'operations',
    ),
  );

  async function copyQueryText() {
    await copyQuery();
    triggerToast('Query copied to clipboard');
  }

  // The request exactly as Run would send it. The Headers tab is read from its
  // editor, as Run does: the playground's copy of it lags behind edits and
  // keeps the last valid JSON.
  function copyRequest(
    build: typeof buildCurlSnippet,
    format: 'cURL' | 'fetch',
  ) {
    let variables: Record<string, unknown> = {};
    let headersTabOverrides: Record<string, unknown> = {};

    try {
      variables = tryParseJSONC(variableEditor?.getValue()) ?? {};
    } catch {
      triggerToast('Variables are not valid JSON');
      return;
    }

    try {
      headersTabOverrides = tryParseJSONC(headerEditor?.getValue()) ?? {};
    } catch {
      triggerToast('Headers are not valid JSON');
      return;
    }

    let headers: Record<string, string>;

    try {
      headers = composeRequestHeaders({
        adminSecret: request.adminSecret,
        selection: request.selection,
        headersTabOverrides,
      });
    } catch {
      triggerToast('Headers contain an invalid header name');
      return;
    }

    copy(
      build({
        endpoint: request.endpoint,
        headers,
        query: queryEditor?.getValue() ?? '',
        variables,
        // The operation Run would send: the one at the cursor.
        operationName: getSelectedOperationName(
          undefined,
          operationName,
          operations,
        ),
      }),
    );

    const envNames = Object.keys(headers)
      .map(getHeaderEnvName)
      .filter((envName) => envName !== null);

    triggerToast(
      envNames.length > 0
        ? `Copied as ${format}. Set ${envNames.join(', ')} to run it.`
        : `Copied as ${format}`,
    );
  }

  return (
    // Narrow screens use the bar above the panes instead: its Query tab and
    // Run. Prettify and the copy menu are wide-screen extras.
    <div className="hidden h-12 shrink-0 items-center justify-between border-b pr-2 pl-4 lg:flex">
      <span className="font-medium text-foreground text-sm">Query</span>
      <div className="flex items-center">
        <Tooltip>
          <TooltipTrigger asChild>
            <Button
              variant="subtle"
              size="icon"
              className={ICON_BUTTON_CLASSES}
              onClick={prettifyEditors}
              aria-label="Prettify query"
            >
              <WandSparkles className="h-4 w-4" />
            </Button>
          </TooltipTrigger>
          <TooltipContent side="top">Prettify</TooltipContent>
        </Tooltip>

        <Tooltip>
          <TooltipTrigger asChild>
            <Button
              variant="subtle"
              size="icon"
              className={ICON_BUTTON_CLASSES}
              onClick={copyQueryText}
              aria-label="Copy query"
            >
              <Copy className="h-4 w-4" />
            </Button>
          </TooltipTrigger>
          <TooltipContent side="top">Copy query</TooltipContent>
        </Tooltip>

        <DropdownMenu>
          <Tooltip>
            <TooltipTrigger asChild>
              <DropdownMenuTrigger asChild>
                <Button
                  variant="subtle"
                  size="icon"
                  className={cn(ICON_BUTTON_CLASSES, '-ml-2 w-6')}
                  aria-label="More copy options"
                >
                  <ChevronDown className="h-3.5 w-3.5" />
                </Button>
              </DropdownMenuTrigger>
            </TooltipTrigger>
            <TooltipContent side="top">More copy options</TooltipContent>
          </Tooltip>
          <DropdownMenuContent align="end">
            <DropdownMenuItem
              className="cursor-pointer"
              onSelect={copyQueryText}
            >
              Copy query
            </DropdownMenuItem>
            <DropdownMenuItem
              className="cursor-pointer"
              onSelect={() => copyRequest(buildCurlSnippet, 'cURL')}
            >
              Copy as cURL
            </DropdownMenuItem>
            <DropdownMenuItem
              className="cursor-pointer"
              onSelect={() => copyRequest(buildFetchSnippet, 'fetch')}
            >
              Copy as fetch
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>

        <RunButton className="ml-3" onRun={onRun} />
      </div>
    </div>
  );
}

interface QueryPaneProps {
  request: PlaygroundRequest;
  /** Called with the Headers tab's text on every edit. */
  onEditHeaders: (headers: string) => void;
  /** Called after a Ctrl+click on a field opened its docs. */
  onOpenDocs: () => void;
  /** Called when Run is pressed, before the run starts. */
  onRun: VoidFunction;
}

/** The query editor, with Variables and Headers under it. */
export default function QueryPane({
  request,
  onEditHeaders,
  onOpenDocs,
  onRun,
}: QueryPaneProps) {
  const hasMonaco = useMonaco((state) => Boolean(state.monaco));
  const [toolsTab, setToolsTab] = useState<ToolsTab>('variables');
  const storage = useGraphiQL((state) => state.storage);
  const tools = useDragResize({
    defaultSizeRelation: TOOLS_SIZE_RELATION,
    direction: 'vertical',
    sizeThresholdSecond: 60,
    storageKey: TOOLS_STORAGE_KEY,
  });

  // Dragging the bar to an edge hides a half and saves that. Picking a tab,
  // the open one too, brings both back at the default size and saves it, like
  // a double click on the bar, so a reload doesn't hide them again.
  function showTools() {
    if (tools.hiddenElement === null) {
      return;
    }

    storage.set(TOOLS_STORAGE_KEY, `${TOOLS_SIZE_RELATION}`);
    tools.setHiddenElement(null);
  }

  return (
    <div className="flex h-full flex-col overflow-hidden rounded-lg border">
      <QueryPaneHeader request={request} onRun={onRun} />

      <Tabs
        value={toolsTab}
        onValueChange={(value) => {
          setToolsTab(value as ToolsTab);
          showTools();
        }}
        className="flex min-h-0 flex-1 flex-col"
      >
        <section
          ref={tools.firstRef}
          aria-label="Query editor"
          className="min-h-0"
        >
          {hasMonaco ? (
            <QueryEditor onClickReference={onOpenDocs} />
          ) : (
            <Spinner />
          )}
        </section>

        {/* The bar is also the drag handle; its tabs stay plain clicks. */}
        <TabsList
          ref={tools.dragBarRef}
          variant="underline"
          className="playground-divider playground-divider-y flex h-10 shrink-0 cursor-row-resize items-stretch gap-6 border-t bg-muted/50 px-4"
        >
          <DividerGrip />
          <TabsTrigger
            variant="underline"
            value="variables"
            className={PLAYGROUND_TAB_CLASSES}
            onClick={showTools}
          >
            Variables
          </TabsTrigger>
          <TabsTrigger
            variant="underline"
            value="headers"
            className={PLAYGROUND_TAB_CLASSES}
            onClick={showTools}
          >
            Headers
          </TabsTrigger>
        </TabsList>

        <section
          ref={tools.secondRef}
          aria-label="Variables and headers"
          className="min-h-0 bg-muted/50"
        >
          <TabsContent
            value="variables"
            forceMount
            className={cn(PLAYGROUND_TAB_PANEL_CLASSES, 'h-full')}
          >
            <VariableEditor />
          </TabsContent>
          <TabsContent
            value="headers"
            forceMount
            className={cn(PLAYGROUND_TAB_PANEL_CLASSES, 'h-full')}
          >
            <HeaderEditor onEdit={onEditHeaders} />
          </TabsContent>
        </section>
      </Tabs>
    </div>
  );
}
