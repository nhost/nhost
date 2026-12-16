import type { ElevationMethod } from '@nhost/nhost-js/auth';
import type { PropsWithChildren } from 'react';
import { useCallback, useMemo, useRef, useState } from 'react';
import { ElevateSessionDialog } from '@/components/common/ElevateSessionDialog';
import { useHasuraClaims } from '@/hooks/useHasuraClaims';
import { useUserData } from '@/hooks/useUserData';
import useDeleteReplacedSession from '@/providers/Authentication/useDeleteReplacedSession';
import { useNhostClient } from '@/providers/nhost';
import { getCaughtErrorMessage } from '@/utils/getCaughtErrorMessage';
import { showErrorToast } from '@/utils/toast';
import { ElevationContext } from './ElevationContext';

function useElevationDialog() {
  const [methods, setMethods] = useState<ElevationMethod[]>([]);
  const [open, setOpen] = useState(false);
  const pendingRequest = useRef<((elevated: boolean) => void) | null>(null);

  const settle = useCallback((elevated: boolean) => {
    setOpen(false);

    const resolve = pendingRequest.current;
    pendingRequest.current = null;
    resolve?.(elevated);
  }, []);

  const prompt = useCallback((available: ElevationMethod[]) => {
    setMethods(available);
    setOpen(true);
    return new Promise<boolean>((resolve) => {
      // A double click can start a second request before the dialog opens;
      // only the latest one goes on, so the earlier one is cancelled.
      pendingRequest.current?.(false);
      pendingRequest.current = resolve;
    });
  }, []);
  return { open, methods, settle, prompt };
}

function useRequestElevation(
  prompt: (methods: ElevationMethod[]) => Promise<boolean>,
) {
  const nhost = useNhostClient();
  const user = useUserData();
  const claims = useHasuraClaims();
  const deleteReplacedSession = useDeleteReplacedSession();

  const isElevated = Boolean(
    user && claims?.['x-hasura-auth-elevated'] === user.id,
  );

  return useCallback(async () => {
    if (isElevated) {
      return true;
    }

    try {
      const { body } = await nhost.auth.getElevationMethods();

      if (!body.elevationRequired) {
        return true;
      }

      if (body.methods.length === 0) {
        showErrorToast(
          'Add a passkey or set up an authenticator app before performing this action.',
        );
        return false;
      }

      const previousSession = nhost.getUserSession();

      const elevated = await prompt(body.methods);
      if (elevated) {
        deleteReplacedSession(previousSession, nhost.getUserSession());
      }

      return elevated;
    } catch (error) {
      showErrorToast(
        getCaughtErrorMessage(
          error,
          'Could not verify your security settings.',
        ),
      );
      return false;
    }
  }, [isElevated, nhost, deleteReplacedSession, prompt]);
}

function ElevationProvider({ children }: PropsWithChildren) {
  const { open, methods, settle, prompt } = useElevationDialog();
  const requestElevation = useRequestElevation(prompt);
  const value = useMemo(() => ({ requestElevation }), [requestElevation]);

  return (
    <ElevationContext.Provider value={value}>
      {children}

      <ElevateSessionDialog
        open={open}
        methods={methods}
        onCancel={() => settle(false)}
        onElevated={() => settle(true)}
      />
    </ElevationContext.Provider>
  );
}

export default ElevationProvider;
