import { useState } from 'react';
import { appendPkceId, generateAndStorePKCE } from '@/lib/pkce';
import { useNhostClient } from '@/providers/nhost';
import { showErrorToast, showSuccessToast } from '@/utils/toast';

export default function useResendVerificationEmail() {
  const nhost = useNhostClient();
  const [loading, setLoading] = useState(false);

  const resendVerificationEmail = async (email: string) => {
    setLoading(true);

    try {
      const { challenge, id } = await generateAndStorePKCE();

      await nhost.auth.sendVerificationEmail({
        email,
        codeChallenge: challenge,
        options: {
          redirectTo: appendPkceId(window.location.origin, id),
        },
      });

      showSuccessToast(
        `A new email has been sent to ${email}. Please follow the link to verify your email address and to
      complete your registration.`,
      );
    } catch {
      showErrorToast(
        'An error occurred while sending the verification email. Please try again.',
      );
    } finally {
      setLoading(false);
    }
  };

  return { resendVerificationEmail, loading };
}
