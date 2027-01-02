import Image from 'next/image';
import { useRouter } from 'next/router';
import { type ReactElement, useEffect } from 'react';
import { BaseLayout } from '@/components/layout/BaseLayout';
import { Container } from '@/components/layout/Container';
import { Spinner } from '@/components/ui/v3/spinner';
import { ConsentForm } from '@/features/auth/OAuth2Consent/components/ConsentForm';
import { useAuthorizationRequest } from '@/features/auth/OAuth2Consent/hooks/useAuthorizationRequest';
import { useAuth } from '@/providers/Auth';

export default function OAuth2AuthorizePage() {
  const router = useRouter();
  const { isAuthenticated, isLoading: isAuthLoading } = useAuth();

  const requestId =
    typeof router.query.request_id === 'string'
      ? router.query.request_id
      : null;

  const { authRequest, isFetching, error } = useAuthorizationRequest(requestId);

  useEffect(() => {
    if (isAuthLoading || !router.isReady) {
      return;
    }

    if (!isAuthenticated) {
      const consentPath = requestId
        ? `/oauth2/authorize?request_id=${encodeURIComponent(requestId)}`
        : '/oauth2/authorize';
      // Both are needed: the query param is used by GuestGuard for
      // email/password sign-in, while sessionStorage is used by AuthProvider for
      // OAuth sign-in (where the redirect to the external provider loses the query param).
      sessionStorage.setItem('postSignInRedirect', consentPath);
      router.replace(`/signin?redirect=${encodeURIComponent(consentPath)}`);
    }
  }, [isAuthLoading, isAuthenticated, router, requestId]);

  if (isAuthLoading || !router.isReady || !isAuthenticated) {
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
          ) : error ? (
            <div className="grid gap-4">
              <h3 className="text-center font-semibold text-xl">Error</h3>
              <p className="text-center text-red-500">{error}</p>
            </div>
          ) : authRequest ? (
            <ConsentForm authRequest={authRequest} />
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
