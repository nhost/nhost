import { setupServer } from 'msw/node';
import { useRouter } from 'next/router';
import { vi } from 'vitest';
import AccountPage from '@/pages/account';
import OnboardingPage from '@/pages/onboarding';
import OnboardingProjectPage from '@/pages/onboarding/project';
import TicketsPage from '@/pages/support/tickets';
import { AuthenticationContext } from '@/providers/Authentication';
import { mockMatchMediaValue, mockRouter } from '@/tests/mocks';
import tokenQuery from '@/tests/msw/mocks/rest/tokenQuery';
import { queryClient, render, screen } from '@/tests/testUtils';

vi.mock('next/router', () => ({ useRouter: vi.fn() }));

const originalMatchMedia = window.matchMedia;
const server = setupServer(tokenQuery);
beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
afterEach(() => {
  vi.unstubAllEnvs();
  window.matchMedia = originalMatchMedia;
  vi.clearAllMocks();
  queryClient.clear();
});
afterAll(() => server.close());

it.each([
  ['/account', AccountPage],
  ['/onboarding', OnboardingPage],
  ['/onboarding/project', OnboardingProjectPage],
  ['/support/tickets', TicketsPage],
] as const)('protects %s while keeping the header visible', (route, Page) => {
  vi.stubEnv('NEXT_PUBLIC_NHOST_PLATFORM', 'true');
  window.matchMedia = vi.fn().mockImplementation(mockMatchMediaValue);
  vi.mocked(useRouter).mockReturnValue({
    ...mockRouter,
    route,
    pathname: route,
    asPath: route,
    query: {},
  });

  render(
    <AuthenticationContext.Provider
      value={{
        session: null,
        user: null,
        isAuthenticated: false,
        isLoading: false,
        isSigningOut: false,
        signout: vi.fn(),
        updateSession: vi.fn(),
        clearIsSigningOut: vi.fn(),
      }}
    >
      {Page.getLayout(<h1>Protected content</h1>)}
    </AuthenticationContext.Provider>,
  );

  expect(screen.getByRole('banner')).toBeVisible();
  expect(screen.queryByText('Protected content')).not.toBeInTheDocument();
  expect(mockRouter.push).toHaveBeenCalledWith('/signin');
});
