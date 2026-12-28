import { tabsListVariants, tabsTriggerVariants } from '@/components/ui/v3/tabs';
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/v3/toggle-group';
import { cn } from '@/lib/utils';
import RunButton from './RunButton';
import type { PlaygroundPanelTab } from './types';

// Looks like the underlined tabs of wide screens, but picks a pane rather than
// a tab panel, so it's a radio group: arrow keys move between its buttons.
const PANE_BUTTON_CLASSES = cn(
  tabsTriggerVariants({ variant: 'underline' }),
  'h-full min-w-0 rounded-none hover:bg-transparent data-[state=on]:border-primary data-[state=on]:bg-transparent data-[state=on]:text-primary',
);

interface MobilePlaygroundBarProps {
  showQuery: boolean;
  tab: PlaygroundPanelTab;
  onShowQuery: () => void;
  onShowPanel: (tab: PlaygroundPanelTab) => void;
}

/**
 * Narrow screens only: one pane at a time, so Query joins Response, History
 * and Docs as a choice, with Run always in reach at the end.
 */
export default function MobilePlaygroundBar({
  showQuery,
  tab,
  onShowQuery,
  onShowPanel,
}: MobilePlaygroundBarProps) {
  function showPane(pane: string) {
    // Pressing the shown pane again unselects it, which changes nothing here.
    if (!pane) {
      return;
    }

    if (pane === 'query') {
      onShowQuery();
      return;
    }

    onShowPanel(pane as PlaygroundPanelTab);
  }

  // No History count here: a phone screen has no room for it.
  return (
    <div className="flex h-12 shrink-0 items-stretch justify-between gap-3 border-b px-4 lg:hidden">
      <ToggleGroup
        type="single"
        value={showQuery ? 'query' : tab}
        onValueChange={showPane}
        aria-label="Pane"
        className={cn(
          tabsListVariants({ variant: 'underline' }),
          'h-full min-w-0 items-stretch gap-5',
        )}
      >
        <ToggleGroupItem value="query" className={PANE_BUTTON_CLASSES}>
          Query
        </ToggleGroupItem>
        <ToggleGroupItem value="response" className={PANE_BUTTON_CLASSES}>
          Response
        </ToggleGroupItem>
        <ToggleGroupItem value="history" className={PANE_BUTTON_CLASSES}>
          History
        </ToggleGroupItem>
        <ToggleGroupItem value="docs" className={PANE_BUTTON_CLASSES}>
          Docs
        </ToggleGroupItem>
      </ToggleGroup>

      <RunButton
        className="self-center"
        onRun={() => onShowPanel('response')}
      />
    </div>
  );
}
