import { useRouter } from 'next/router';
import { type PropsWithChildren, useEffect } from 'react';
import { useAuthentication } from './useAuthentication';

export default function AuthenticationGuard({ children }: PropsWithChildren) {
  const router = useRouter();
  const { isAuthenticated, isLoading, isSigningOut } = useAuthentication();

  useEffect(() => {
    if (!isLoading && !isSigningOut && !isAuthenticated) {
      router.push('/signin');
    }
  }, [isAuthenticated, isLoading, isSigningOut, router]);

  if (isLoading || isSigningOut || !isAuthenticated) {
    return null;
  }

  return children;
}
