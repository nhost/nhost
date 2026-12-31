import { useEffect, useState, useSyncExternalStore } from 'react';
import { useAutoHide } from '@/features/ask-ai/hooks/useAutoHide';
import {
  getChatLayout,
  MIN_CHAT_WIDTH,
} from '@/features/ask-ai/utils/getChatLayout';
import { usePanelWidth } from '@/hooks/usePanelWidth';
import { useSSRLocalStorage } from '@/hooks/useSSRLocalStorage';

function subscribe(onResize: VoidFunction) {
  window.addEventListener('resize', onResize);
  return () => window.removeEventListener('resize', onResize);
}

const getWidth = () => window.innerWidth;
const closedWidth = () => 0;

export default function useChatLayout(
  open: boolean,
  maximized: boolean,
  hasNavigation: boolean,
) {
  const viewport = useSyncExternalStore(
    subscribe,
    open ? getWidth : closedWidth,
    closedWidth,
  );
  const [sidebarWidth, setSidebarWidth] = useState(0);
  const [overlay, setOverlay] = useSSRLocalStorage('ask-ai-overlay', false);
  const [expanded, setExpanded] = useState(false);
  useEffect(() => {
    if (!open) {
      setExpanded(false);
    }
  }, [open]);
  const panel = usePanelWidth({
    storageKey: 'ask-ai-width',
    min: MIN_CHAT_WIDTH,
    max: 540,
    defaultWidth: 384,
  });
  const options = {
    viewport,
    width: panel.width,
    hasNavigation,
    sidebarWidth,
    overlay,
    maximized,
  };
  const preferred = getChatLayout(options);
  // Expanding compact navigation floats chat only while both can't fit.
  const navigationExpanded = expanded && preferred.compactNavigation;
  const layout = navigationExpanded
    ? getChatLayout({ ...options, overlay: true })
    : preferred;
  const autoHide = useAutoHide(!layout.docked && !layout.fullScreen);

  function toggleDock() {
    setExpanded(false);
    setOverlay(layout.docked);
  }

  return {
    workspace: {
      compactNavigation: layout.compactNavigation,
      compactSidebar: layout.compactSidebar,
      maxSidebarWidth: layout.maxSidebarWidth,
      setSidebarWidth,
      navigationExpanded,
      setNavigationExpanded: setExpanded,
    },
    controls: {
      autoHide,
      panel: {
        ...panel,
        width: layout.width,
        max: Math.min(panel.max, layout.maxWidth),
      },
      mobile: layout.mobile,
      docked: layout.docked,
      maximized: open && layout.fullScreen,
      onToggleDock: layout.canDock ? toggleDock : undefined,
    },
  };
}
