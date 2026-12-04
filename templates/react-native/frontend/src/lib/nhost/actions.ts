import type { ActionResult } from '@/lib/nhost/errors';
import { nhost } from './client';

// The SDK clears the stored session on any answer from `/signout`, error
// statuses included, and only then reads the body, so it can throw for an
// answer it already acted on: a `FetchError` for a JSON error, a parse error
// for a proxy's page. Whether a session is left says which case this was.
export async function signOut(): Promise<
  ActionResult & { stillSignedIn?: boolean }
> {
  try {
    // Before `/signout` the SDK refreshes an access token close to expiry,
    // which rotates the refresh token after the body below was built. The
    // old one then deletes nothing and the session lives on in auth.
    await nhost.refreshSession();
    const session = nhost.getUserSession();

    if (!session) {
      return {};
    }

    await nhost.auth.signOut({ refreshToken: session.refreshToken });
  } catch (err) {
    console.error('Error signing out:', err);

    if (nhost.getUserSession()) {
      return {
        error: 'Could not reach the server. You are still signed in.',
        stillSignedIn: true,
      };
    }

    return {
      error:
        'You are signed out on this device, but the sign-out request failed.',
    };
  }

  return {};
}
