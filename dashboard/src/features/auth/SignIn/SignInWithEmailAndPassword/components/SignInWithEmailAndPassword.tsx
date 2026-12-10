import { useRef, useState } from 'react';
import useOnSignInWithEmailAndPasswordHandler from '@/features/auth/SignIn/SignInWithEmailAndPassword/hooks/useOnSignInWithEmailAndPasswordHandler';
import { saveLastSignInMethod } from '@/features/auth/SignIn/utils/lastSignInMethod';
import { isNotEmptyValue } from '@/lib/utils';
import { useNhostClient } from '@/providers/nhost';
import { getCaughtErrorMessage } from '@/utils/getCaughtErrorMessage';
import { showErrorToast } from '@/utils/toast';
import MfaSignInOtpForm from './MfaSignInOtpForm';
import SignInWithEmailAndPasswordForm from './SignInWithEmailAndPasswordForm';

function SignInWithEmailAndPassword() {
  const [needsMfaOtp, setNeedsMfaOtp] = useState(false);
  const mfaTicket = useRef<string | undefined>(undefined);
  const [isMfaLoading, setIsMfaLoading] = useState(false);
  const nhost = useNhostClient();

  function onNeedsMfa(ticket: string) {
    mfaTicket.current = ticket;
    setNeedsMfaOtp(true);
  }

  const { onSignInWithEmailAndPassword, isLoading, emailAndPasswordRef } =
    useOnSignInWithEmailAndPasswordHandler({ onNeedsMfa });

  async function requestNewMfaTicket() {
    if (isNotEmptyValue(emailAndPasswordRef.current)) {
      try {
        const { email, password } = emailAndPasswordRef.current;
        const response = await nhost.auth.signInEmailPassword({
          email,
          password,
        });
        if (isNotEmptyValue(response.body?.mfa?.ticket)) {
          mfaTicket.current = response.body.mfa.ticket;
        }
      } catch (error) {
        showErrorToast(
          getCaughtErrorMessage(
            error,
            'An error occurred while verifying TOTP. Please try again.',
          ),
        );
      }
    }
  }

  async function onHandleSendMfaOtp(otp: string) {
    try {
      setIsMfaLoading(true);
      await nhost.auth.verifySignInMfaTotp({
        ticket: mfaTicket.current!,
        otp,
      });
      saveLastSignInMethod('email');
    } finally {
      setIsMfaLoading(false);
    }
  }

  return needsMfaOtp ? (
    <MfaSignInOtpForm
      sendMfaOtp={onHandleSendMfaOtp}
      loading={isMfaLoading}
      requestNewMfaTicket={requestNewMfaTicket}
    />
  ) : (
    <SignInWithEmailAndPasswordForm
      onSubmit={onSignInWithEmailAndPassword}
      isLoading={isLoading}
    />
  );
}

export default SignInWithEmailAndPassword;
