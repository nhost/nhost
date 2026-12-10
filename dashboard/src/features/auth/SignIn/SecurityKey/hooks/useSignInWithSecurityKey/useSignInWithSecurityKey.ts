import type { ErrorResponse } from '@nhost/nhost-js/auth';
import { FetchError } from '@nhost/nhost-js/fetch';
import { startAuthentication } from '@simplewebauthn/browser';
import { useState } from 'react';
import { saveLastSignInMethod } from '@/features/auth/SignIn/utils/lastSignInMethod';
import { isNotEmptyValue } from '@/lib/utils';
import { useNhostClient } from '@/providers/nhost';
import { getCaughtErrorMessage } from '@/utils/getCaughtErrorMessage';
import { showErrorToast } from '@/utils/toast';

interface Props {
  onNeedsEmailVerification: () => void;
}

function useSignInWithSecurityKey({ onNeedsEmailVerification }: Props) {
  const nhost = useNhostClient();
  const [disabled, setDisabled] = useState(false);

  async function signInWithSecurityKey() {
    try {
      setDisabled(true);
      const signInWebauthnResponse = await nhost.auth.signInWebauthn();
      const { body: options } = signInWebauthnResponse;
      const credential = await startAuthentication(options);
      await nhost.auth.verifySignInWebauthn({
        credential,
      });
      saveLastSignInMethod('security-key');
    } catch (error) {
      let errorMessage = getCaughtErrorMessage(
        error,
        'An error occurred while signing in. Please try again.',
      );
      const body =
        error instanceof FetchError
          ? (error as FetchError<ErrorResponse>).body
          : undefined;

      if (isNotEmptyValue(body)) {
        if (body.error === 'unverified-user') {
          onNeedsEmailVerification();
          return;
        }
        errorMessage = body.message;
      }
      showErrorToast(errorMessage);
    } finally {
      setDisabled(false);
    }
  }

  return { disabled, signInWithSecurityKey };
}

export default useSignInWithSecurityKey;
