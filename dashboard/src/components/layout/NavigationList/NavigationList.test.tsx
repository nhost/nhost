import { CogIcon, DatabaseIcon, HomeIcon, SparklesIcon } from 'lucide-react';
import { useRouter } from 'next/router';
import { vi } from 'vitest';
import {
  NavigationList,
  NavigationListContext,
} from '@/components/layout/NavigationList';
import { mockRouter } from '@/tests/mocks';
import {
  act,
  fireEvent,
  render,
  screen,
  TestUserEvent,
  within,
} from '@/tests/testUtils';

vi.mock('next/router', () => ({
  useRouter: vi.fn(),
}));

function setPath(asPath: string) {
  vi.mocked(useRouter).mockReturnValue({ ...mockRouter, asPath });
}

function renderNav() {
  return render(
    <NavigationList ariaLabel="Test navigation">
      <NavigationList.Section>
        <NavigationList.Item
          label="Overview"
          href="/overview"
          icon={<HomeIcon className="size-4" />}
          exact
        />
        <NavigationList.Item
          label="AI"
          href="/ai"
          icon={<SparklesIcon className="size-4" />}
        />
      </NavigationList.Section>
      <NavigationList.Section label="Build">
        <NavigationList.Item
          label="Database"
          href="/database"
          icon={<DatabaseIcon className="size-4" />}
          disabled
        />
      </NavigationList.Section>
      <NavigationList.Section>
        <NavigationList.Item
          label="Settings"
          href="/settings"
          icon={<CogIcon className="size-4" />}
        />
      </NavigationList.Section>
    </NavigationList>,
  );
}

beforeEach(() => {
  vi.mocked(mockRouter.prefetch).mockResolvedValue(undefined);
  setPath('/overview');
});

afterEach(() => {
  vi.clearAllMocks();
});

function renderItem(props: { activePath?: string; exact?: boolean } = {}) {
  return render(
    <NavigationList ariaLabel="Test navigation">
      <NavigationList.Section>
        <NavigationList.Item
          label="Destination"
          href="/database/browser/default"
          icon={<DatabaseIcon className="size-4" />}
          {...props}
        />
      </NavigationList.Section>
    </NavigationList>,
  );
}

function expectActive(active: boolean) {
  const link = screen.getByRole('link', { name: 'Destination' });
  if (active) {
    expect(link).toHaveAttribute('aria-current', 'page');
  } else {
    expect(link).not.toHaveAttribute('aria-current');
  }
}

describe('NavigationList.Item active state', () => {
  it.each([
    ['/database/browser/default', true],
    ['/database/browser/default/', true],
    ['/database/browser/default?tab=rows#top', true],
    ['/database/browser/default/public/tables/users', true],
    ['/database/browser/default-old', false],
    ['/database/schema/default', false],
  ])('matches its href and the pages below it on %s', (path, active) => {
    setPath(path);
    renderItem();

    expectActive(active);
  });

  it.each([
    ['/database/browser/default', true],
    ['/database/browser/default?tab=rows', true],
    ['/database/browser/default/public/tables/users', false],
  ])('matches only its href when exact on %s', (path, active) => {
    setPath(path);
    renderItem({ exact: true });

    expectActive(active);
  });

  it.each([
    ['/database', true],
    ['/database/schema/default', true],
    ['/database-old', false],
  ])('matches the path it owns on %s', (path, active) => {
    setPath(path);
    renderItem({ activePath: '/database' });

    expectActive(active);
  });
});

function renderTaggedItem(collapsed: boolean) {
  return render(
    <NavigationListContext.Provider value={{ collapsed }}>
      <NavigationList ariaLabel="Test navigation">
        <NavigationList.Section>
          <NavigationList.Item
            label="AI"
            href="/ai"
            icon={<SparklesIcon className="size-4" />}
            tag={
              <>
                <div aria-hidden="true">Pro</div>
                <span className="sr-only">{' (Pro feature)'}</span>
              </>
            }
          />
        </NavigationList.Section>
      </NavigationList>
    </NavigationListContext.Provider>,
  );
}

describe('NavigationList', () => {
  it('keeps the Pro badge visible inline when expanded', () => {
    renderTaggedItem(false);

    const link = screen.getByRole('link', { name: 'AI (Pro feature)' });
    const badge = within(link).getByText('Pro');
    expect(badge).toBeVisible();
    expect(badge.closest('.sr-only')).toBeNull();
    expect(screen.queryByRole('tooltip')).not.toBeInTheDocument();
  });

  it.each(['pointer', 'keyboard'])(
    'shows the collapsed badge in the tooltip on %s interaction without repeating the announcement',
    async (interaction) => {
      renderTaggedItem(true);
      const user = new TestUserEvent();

      const link = screen.getByRole('link', { name: 'AI (Pro feature)' });
      expect(
        within(link).getByText('Pro').closest('.sr-only'),
      ).toBeInTheDocument();
      expect(screen.queryByRole('tooltip')).not.toBeInTheDocument();

      if (interaction === 'pointer') {
        await user.pointer({ target: link });
      } else {
        await user.keyboard('[Tab]');
        expect(link).toHaveFocus();
      }

      expect(
        await screen.findByRole('tooltip', { name: 'AI' }),
      ).toBeInTheDocument();
      const tooltipBadge = screen.getByText('Pro', {
        selector: '[data-slot="tooltip-content"] *',
      });
      expect(tooltipBadge).toBeVisible();
      expect(tooltipBadge.closest('[aria-hidden="true"]')).toBeInTheDocument();
      expect(link).toHaveAccessibleName('AI (Pro feature)');
      expect(link).toHaveAccessibleDescription('AI');
    },
  );

  it('renders expanded sections, links, and active state', () => {
    renderNav();

    expect(
      screen.getByRole('navigation', { name: 'Test navigation' }),
    ).toBeInTheDocument();
    expect(screen.getByText('Build')).not.toHaveClass('sr-only');
    expect(screen.getByRole('link', { name: 'Overview' })).toHaveAttribute(
      'aria-current',
      'page',
    );
    expect(screen.getByRole('link', { name: 'AI' })).toHaveAttribute(
      'href',
      '/ai',
    );
    expect(screen.getByRole('link', { name: 'Settings' })).toHaveAttribute(
      'href',
      '/settings',
    );
  });

  it('renders disabled items without navigable links', () => {
    renderNav();

    expect(screen.queryByRole('link', { name: 'Database' })).toBeNull();
    expect(
      screen.getByText('Database').closest('[aria-disabled="true"]'),
    ).toBeInTheDocument();
  });

  it('shows the tooltip for a disabled item when collapsed', async () => {
    render(
      <NavigationListContext.Provider value={{ collapsed: true }}>
        <NavigationList ariaLabel="Test navigation">
          <NavigationList.Section>
            <NavigationList.Item
              label="Database"
              href="/database"
              icon={<DatabaseIcon className="size-4" />}
              disabled
            />
          </NavigationList.Section>
        </NavigationList>
      </NavigationListContext.Provider>,
    );

    const item = screen
      .getByText('Database')
      .closest('[aria-disabled="true"]') as HTMLElement;
    fireEvent.pointerMove(item);

    const tooltip = await screen.findByRole('tooltip');
    expect(within(tooltip).getByText('Database')).toBeInTheDocument();
  });

  it('keeps the same item elements when collapsing, so the transitions run', () => {
    function renderWithCollapsed(collapsed: boolean) {
      return (
        <NavigationListContext.Provider value={{ collapsed }}>
          <NavigationList ariaLabel="Test navigation">
            <NavigationList.Section>
              <NavigationList.Item
                label="Overview"
                href="/overview"
                icon={<HomeIcon className="size-4" />}
              />
            </NavigationList.Section>
          </NavigationList>
        </NavigationListContext.Provider>
      );
    }

    const { rerender } = render(renderWithCollapsed(false));
    const link = screen.getByRole('link', { name: 'Overview' });

    rerender(renderWithCollapsed(true));
    expect(screen.getByRole('link', { name: 'Overview' })).toBe(link);

    rerender(renderWithCollapsed(false));
    expect(screen.getByRole('link', { name: 'Overview' })).toBe(link);
  });

  it('does not show a tooltip for an item hovered before collapsing', async () => {
    function renderWithCollapsed(collapsed: boolean) {
      return (
        <NavigationListContext.Provider value={{ collapsed }}>
          <NavigationList ariaLabel="Test navigation">
            <NavigationList.Section>
              <NavigationList.Item
                label="Settings"
                href="/settings"
                icon={<CogIcon className="size-4" />}
              />
            </NavigationList.Section>
          </NavigationList>
        </NavigationListContext.Provider>
      );
    }

    const { rerender } = render(renderWithCollapsed(false));
    const link = screen.getByRole('link', { name: 'Settings' });
    fireEvent.pointerMove(link);
    // Let the tooltip's open timer fire, like a pointer passing over the item.
    await act(() => new Promise((resolve) => setTimeout(resolve, 10)));
    fireEvent.pointerLeave(link);

    rerender(renderWithCollapsed(true));

    expect(screen.queryByRole('tooltip')).not.toBeInTheDocument();
  });
});
