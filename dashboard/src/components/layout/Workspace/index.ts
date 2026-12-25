import { createContext } from 'react';

// Only sidebars with a compact alternative register their preferred width.
// Keep these overrides separate from the user's saved navigation state.
interface Workspace {
  compactNavigation: boolean;
  compactSidebar: boolean;
  maxSidebarWidth?: number;
  setSidebarWidth?: (width: number) => void;
  expandNavigation?: VoidFunction;
}

export const WorkspaceContext = createContext<Workspace>({
  compactNavigation: false,
  compactSidebar: false,
});
