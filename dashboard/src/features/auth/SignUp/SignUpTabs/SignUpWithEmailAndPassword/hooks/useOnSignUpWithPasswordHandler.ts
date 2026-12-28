import type { SignUpOptions } from '@nhost/nhost-js/auth';
import { useRouter } from 'next/router';
import { isTurnstileEnabled } from '@/features/auth/utils/turnstile';
import { appendPkceId, generateAndStorePKCE } from '@/lib/pkce';
import { getAnonId } from '@/lib/segment';
import { isEmptyValue } from '@/lib/utils';
import { useNhostClient } from '@/providers/nhost';
import { getCaughtErrorMessage } from '@/utils/getCaughtErrorMessage';
import { showErrorToast } from '@/utils/toast';
import type { SignUpWithEmailAndPasswordFormValues } from './useSignUpWithEmailAndPasswordForm';

function useOnSignUpWithPasswordHandler() {
  const nhost = useNhostClient();
  const router = useRouter();

  async function onSignUpWithPassword({
    email,
    password,
    displayName,
    turnstileToken,
  }: SignUpWithEmailAndPasswordFormValues) {
    try {
      const { challenge, id } = await generateAndStorePKCE();

      const options: SignUpOptions = {
        displayName,
        redirectTo: appendPkceId(window.location.origin, id),
      };

      const anonId = await getAnonId();
      if (anonId) {
        options.metadata = { anonId };
      }

      const response = await nhost.auth.signUpEmailPassword(
        {
          email,
          password,
          codeChallenge: challenge,
          options,
        },
        {
          headers: isTurnstileEnabled()
            ? { 'x-cf-turnstile-response': turnstileToken }
            : {},
        },
      );

      if (response.status === 200 && isEmptyValue(response.body)) {
        router.push(`/email/verify?email=${encodeURIComponent(email)}`);
      }
    } catch (error) {
      showErrorToast(
        getCaughtErrorMessage(
          error,
          'An error occurred while signing up. Please try again.',
        ),
      );
    }
  }

  return onSignUpWithPassword;
}

export default useOnSignUpWithPasswordHandler;
