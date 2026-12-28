import { getChatLayout } from './getChatLayout';

const options = {
  viewport: 1280,
  width: 384,
  hasNavigation: true,
  sidebarWidth: 240,
  overlay: false,
  maximized: false,
};

it.each([
  [1680, true, false, false],
  [1440, true, true, false],
  [1280, true, true, true],
  [1136, true, true, true],
  [1135, false, false, false],
])(
  'preserves working space at %i px',
  (viewport, docked, compactNavigation, compactSidebar) => {
    expect(getChatLayout({ ...options, viewport })).toMatchObject({
      docked,
      compactNavigation,
      compactSidebar,
    });
  },
);

it.each([
  [1440, 540],
  [1280, 488],
  [1136, 344],
  [1135, 540],
])('fits a 540 px chat to a %i px window', (viewport, width) => {
  expect(getChatLayout({ ...options, viewport, width: 540 }).width).toBe(width);
});

it('accounts for the chosen widths and pages without sidebars', () => {
  expect(
    getChatLayout({ ...options, viewport: 1440, sidebarWidth: 300 })
      .compactSidebar,
  ).toBe(true);
  expect(
    getChatLayout({ ...options, viewport: 1440, width: 420 }).compactSidebar,
  ).toBe(true);
  expect(
    getChatLayout({ ...options, viewport: 1320, sidebarWidth: 0 })
      .compactNavigation,
  ).toBe(false);
  expect(
    getChatLayout({
      ...options,
      viewport: 1120,
      sidebarWidth: 0,
      hasNavigation: false,
    }).docked,
  ).toBe(true);
});

it('leaves navigation alone in overlay and full screen modes', () => {
  for (const override of [
    { overlay: true },
    { maximized: true },
    { viewport: 390 },
  ]) {
    expect(getChatLayout({ ...options, ...override })).toMatchObject({
      docked: false,
      compactNavigation: false,
      compactSidebar: false,
    });
  }
  expect(getChatLayout({ ...options, viewport: 390 }).fullScreen).toBe(true);
});
