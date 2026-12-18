import type { ErrorResponse, OAuth2LoginResponse } from '@nhost/nhost-js/auth';
import type { FetchError } from '@nhost/nhost-js/fetch';
import Image from 'next/image';
import { useRouter } from 'next/router';
import { type ReactElement, useCallback, useEffect, useState } from 'react';
import { BaseLayout } from '@/components/layout/BaseLayout';
import { Container } from '@/components/layout/Container';
import { Badge } from '@/components/ui/v3/badge';
import { Button } from '@/components/ui/v3/button';
import { Spinner } from '@/components/ui/v3/spinner';
import { useAuthentication } from '@/providers/Authentication';
import { useNhostClient } from '@/providers/nhost';

type AuthorizationRequest = Omit<OAuth2LoginResponse, 'issuer'> & {
  // Older Auth releases do not return an issuer.
  issuer?: string;
};

function clientDisplayName(info: AuthorizationRequest): string {
  try {
    return new URL(info.redirectUri).hostname;
  } catch {
    return info.clientId;
  }
}

// biome-ignore lint/complexity/noExcessiveCognitiveComplexity: existing violation; split this function when you change it. Never add new suppressions for this rule.
// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function OAuth2AuthorizePage() {
  const router = useRouter();
  const nhost = useNhostClient();
  const {
    isAuthenticated,
    isLoading: isAuthenticationLoading,
    user,
  } = useAuthentication();

  const requestId =
    typeof router.query.request_id === 'string'
      ? router.query.request_id
      : null;

  const [authRequest, setAuthRequest] = useState<AuthorizationRequest | null>(
    null,
  );
  const [isFetching, setIsFetching] = useState(true);
  const [isAuthorizing, setIsAuthorizing] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (isAuthenticationLoading || !router.isReady) {
      return;
    }

    if (!isAuthenticated) {
      const consentPath = requestId
        ? `/oauth2/authorize?request_id=${encodeURIComponent(requestId)}`
        : '/oauth2/authorize';
      // Both are needed: the query param is used by GuestGuard for
      // email/password sign-in, while sessionStorage is used by AuthenticationProvider for
      // OAuth sign-in (where the redirect to the external provider loses the query param).
      sessionStorage.setItem('postSignInRedirect', consentPath);
      router.replace(`/signin?redirect=${encodeURIComponent(consentPath)}`);
    }
  }, [isAuthenticationLoading, isAuthenticated, router, requestId]);

  useEffect(() => {
    if (!router.isReady || isAuthenticationLoading || !isAuthenticated) {
      return;
    }

    if (!requestId) {
      setError(
        'Missing request_id parameter. This page should be accessed via an OAuth2 authorization flow.',
      );
      setIsFetching(false);
      return;
    }

    const fetchAuthRequest = async () => {
      try {
        const response = await nhost.auth.oauth2LoginGet({
          request_id: requestId,
        });
        setAuthRequest(response.body);
      } catch (err) {
        const fetchErr = err as FetchError<ErrorResponse>;
        setError(fetchErr.message || 'Failed to load authorization request.');
      } finally {
        setIsFetching(false);
      }
    };

    fetchAuthRequest();
  }, [
    nhost,
    requestId,
    router.isReady,
    isAuthenticationLoading,
    isAuthenticated,
  ]);

  const handleAuthorize = useCallback(async () => {
    if (!authRequest) {
      return;
    }

    setIsAuthorizing(true);
    setError(null);

    try {
      const consentResponse = await nhost.auth.oauth2LoginPost({
        requestId: authRequest.requestId,
      });
      window.location.href = consentResponse.body.redirectUri;
    } catch (err) {
      const fetchErr = err as FetchError<ErrorResponse>;
      setError(fetchErr.message || 'Authorization failed.');
      setIsAuthorizing(false);
    }
  }, [authRequest, nhost]);

  if (isAuthenticationLoading || !router.isReady || !isAuthenticated) {
    return (
      <div className="flex min-h-screen items-center justify-center">
        <Spinner size="small">
          <span className="text-muted-foreground text-sm">Loading...</span>
        </Spinner>
      </div>
    );
  }

  return (
    <div className="flex min-h-screen items-center justify-center bg-background">
      <Container
        rootClassName="bg-transparent"
        className="flex max-w-md flex-col items-center gap-8 bg-transparent py-12"
      >
        <div className="relative flex items-center justify-center">
          <div className="backface-hidden absolute right-0 left-0 z-0 mx-auto h-20 w-20 transform-gpu rounded-full bg-primary opacity-80 blur-3xl" />
          <Image
            src="/assets/logo.svg"
            width={119}
            height={40}
            alt="Nhost Logo"
          />
        </div>

        <div className="w-full rounded-md border p-6 lg:p-8">
          {isFetching ? (
            <div className="flex items-center justify-center py-8">
              <Spinner size="small">
                <span className="text-muted-foreground text-sm">
                  Loading authorization request...
                </span>
              </Spinner>
            </div>
          ) : error && !authRequest ? (
            <div className="grid gap-4">
              <h3 className="text-center font-semibold text-xl">Error</h3>
              <p className="text-center text-red-500">{error}</p>
            </div>
          ) : authRequest ? (
            <div className="grid gap-6">
              <div className="grid gap-2 text-center">
                <h3 className="font-semibold text-xl">Authorize Application</h3>
                <p className="text-muted-foreground">
                  The application with client ID{' '}
                  <strong>{authRequest.clientId}</strong> running on{' '}
                  <strong>{clientDisplayName(authRequest)}</strong> is
                  requesting access to your account.
                </p>
              </div>

              <div className="grid gap-3">
                <div>
                  <p className="font-medium text-muted-foreground text-sm">
                    Client ID
                  </p>
                  <p className="break-all text-sm">{authRequest.clientId}</p>
                </div>
                <div>
                  <p className="font-medium text-muted-foreground text-sm">
                    Redirect URI
                  </p>
                  <p className="break-all text-sm">{authRequest.redirectUri}</p>
                </div>
                <div>
                  <p className="font-medium text-muted-foreground text-sm">
                    Scopes
                  </p>
                  <div className="flex flex-wrap gap-2 pt-1">
                    {authRequest.scopes.map((scope) => (
                      <Badge key={scope} variant="secondary">
                        {scope}
                      </Badge>
                    ))}
                  </div>
                </div>
              </div>

              <p className="text-center text-amber-500 text-xs">
                If you didn&apos;t initiate this flow or don&apos;t recognize
                the client ID or the redirect URI, we recommend you click on
                Cancel.
              </p>

              {error && <p className="text-center text-red-500">{error}</p>}

              {user && (
                <p className="text-center text-muted-foreground text-sm">
                  Signed in as <strong>{user.email}</strong>
                </p>
              )}

              <div className="grid gap-2">
                <Button
                  disabled={isAuthorizing}
                  onClick={handleAuthorize}
                  className="w-full"
                >
                  {isAuthorizing ? 'Authorizing...' : 'Authorize'}
                </Button>
                <Button
                  variant="outline"
                  disabled={isAuthorizing}
                  onClick={() => {
                    const url = new URL(authRequest.redirectUri);
                    url.searchParams.set('error', 'access_denied');
                    url.searchParams.set(
                      'error_description',
                      'The user denied the authorization request.',
                    );
                    if (authRequest.state) {
                      url.searchParams.set('state', authRequest.state);
                    }
                    if (authRequest.issuer) {
                      url.searchParams.set('iss', authRequest.issuer);
                    }
                    window.location.href = url.toString();
                  }}
                  className="w-full"
                >
                  Cancel
                </Button>
              </div>
            </div>
          ) : null}
        </div>
      </Container>
    </div>
  );
}

OAuth2AuthorizePage.getLayout = function getLayout(page: ReactElement) {
  return (
    <BaseLayout title="Authorize Application">
      <div className="dark h-screen overflow-auto bg-background text-foreground">
        {page}
      </div>
    </BaseLayout>
  );
};
