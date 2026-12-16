import { useRouter } from 'next/router';
import { type PropsWithChildren, useEffect } from 'react';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import { useCurrentOrg } from '@/features/orgs/projects/hooks/useCurrentOrg';
import { isEmptyValue } from '@/lib/utils';
import { useAuthentication } from '@/providers/Authentication';

function OrganizationGuard({ children }: PropsWithChildren) {
  const { org, loading, error } = useCurrentOrg();
  const router = useRouter();
  const isPlatform = useIsPlatform();
  const { isAuthenticated, isLoading, isSigningOut } = useAuthentication();

  const isUserLoggedIn = isAuthenticated && !isLoading && !isSigningOut;

  const orgNotFound = isPlatform && isEmptyValue(org) && !loading;

  // biome-ignore lint/correctness/useExhaustiveDependencies: push does not change
  useEffect(() => {
    if (error) {
      return;
    }

    if (isUserLoggedIn && orgNotFound) {
      router.push('/404');
    }
  }, [orgNotFound, isUserLoggedIn, error]);

  if (error) {
    throw error;
  }

  return (isUserLoggedIn && orgNotFound) || loading ? null : children;
}

export default OrganizationGuard;
