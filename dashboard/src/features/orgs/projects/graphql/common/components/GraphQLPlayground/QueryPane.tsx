import {
  HeaderEditor,
  QueryEditor,
  Spinner,
  useDragResize,
  useGraphiQL,
  useMonaco,
  VariableEditor,
} from '@graphiql/react';
import { useState } from 'react';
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
import DividerGrip from './DividerGrip';
import QueryPaneHeader from './QueryPaneHeader';
import type { PlaygroundRequest } from './types';

// The query editor starts three times as tall as Variables and Headers.
const TOOLS_SIZE_RELATION = 3;
const TOOLS_STORAGE_KEY = 'secondaryEditorFlex';

type ToolsTab = 'variables' | 'headers';

interface QueryPaneProps {
  request: PlaygroundRequest;
  /** Called with the Headers tab's text on every edit. */
  onEditHeaders: (headers: string) => void;
  /** Called after a Ctrl+click on a field opened its docs. */
  onOpenDocs: () => void;
  /** Called when Run is pressed, before the run starts. */
  onRun: VoidFunction;
}

function useQueryTools() {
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

  return { tools, showTools };
}

interface QueryToolsProps extends Pick<QueryPaneProps, 'onEditHeaders'> {
  tools: ReturnType<typeof useDragResize>;
  showTools: () => void;
}

function QueryTools({ tools, showTools, onEditHeaders }: QueryToolsProps) {
  return (
    <>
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
    </>
  );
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

  const { tools, showTools } = useQueryTools();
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

        <QueryTools
          tools={tools}
          showTools={showTools}
          onEditHeaders={onEditHeaders}
        />
      </Tabs>
    </div>
  );
}
