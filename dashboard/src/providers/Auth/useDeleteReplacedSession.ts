import type { StoredSession } from '@nhost/nhost-js/session';
import { useCallback } from 'react';
import { useDeleteUserSessionMutation } from '@/generated/graphql';

/**
 * Linking an account or confirming your identity gives this browser a new
 * session, and the auth service keeps the old one until it expires. Delete it
 * so the Sessions page doesn't list it as another browser. Best effort: a
 * failure only leaves the old session in the list.
 */
function useDeleteReplacedSession() {
  const [deleteSession] = useDeleteUserSessionMutation();

  return useCallback(
    (previous: StoredSession | null, current: StoredSession | null) => {
      if (
        !previous ||
        !current ||
        previous.user?.id !== current.user?.id ||
        previous.refreshTokenId === current.refreshTokenId
      ) {
        return;
      }

      deleteSession({ variables: { id: previous.refreshTokenId } }).catch(
        (error) => {
          console.error('Failed to delete the replaced session:', error);
        },
      );
    },
    [deleteSession],
  );
}

export default useDeleteReplacedSession;
