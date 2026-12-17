import type { ErrorResponse } from '@nhost/nhost-js/auth';
import { FetchError } from '@nhost/nhost-js/fetch';
import { useRouter } from 'next/router';
import { useRef, useState } from 'react';
import { saveLastSignInMethod } from '@/features/auth/SignIn/utils/lastSignInMethod';
import { appendPkceId, generateAndStorePKCE } from '@/lib/pkce';
import { isNotEmptyValue } from '@/lib/utils';
import { useNhostClient } from '@/providers/nhost';
import { getCaughtErrorMessage } from '@/utils/getCaughtErrorMessage';
import { showErrorToast } from '@/utils/toast';
import type { SignInWithEmailAndPasswordFormValues } from './useSignInWithEmailAndPasswordForm';

interface Props {
  onNeedsMfa: (mfaTicket: string) => void;
}

type EmailAndPasswordRef = {
  email: string;
  password: string;
} | null;

function useOnSignInWithEmailAndPasswordHandler({ onNeedsMfa }: Props) {
  const [isLoading, setIsloading] = useState(false);
  const nhost = useNhostClient();
  const router = useRouter();
  const emailAndPasswordRef = useRef<EmailAndPasswordRef>(null);

  async function onSignInWithEmailAndPassword({
    email,
    password,
  }: SignInWithEmailAndPasswordFormValues) {
    try {
      setIsloading(true);
      const response = await nhost.auth.signInEmailPassword({
        email,
        password,
      });

      emailAndPasswordRef.current = {
        email,
        password,
      };
      if (response.body.mfa) {
        onNeedsMfa(response.body.mfa.ticket);
      } else {
        saveLastSignInMethod('email');
      }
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
          const { challenge, id } = await generateAndStorePKCE();
          await nhost.auth.sendVerificationEmail({
            email,
            codeChallenge: challenge,
            options: {
              redirectTo: appendPkceId(window.location.origin, id),
            },
          });
          router.push(`/email/verify?email=${encodeURIComponent(email)}`);
          return;
        }
        errorMessage = body.message;
      }
      showErrorToast(errorMessage);
    } finally {
      setIsloading(false);
    }
  }

  return { onSignInWithEmailAndPassword, isLoading, emailAndPasswordRef };
}

export default useOnSignInWithEmailAndPasswordHandler;
