import {
  pick,
  tryParseJSONC,
  useGraphiQL,
  useGraphiQLActions,
} from '@graphiql/react';
import { getSelectedOperationName } from '@graphiql/toolkit';
import { ChevronDown, Copy, WandSparkles } from 'lucide-react';
import { Button } from '@/components/ui/v3/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/v3/dropdown-menu';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/v3/tooltip';
import { PLAYGROUND_ICON_BUTTON_CLASSES as ICON_BUTTON_CLASSES } from '@/features/orgs/projects/graphql/common/constants/playground';
import {
  buildCurlSnippet,
  buildFetchSnippet,
  getHeaderEnvName,
} from '@/features/orgs/projects/graphql/common/utils/buildRequestSnippet';
import { composeRequestHeaders } from '@/features/orgs/projects/graphql/common/utils/composeRequestHeaders';
import { cn } from '@/lib/utils';
import { copy } from '@/utils/copy';
import { triggerToast } from '@/utils/toast';
import RunButton from './RunButton';
import type { PlaygroundRequest } from './types';

interface QueryPaneHeaderProps {
  request: PlaygroundRequest;
  onRun: VoidFunction;
}

function readRequestOptions(
  variablesText: string | undefined,
  headersText: string | undefined,
  request: PlaygroundRequest,
) {
  let variables: Record<string, unknown> = {};
  let headersTabOverrides: Record<string, unknown> = {};

  try {
    variables = tryParseJSONC(variablesText) ?? {};
  } catch {
    triggerToast('Variables are not valid JSON');
    return;
  }

  try {
    headersTabOverrides = tryParseJSONC(headersText) ?? {};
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

  return { headers, variables };
}

function notifyCopied(headers: Record<string, string>, format: string) {
  const envNames = Object.keys(headers)
    .map(getHeaderEnvName)
    .filter((envName) => envName !== null);

  triggerToast(
    envNames.length > 0
      ? `Copied as ${format}. Set ${envNames.join(', ')} to run it.`
      : `Copied as ${format}`,
  );
}

function useCopyRequest(request: PlaygroundRequest) {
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

  // The request exactly as Run would send it. The Headers tab is read from its
  // editor, as Run does: the playground's copy of it lags behind edits and
  // keeps the last valid JSON.
  return function copyRequest(
    build: typeof buildCurlSnippet,
    format: 'cURL' | 'fetch',
  ) {
    const options = readRequestOptions(
      variableEditor?.getValue(),
      headerEditor?.getValue(),
      request,
    );
    if (!options) {
      return;
    }
    const { headers, variables } = options;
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

    notifyCopied(headers, format);
  };
}

interface CopyMenuProps {
  request: PlaygroundRequest;
  copyQueryText: () => void;
}

function CopyMenu({ request, copyQueryText }: CopyMenuProps) {
  const copyRequest = useCopyRequest(request);
  return (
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
        <DropdownMenuItem className="cursor-pointer" onSelect={copyQueryText}>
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
  );
}

export default function QueryPaneHeader({
  request,
  onRun,
}: QueryPaneHeaderProps) {
  const { copyQuery, prettifyEditors } = useGraphiQLActions();

  async function copyQueryText() {
    await copyQuery();
    triggerToast('Query copied to clipboard');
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

        <CopyMenu request={request} copyQueryText={copyQueryText} />
        <RunButton className="ml-3" onRun={onRun} />
      </div>
    </div>
  );
}
