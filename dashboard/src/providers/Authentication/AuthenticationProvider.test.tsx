/// <reference types="vitest/globals" />

import {
  ApolloClient,
  ApolloProvider,
  createHttpLink,
  InMemoryCache,
} from '@apollo/client';
import { createServerClient } from '@nhost/nhost-js';
import type { ProviderSession } from '@nhost/nhost-js/auth';
import { HttpResponse, type HttpResponseResolver, http } from 'msw';
import { setupServer } from 'msw/node';
import type { NextRouter } from 'next/router';
import type React from 'react';
import { useContext } from 'react';
import { Toaster, toast } from 'react-hot-toast';
import { getGitHubCallbackRedirect } from '@/features/orgs/projects/git/common/utils/getGitHubCallbackRedirect';
import { NhostProvider } from '@/providers/nhost';
import { mockMatchMediaValue, mockRouter, mockSession } from '@/tests/mocks';
import nhostGraphQLLink from '@/tests/msw/mocks/graphql/nhostGraphQLLink';
import {
  act,
  Providers,
  render,
  renderHook,
  screen,
  TestUserEvent,
  waitFor,
} from '@/tests/testUtils';
import { DummySessionStorage } from '@/utils/nhost';
import { AuthenticationContext } from './AuthenticationContext';
import AuthenticationProvider from './AuthenticationProvider';
import * as githubTokens from './githubTokens';
import { useAuthentication } from './useAuthentication';

Object.defineProperty(window, 'matchMedia', {
  writable: true,
  value: vi.fn().mockImplementation(mockMatchMediaValue),
});

const mocks = vi.hoisted(() => ({
  useRouter: vi.fn(),
}));

vi.mock('next/router', () => ({
  useRouter: mocks.useRouter,
  // The default export is used by useRemoveQueryParamsFromUrl.
  default: { push: vi.fn(), query: {}, pathname: '/' },
}));

const authUrl = 'https://local.auth.local.nhost.run/v1';

const server = setupServer(
  http.post(`${authUrl}/token/exchange`, () =>
    HttpResponse.json({ session: mockSession }),
  ),
  http.post(
    `${authUrl}/signout`,
    () => new HttpResponse(null, { status: 204 }),
  ),
);

beforeAll(() => server.listen());
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

const providerTokensErrorMessage =
  'Signed in, but we could not retrieve your GitHub credentials. Please try signing in with GitHub again.';

// Create a component that consumes the AuthenticationContext to trigger and test state changes
function ContextConsumer() {
  const ctx = useContext(AuthenticationContext);

  return (
    <div>
      <span data-testid="is-authenticated">
        {ctx?.isAuthenticated ? 'true' : 'false'}
      </span>
      <span data-testid="is-loading">{ctx?.isLoading ? 'true' : 'false'}</span>
      <span data-testid="is-signing-out">
        {ctx?.isSigningOut ? 'true' : 'false'}
      </span>
      <button
        type="button"
        onClick={() => ctx?.signout()}
        data-testid="signout-btn"
      >
        Sign Out
      </button>
      <button
        type="button"
        onClick={() => ctx?.updateSession(mockSession)}
        data-testid="update-btn"
      >
        Update Session
      </button>
    </div>
  );
}

describe('AuthenticationProvider', () => {
  beforeEach(() => {
    vi.clearAllMocks();

    mocks.useRouter.mockReturnValue(mockRouter);

    vi.spyOn(githubTokens, 'clearGitHubToken');
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  describe('Initialization Error Handling', () => {
    it('redirects to /email/verify when error is unverified-user', async () => {
      mocks.useRouter.mockReturnValue({
        ...mockRouter,
        query: { error: 'unverified-user' },
      });

      render(<div>Child</div>);

      await waitFor(() => {
        expect(mockRouter.push).toHaveBeenCalledWith('/email/verify');
      });
    });

    it('redirects to github-modal when error is invalid-state and provider_state matches install-github-app', async () => {
      const query = {
        error: 'invalid-state',
        provider_state: 'install-github-app:my-org:my-proj',
      };

      mocks.useRouter.mockReturnValue({ ...mockRouter, query });

      render(<div>Child</div>);

      await waitFor(() => {
        expect(mockRouter.push).toHaveBeenCalledWith(
          '/orgs/my-org/projects/my-proj/deployments/settings?github-modal',
        );
      });
    });

    it('shows toast and redirects to /signin for generic invalid-state fallback', async () => {
      const query = {
        error: 'invalid-state',
        provider_state: 'some-other-state',
      };

      mocks.useRouter.mockReturnValue({ ...mockRouter, query });

      render(<div>Child</div>);

      expect(
        await screen.findByText(
          'An error occurred during the sign-in process. Please try again.',
        ),
      ).toBeInTheDocument();
      expect(mockRouter.push).toHaveBeenCalledWith('/signin');
    });

    it('shows toast with errorDescription and redirects to /signin for unknown errors', async () => {
      const query = {
        error: 'server_error',
        errorDescription: 'Custom error message from server',
      };

      mocks.useRouter.mockReturnValue({ ...mockRouter, query });

      render(<div>Child</div>);

      expect(
        await screen.findByText('Custom error message from server'),
      ).toBeInTheDocument();
      expect(mockRouter.push).toHaveBeenCalledWith('/signin');
    });
  });

  describe('GitHub provider tokens', () => {
    const baseQuery = {
      code: 'auth-code',
      pkceId: 'pkce-1',
      signinProvider: 'github',
    };

    const renderGithubCallback = (
      query: NextRouter['query'],
      providerTokens: HttpResponseResolver,
      { alreadySignedIn = false }: { alreadySignedIn?: boolean } = {},
    ) => {
      localStorage.setItem('nhost_pkce_verifier:pkce-1', 'verifier');
      mocks.useRouter.mockReturnValue({ ...mockRouter, query });
      server.use(
        http.get(
          `${authUrl}/signin/provider/github/callback/tokens`,
          providerTokens,
        ),
      );

      const storage = new DummySessionStorage();
      if (alreadySignedIn) {
        storage.set(mockSession);
      }

      const nhost = createServerClient({
        subdomain: 'local',
        region: 'local',
        storage,
      });

      const apolloClient = new ApolloClient({
        cache: new InMemoryCache(),
        link: createHttpLink({
          uri: 'https://local.graphql.local.nhost.run/v1',
        }),
        defaultOptions: {
          query: { fetchPolicy: 'no-cache' },
          watchQuery: { fetchPolicy: 'no-cache' },
        },
      });

      function GitHubCallbackWrapper({
        children,
      }: {
        children: React.ReactNode;
      }) {
        return (
          <NhostProvider nhost={nhost}>
            <ApolloProvider client={apolloClient}>
              <AuthenticationProvider
                getCallbackRedirect={getGitHubCallbackRedirect}
              >
                <Toaster />
                {children}
              </AuthenticationProvider>
            </ApolloProvider>
          </NhostProvider>
        );
      }

      return render(<ContextConsumer />, { wrapper: GitHubCallbackWrapper });
    };

    beforeEach(() => {
      toast.remove();
      localStorage.clear();
      sessionStorage.clear();
      vi.spyOn(console, 'error').mockImplementation(() => {});
    });

    afterEach(() => {
      toast.remove();
      localStorage.clear();
      sessionStorage.clear();
    });

    it('shows an error without blocking sign-in when provider tokens fail', async () => {
      renderGithubCallback(baseQuery, () =>
        HttpResponse.json({ message: 'boom' }, { status: 500 }),
      );

      expect(
        await screen.findByText(providerTokensErrorMessage),
      ).toBeInTheDocument();
      await waitFor(() => {
        expect(screen.getByTestId('is-authenticated').textContent).toBe('true');
        expect(screen.getByTestId('is-loading').textContent).toBe('false');
      });
      expect(mockRouter.push).not.toHaveBeenCalledWith('/signin');
      expect(githubTokens.getGitHubToken()).toBeNull();
    });

    it('keeps the signin-refresh redirect when provider tokens fail', async () => {
      renderGithubCallback(
        { ...baseQuery, state: 'signin-refresh:my-org:my-proj' },
        () => HttpResponse.json({ message: 'boom' }, { status: 500 }),
      );

      expect(
        await screen.findByText(providerTokensErrorMessage),
      ).toBeInTheDocument();
      await waitFor(() => {
        expect(mockRouter.push).toHaveBeenCalledWith(
          '/orgs/my-org/projects/my-proj/deployments/settings?github-modal',
        );
      });
      expect(mockRouter.push).not.toHaveBeenCalledWith('/signin');
    });

    it('saves valid provider tokens without showing an error', async () => {
      const providerTokens: ProviderSession = {
        accessToken: 'gh',
        refreshToken: 'r',
        expiresIn: 3599,
        expiresAt: '2099-01-01T00:00:00.000Z',
      };
      server.use(
        nhostGraphQLLink.query('getAuthUserProviders', () =>
          HttpResponse.json({
            data: {
              authUserProviders: [
                { id: 'auth-user-provider-1', providerId: 'github' },
              ],
            },
          }),
        ),
      );

      renderGithubCallback(baseQuery, () => HttpResponse.json(providerTokens));

      await waitFor(() => {
        expect(githubTokens.getGitHubToken()).toEqual({
          ...providerTokens,
          authUserProviderId: 'auth-user-provider-1',
        });
        expect(screen.getByTestId('is-loading').textContent).toBe('false');
      });
      expect(screen.queryByText(providerTokensErrorMessage)).toBeNull();
    });

    it('records github as the last sign-in method when there was no session', async () => {
      renderGithubCallback(baseQuery, () => HttpResponse.json({}));

      await waitFor(() => {
        expect(screen.getByTestId('is-loading').textContent).toBe('false');
      });
      expect(localStorage.getItem('nhost_last_signin_method')).toBe('github');
    });

    it('deletes the replaced session when github is only being connected', async () => {
      const deletedSessionIds: unknown[] = [];
      server.use(
        http.post(`${authUrl}/token/exchange`, () =>
          HttpResponse.json({
            session: {
              ...mockSession,
              refreshTokenId: '5f1c2d3e-4b5a-4c6d-8e7f-901a2b3c4d5e',
            },
          }),
        ),
        nhostGraphQLLink.mutation('DeleteUserSession', ({ variables }) => {
          deletedSessionIds.push(variables.id);
          return HttpResponse.json({
            data: { deleteAuthRefreshToken: { id: variables.id } },
          });
        }),
      );

      renderGithubCallback(baseQuery, () => HttpResponse.json({}), {
        alreadySignedIn: true,
      });

      await waitFor(() => {
        expect(deletedSessionIds).toEqual([mockSession.refreshTokenId]);
      });
    });

    it('deletes no session when signing in with github', async () => {
      let deleteRequests = 0;
      server.use(
        nhostGraphQLLink.mutation('DeleteUserSession', () => {
          deleteRequests += 1;
          return HttpResponse.json({ data: { deleteAuthRefreshToken: null } });
        }),
      );

      renderGithubCallback(baseQuery, () => HttpResponse.json({}));

      await waitFor(() => {
        expect(screen.getByTestId('is-loading').textContent).toBe('false');
      });
      expect(deleteRequests).toBe(0);
    });

    it('leaves the last sign-in method untouched when github is only being connected', async () => {
      renderGithubCallback(baseQuery, () => HttpResponse.json({}), {
        alreadySignedIn: true,
      });

      await waitFor(() => {
        expect(screen.getByTestId('is-loading').textContent).toBe('false');
      });
      expect(localStorage.getItem('nhost_last_signin_method')).toBeNull();
    });

    it.each([
      ['empty object', () => HttpResponse.json({})],
      ['no content', () => new HttpResponse(null, { status: 204 })],
    ])(
      'shows an error and skips saving for a %s response body',
      async (_bodyType, providerTokens) => {
        renderGithubCallback(baseQuery, providerTokens);

        expect(
          await screen.findByText(providerTokensErrorMessage),
        ).toBeInTheDocument();
        await waitFor(() => {
          expect(screen.getByTestId('is-loading').textContent).toBe('false');
        });
        expect(githubTokens.getGitHubToken()).toBeNull();
      },
    );
  });

  describe('Re-render Edge Cases', () => {
    it('ignores query param changes after initial mount due to intentional dependency array', async () => {
      const { rerender } = render(<ContextConsumer />);

      // Wait for the initial mount effect to finish before changing the query.
      await waitFor(() => {
        expect(screen.getByTestId('is-authenticated').textContent).toBe('true');
      });

      // Simulate a route change that adds an error query param.
      mocks.useRouter.mockReturnValue({
        ...mockRouter,
        query: { error: 'unverified-user' },
      });

      rerender(<ContextConsumer />);

      expect(mockRouter.push).not.toHaveBeenCalled();
    });
  });

  describe('AuthenticationContext Methods', () => {
    it.each([
      { outcome: 'completes', redirected: true },
      { outcome: 'is cancelled', redirected: false },
    ])('ends sign-out when the redirect $outcome', async ({ redirected }) => {
      const user = new TestUserEvent();
      const navigation = Promise.withResolvers<boolean>();
      vi.mocked(mockRouter.push).mockReturnValueOnce(navigation.promise);
      render(<ContextConsumer />);

      await waitFor(() => {
        expect(screen.getByTestId('is-authenticated')).toHaveTextContent(
          'true',
        );
      });

      await user.click(screen.getByRole('button', { name: 'Sign Out' }));

      expect(screen.getByTestId('is-authenticated')).toHaveTextContent('false');
      expect(screen.getByTestId('is-signing-out')).toHaveTextContent('true');
      expect(githubTokens.clearGitHubToken).toHaveBeenCalled();
      expect(mockRouter.push).toHaveBeenCalledWith('/signin');

      navigation.resolve(redirected);
      await waitFor(() => {
        expect(screen.getByTestId('is-signing-out')).toHaveTextContent('false');
      });
      expect(screen.getByTestId('is-authenticated')).toHaveTextContent('false');
    });

    it('ends sign-out even if the redirect rejects', async () => {
      const error = new Error('Navigation failed');
      vi.mocked(mockRouter.push).mockRejectedValueOnce(error);
      const { result } = renderHook(useAuthentication, { wrapper: Providers });
      await waitFor(() => expect(result.current.isAuthenticated).toBe(true));

      await act(async () => {
        await expect(result.current.signout()).rejects.toBe(error);
      });

      expect(result.current.isSigningOut).toBe(false);
      expect(result.current.isAuthenticated).toBe(false);
    });

    it('updateSession correctly updates the context session', async () => {
      // Create wrapper with no session initially
      function EmptySessionWrapper({
        children,
      }: {
        children: React.ReactNode;
      }) {
        const nhost = createServerClient({
          subdomain: 'local',
          region: 'local',
          storage: new DummySessionStorage(),
        });

        return (
          <NhostProvider nhost={nhost}>
            <AuthenticationProvider>{children}</AuthenticationProvider>
          </NhostProvider>
        );
      }

      render(
        <EmptySessionWrapper>
          <ContextConsumer />
        </EmptySessionWrapper>,
      );

      await waitFor(() => {
        expect(screen.getByTestId('is-authenticated').textContent).toBe(
          'false',
        );
      });

      screen.getByTestId('update-btn').click();

      await waitFor(() => {
        expect(screen.getByTestId('is-authenticated').textContent).toBe('true');
      });
    });
  });

  describe('Storage Event Listener', () => {
    it('listens to storage events for nhostSession and updates session', async () => {
      function EmptySessionWrapper({
        children,
      }: {
        children: React.ReactNode;
      }) {
        const nhost = createServerClient({
          subdomain: 'local',
          region: 'local',
          storage: new DummySessionStorage(),
        });

        return (
          <NhostProvider nhost={nhost}>
            <AuthenticationProvider>{children}</AuthenticationProvider>
          </NhostProvider>
        );
      }

      render(
        <EmptySessionWrapper>
          <ContextConsumer />
        </EmptySessionWrapper>,
      );

      await waitFor(() => {
        expect(screen.getByTestId('is-authenticated').textContent).toBe(
          'false',
        );
      });

      // Dispatch a manual storage event
      const storageEvent = new StorageEvent('storage', {
        key: 'nhostSession',
        newValue: JSON.stringify(mockSession),
      });
      window.dispatchEvent(storageEvent);

      await waitFor(() => {
        expect(screen.getByTestId('is-authenticated').textContent).toBe('true');
      });

      // Dispatch empty storage event to clear session
      const emptyStorageEvent = new StorageEvent('storage', {
        key: 'nhostSession',
        newValue: null,
      });
      window.dispatchEvent(emptyStorageEvent);

      await waitFor(() => {
        expect(screen.getByTestId('is-authenticated').textContent).toBe(
          'false',
        );
      });
    });
  });
});
