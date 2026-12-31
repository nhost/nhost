import type { ErrorResponse } from '@nhost/nhost-js/auth';
import type { FetchError } from '@nhost/nhost-js/fetch';
import { useRouter } from 'next/router';
import { useEffect, useState } from 'react';
import type { AuthorizationRequest } from '@/features/auth/OAuth2Consent/types/authorizationRequest';
import { useAuth } from '@/providers/Auth';
import { useNhostClient } from '@/providers/nhost';

/** Loads what the app asks for, once the user is signed in. */
export default function useAuthorizationRequest(requestId: string | null) {
  const router = useRouter();
  const nhost = useNhostClient();
  const { isAuthenticated, isLoading: isAuthLoading } = useAuth();
  const [authRequest, setAuthRequest] = useState<AuthorizationRequest | null>(
    null,
  );
  const [isFetching, setIsFetching] = useState(true);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!router.isReady || isAuthLoading || !isAuthenticated) {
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
  }, [nhost, requestId, router.isReady, isAuthLoading, isAuthenticated]);

  return { authRequest, isFetching, error };
}
