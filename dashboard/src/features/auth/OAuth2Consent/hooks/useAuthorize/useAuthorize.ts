import { ApolloError } from '@apollo/client';
import type { ErrorResponse } from '@nhost/nhost-js/auth';
import type { FetchError } from '@nhost/nhost-js/fetch';
import { useState } from 'react';
import type { AuthorizationRequest } from '@/features/auth/OAuth2Consent/types/authorizationRequest';
import {
  getMcpSession,
  type ProjectChoice,
} from '@/features/auth/OAuth2Consent/utils/projectChoice';
import { useSaveMcpSessionMutation } from '@/generated/graphql';
import { useNhostClient } from '@/providers/nhost';

function getErrorMessage(error: unknown) {
  if (error instanceof ApolloError) {
    return 'Your choice of projects could not be saved, so the app was not authorized. Reload the page and try again.';
  }

  return (
    (error as FetchError<ErrorResponse>).message || 'Authorization failed.'
  );
}

/** Approves the request and sends the user back to the app. */
export default function useAuthorize(authRequest: AuthorizationRequest) {
  const { requestId } = authRequest;
  const nhost = useNhostClient();
  const [saveMcpSession] = useSaveMcpSessionMutation();
  const [isAuthorizing, setIsAuthorizing] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function authorize(projectChoice: ProjectChoice | null) {
    setIsAuthorizing(true);
    setError(null);

    try {
      // Save it first, so that the app never has access without its limit.
      if (projectChoice) {
        // It fails if the request was already approved, for example in another
        // tab. Saving would then change the live connection.
        await nhost.auth.oauth2LoginGet({ request_id: requestId });
        await saveMcpSession({
          variables: {
            sessionID: requestId,
            session: getMcpSession(authRequest, projectChoice),
          },
        });
      }

      const { body } = await nhost.auth.oauth2LoginPost({ requestId });
      window.location.href = body.redirectUri;
    } catch (err) {
      setError(getErrorMessage(err));
      setIsAuthorizing(false);
    }
  }

  return { authorize, isAuthorizing, error };
}
