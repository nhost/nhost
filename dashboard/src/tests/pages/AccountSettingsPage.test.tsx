import { HttpResponse } from 'msw';
import { setupServer } from 'msw/node';
import { useRouter } from 'next/router';
import AccountSettingsPage from '@/pages/account';
import { mockMatchMediaValue, mockRouter } from '@/tests/mocks';
import { getOrganizations } from '@/tests/msw/mocks/graphql/getOrganizationQuery';
import nhostGraphQLLink from '@/tests/msw/mocks/graphql/nhostGraphQLLink';
import tokenQuery from '@/tests/msw/mocks/rest/tokenQuery';
import { queryClient, render, screen } from '@/tests/testUtils';

vi.mock('next/router', () => ({
  useRouter: vi.fn(),
}));

const originalMatchMedia = window.matchMedia;
const server = setupServer(
  tokenQuery,
  getOrganizations,
  nhostGraphQLLink.query('getAnnouncements', () =>
    HttpResponse.json({ data: { announcements: [] } }),
  ),
  nhostGraphQLLink.query('organizationMemberInvites', () =>
    HttpResponse.json({ data: { organizationMemberInvites: [] } }),
  ),
  nhostGraphQLLink.query('organizationNewRequests', () =>
    HttpResponse.json({ data: { organizationNewRequests: [] } }),
  ),
);

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));

beforeEach(() => {
  vi.stubEnv('NEXT_PUBLIC_NHOST_PLATFORM', 'true');
  vi.mocked(useRouter).mockReturnValue({
    ...mockRouter,
    pathname: '/account',
    route: '/account',
    asPath: '/account',
    query: {},
  });
});

afterEach(() => {
  queryClient.clear();
  server.resetHandlers();
  vi.unstubAllEnvs();
  window.matchMedia = originalMatchMedia;
});

afterAll(() => server.close());

function mockAccountTab(tab: string) {
  vi.mocked(useRouter).mockReturnValue({
    ...mockRouter,
    pathname: '/account',
    route: '/account',
    asPath: `/account?tab=${tab}`,
    query: { tab },
  });
}

describe('Account settings page layout', () => {
  it.each([
    ['desktop', true],
    ['mobile', false],
  ])(
    'hides the organization and project pickers on %s',
    async (_viewport, isDesktop) => {
      window.matchMedia = vi.fn().mockImplementation((query: string) => ({
        ...mockMatchMediaValue(query),
        matches: isDesktop,
      }));

      render(AccountSettingsPage.getLayout(<h1>Account content</h1>));

      expect(
        await screen.findByRole('heading', { name: 'Account content' }),
      ).toBeVisible();
      expect(screen.getByRole('link', { name: 'Dashboard' })).toHaveAttribute(
        'href',
        '/',
      );
      expect(
        screen.queryByRole('navigation', { name: 'Header navigation' }),
      ).not.toBeInTheDocument();
      expect(
        screen.queryByRole('button', {
          name: /switch organization or project/i,
        }),
      ).not.toBeInTheDocument();
    },
  );
});

describe('Account settings tabs', () => {
  it('clears a tab error after switching to another tab', async () => {
    window.matchMedia = vi.fn().mockImplementation(mockMatchMediaValue);
    server.use(
      nhostGraphQLLink.query('GetPersonalAccessTokens', () =>
        HttpResponse.json({ data: { personalAccessTokens: [] } }),
      ),
      nhostGraphQLLink.query('getAuthUserProviders', () =>
        HttpResponse.json({ data: { authUserProviders: [] } }),
      ),
      nhostGraphQLLink.query('securityKeys', () =>
        HttpResponse.json({ data: { authUserSecurityKeys: [] } }),
      ),
      nhostGraphQLLink.query('getActiveMfaType', () =>
        HttpResponse.json({ data: { user: { activeMfaType: '' } } }),
      ),
      nhostGraphQLLink.query('GetUserSessions', () =>
        HttpResponse.json({
          errors: [{ message: 'Sessions are unavailable' }],
        }),
      ),
    );
    mockAccountTab('sessions');

    const { rerender } = render(<AccountSettingsPage />);

    expect(
      await screen.findByText('Sessions are unavailable'),
    ).toBeInTheDocument();

    mockAccountTab('personal-access-tokens');
    rerender(<AccountSettingsPage />);

    expect(
      await screen.findByRole('button', {
        name: 'Create personal access token',
      }),
    ).toBeInTheDocument();
    expect(
      screen.queryByText('Sessions are unavailable'),
    ).not.toBeInTheDocument();
  });
});
