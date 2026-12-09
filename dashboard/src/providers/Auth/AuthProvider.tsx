import type { StoredSession } from '@nhost/nhost-js/session';
import { useRouter } from 'next/router';
import {
  type PropsWithChildren,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import { toast } from 'react-hot-toast';
import { saveLastSignInMethod } from '@/features/auth/SignIn/utils/lastSignInMethod';
import {
  clearGitHubToken,
  type GitHubProviderToken,
  saveGitHubToken,
} from '@/features/orgs/projects/git/common/utils';
import { useGetAuthUserProvidersLazyQuery } from '@/generated/graphql';
import { useRemoveQueryParamsFromUrl } from '@/hooks/useRemoveQueryParamsFromUrl';
import { consumePKCEVerifier } from '@/lib/pkce';
import { analytics } from '@/lib/segment';
import { isEmptyValue, isNotEmptyValue } from '@/lib/utils';
import useDeleteReplacedSession from '@/providers/Auth/useDeleteReplacedSession';
import { useNhostClient } from '@/providers/nhost/';
import { getToastStyleProps } from '@/utils/constants/settings';
import { AuthContext, type AuthContextType } from './AuthContext';

const removableParams = [
  'code',
  'error',
  'errorDescription',
  'pkceId',
  'signinProvider',
  'state',
  'provider_state',
];

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
function AuthProvider({ children }: PropsWithChildren) {
  const nhost = useNhostClient();
  const [getAuthUserProviders] = useGetAuthUserProvidersLazyQuery();
  const deleteReplacedSession = useDeleteReplacedSession();
  const { query, isReady: isRouterReady, push } = useRouter();
  const {
    code,
    error,
    errorDescription,
    pkceId,
    signinProvider,
    state,
    provider_state: providerState,
  } = query;
  const [session, setSession] = useState<StoredSession | null>(null);
  const [isLoading, setIsLoading] = useState(true);
  const [isSigningOut, setIsSigningOut] = useState(false);
  const previousUserId = useRef<string | null>(null);
  const removeQueryParamsFromUrl = useRemoveQueryParamsFromUrl();

  useEffect(() => {
    const userId = session?.user?.id ?? null;

    if (previousUserId.current !== null && userId === null) {
      analytics.reset();
    }

    previousUserId.current = userId;
  }, [session?.user?.id]);

  // biome-ignore lint/correctness/useExhaustiveDependencies: The onChange method does not change
  useEffect(() => {
    const unsubscribe = nhost.sessionStorage.onChange(setSession);
    function storageEventListener(event: StorageEvent) {
      if (event.key === 'nhostSession') {
        const newSession = event.newValue
          ? (JSON.parse(event.newValue) as StoredSession)
          : null;
        setSession(newSession);
      }
    }
    window.addEventListener('storage', storageEventListener);
    return () => {
      unsubscribe();
      window.removeEventListener('storage', storageEventListener);
    };
  }, []);

  // biome-ignore lint/correctness/useExhaustiveDependencies: Only need to run on mount
  // biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
  useEffect(() => {
    // biome-ignore lint/complexity/noExcessiveCognitiveComplexity: existing violation; split this function when you change it. Never add new suppressions for this rule.
    // biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
    async function initializeSession() {
      if (!isRouterReady) {
        return;
      }
      setIsLoading(true);
      setIsSigningOut(false);
      if (code && typeof code === 'string') {
        const codeVerifier =
          typeof pkceId === 'string' ? consumePKCEVerifier(pkceId) : null;
        if (!codeVerifier) {
          toast.error(
            'No PKCE verifier found. The sign-in must be initiated from the same browser.',
            getToastStyleProps(),
          );
          removeQueryParamsFromUrl(...removableParams);
          await push('/signin');
          setIsLoading(false);
          return;
        }

        try {
          // Connecting GitHub from account or project settings runs the same
          // exchange, but only ever while already signed in.
          const previousSession = nhost.getUserSession();
          const isSignIn = !previousSession;

          await nhost.auth.tokenExchange({
            code,
            codeVerifier,
          });
          const exchangedSession = nhost.getUserSession();
          setSession(exchangedSession);
          removeQueryParamsFromUrl(...removableParams);
          deleteReplacedSession(previousSession, exchangedSession);

          if (exchangedSession && signinProvider === 'github') {
            if (isSignIn) {
              saveLastSignInMethod('github');
            }
            try {
              const providerTokensResponse =
                await nhost.auth.getProviderTokens('github');
              if (isEmptyValue(providerTokensResponse.body)) {
                throw new Error('Empty provider tokens response');
              }
              const { data } = await getAuthUserProviders();
              const githubProvider = data?.authUserProviders?.find(
                (provider) => provider.providerId === 'github',
              );
              const newGitHubToken: GitHubProviderToken =
                providerTokensResponse.body;
              if (
                isNotEmptyValue(githubProvider) &&
                isNotEmptyValue(githubProvider?.id)
              ) {
                newGitHubToken.authUserProviderId = githubProvider.id;
              }
              saveGitHubToken(newGitHubToken);
            } catch (err) {
              console.error('Failed to fetch provider tokens:', err);
              toast.error(
                'Signed in, but we could not retrieve your GitHub credentials. Please try signing in with GitHub again.',
                getToastStyleProps(),
              );
            }
          }

          const postSignInRedirect =
            sessionStorage.getItem('postSignInRedirect');
          if (postSignInRedirect?.startsWith('/')) {
            sessionStorage.removeItem('postSignInRedirect');
            await push(postSignInRedirect);
          }
        } catch (err) {
          console.error('Token exchange failed:', err);
          toast.error(
            'Authentication failed. Please try again.',
            getToastStyleProps(),
          );
          removeQueryParamsFromUrl(...removableParams);
          await push('/signin');
          setIsLoading(false);
          return;
        }
      } else {
        const currentSession = nhost.getUserSession();
        setSession(currentSession);
      }

      if (
        state &&
        typeof state === 'string' &&
        state.startsWith('signin-refresh:')
      ) {
        const [, orgSlug, projectSubdomain] = state.split(':');
        removeQueryParamsFromUrl(...removableParams);

        await push(
          `/orgs/${orgSlug}/projects/${projectSubdomain}/deployments/settings?github-modal`,
        );
      }

      if (typeof error === 'string') {
        switch (error) {
          case 'unverified-user': {
            removeQueryParamsFromUrl(...removableParams);
            await push('/email/verify');
            break;
          }

          /*
           * If the state isn't handled by Hasura auth, it returns `invalid-state`.
           * However, we check the provider_state search param to see if it has this format:
           * `install-github-app:<org-slug>:<project-subdomain>`.
           * If it has this format, that means that we connected to GitHub in `/deployments/settings`,
           * thus we need to show the connect GitHub modal again.
           * Otherwise, we fall through to default error handling.
           */

          // biome-ignore lint/suspicious/noFallthroughSwitchClause: intentional
          case 'invalid-state': {
            if (
              isNotEmptyValue(providerState) &&
              typeof providerState === 'string' &&
              providerState.startsWith('install-github-app:')
            ) {
              const [, orgSlug, projectSubdomain] = providerState.split(':');
              removeQueryParamsFromUrl(...removableParams);
              await push(
                `/orgs/${orgSlug}/projects/${projectSubdomain}/deployments/settings?github-modal`,
              );
              break;
            }
            // Fall through to default error handling if state search param is invalid
          }
          default: {
            const description =
              typeof errorDescription === 'string'
                ? errorDescription
                : 'An error occurred during the sign-in process. Please try again.';
            toast.error(description, getToastStyleProps());
            removeQueryParamsFromUrl(...removableParams);
            await push('/signin');
          }
        }
      }

      setIsLoading(false);
    }
    initializeSession();
  }, [isRouterReady]);

  const value: AuthContextType = useMemo(
    () => ({
      user: session?.user || null,
      session,
      isAuthenticated: !!session,
      isLoading,
      isSigningOut,
      signout: async () => {
        setSession(null);
        setIsSigningOut(true);
        nhost.auth.signOut({
          refreshToken: session!.refreshToken,
        });
        clearGitHubToken();

        await push('/signin');
      },
      updateSession(newSession) {
        setSession(newSession);
      },
      clearIsSigningOut() {
        setIsSigningOut(false);
      },
    }),
    [session, isLoading, isSigningOut, nhost.auth.signOut, push],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export default AuthProvider;
