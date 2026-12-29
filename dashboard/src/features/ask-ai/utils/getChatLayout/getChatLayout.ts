const MIN_WORKSPACE = 720;
const NAVIGATION = 200;
const ICONS = 72;
export const MIN_CHAT_WIDTH = 344;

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
  width: preferredWidth,
  hasNavigation,
  sidebarWidth,
  overlay,
  maximized,
}: LayoutOptions) {
  const mobile = viewport < 768;
  const fullScreen = mobile || maximized;
  const available = viewport - MIN_WORKSPACE;
  const minimumNav = hasNavigation ? ICONS : 0;
  const room = available - minimumNav;
  const canDock = !fullScreen && room >= MIN_CHAT_WIDTH;
  const docked = canDock && !overlay;
  const width = docked ? Math.min(preferredWidth, room) : preferredWidth;
  const compactNavigation =
    docked && hasNavigation && available < width + NAVIGATION + sidebarWidth;
  const compactSidebar = docked && room < width + sidebarWidth;
  return {
    mobile,
    fullScreen,
    canDock,
    docked,
    width,
    compactNavigation,
    compactSidebar,
    maxSidebarWidth: docked ? room - width : undefined,
    maxWidth: docked ? room : viewport,
  };
}
