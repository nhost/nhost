const MIN_WORKSPACE = 720;
const NAVIGATION = 200;
const ICONS = 72;

interface LayoutOptions {
  viewport: number;
  width: number;
  hasNavigation: boolean;
  sidebarWidth: number;
  overlay: boolean;
  maximized: boolean;
}

export function getChatLayout({
  viewport,
  width,
  hasNavigation,
  sidebarWidth,
  overlay,
  maximized,
}: LayoutOptions) {
  const mobile = viewport < 768;
  const fullScreen = mobile || maximized;
  const available = viewport - MIN_WORKSPACE;
  const minimumNav = hasNavigation ? ICONS : 0;
  const canDock = !fullScreen && available >= width + minimumNav;
  const docked = canDock && !overlay;
  const compactNavigation =
    docked && hasNavigation && available < width + NAVIGATION + sidebarWidth;
  const compactSidebar =
    docked && available < width + minimumNav + sidebarWidth;
  return {
    mobile,
    fullScreen,
    canDock,
    docked,
    compactNavigation,
    compactSidebar,
    maxSidebarWidth: docked ? available - minimumNav - width : undefined,
    maxWidth: docked ? available - minimumNav : viewport,
  };
}
