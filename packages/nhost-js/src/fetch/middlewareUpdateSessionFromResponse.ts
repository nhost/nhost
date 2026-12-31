/**
 * Session response middleware for the Nhost SDK.
 *
 * This module provides middleware functionality to automatically extract
 * and persist session information from authentication responses, ensuring
 * that new sessions are properly stored after sign-in operations.
 */

import type { Session, SessionPayload, SignOutRequest } from '../auth';
import type { SessionStorage } from '../session/storage';
import type { ChainFunction } from './fetch';

function signOutSessionId(
  storage: SessionStorage,
  body: RequestInit['body'],
): string | undefined {
  try {
    const session = storage.get();
    if (typeof body === 'string') {
      const request: SignOutRequest = JSON.parse(body);
      if (
        !request.all &&
        request.refreshToken !== undefined &&
        request.refreshToken !== session?.refreshToken
      ) {
        return undefined;
      }
    }
    return session?.refreshTokenId;
  } catch {
    // If the target cannot be identified, leave storage alone.
    return undefined;
  }
}

/**
 * Creates a fetch middleware that automatically extracts and stores session data from API responses.
 *
 * This middleware:
 * 1. Monitors responses from authentication-related endpoints
 * 2. Extracts session information when present
 * 3. Stores the session in the provided storage implementation
 * 4. Removes the targeted session on sign-out, even if the request fails
 *
 * This ensures that session data is always up-to-date in storage after operations
 * that create or invalidate sessions.
 *
 * @param storage - Storage implementation for persisting session data
 * @param authBaseURL - Auth base URL to distinguish sign-out from other services' routes
 * @returns A middleware function that can be used in the fetch chain
 */
export const updateSessionFromResponseMiddleware = (
  storage: SessionStorage,
  authBaseURL?: string,
): ChainFunction => {
  /**
   * Helper function to extract session data from various response formats
   *
   * @param body - Response data to extract session from
   * @returns Session object if found, null otherwise
   */
  const sessionExtractor = (
    body: Session | SessionPayload | string,
  ): Session | null => {
    if (typeof body === 'string') {
      return null;
    }

    if ('session' in body) {
      // SessionPayload
      return body.session || null;
    }

    if ('accessToken' in body && 'refreshToken' in body && 'user' in body) {
      // Session
      return body;
    }

    return null;
  };

  return (next: (url: string, options?: RequestInit) => Promise<Response>) =>
    async (url: string, options?: RequestInit) => {
      if (
        options?.method === 'POST' &&
        (authBaseURL === undefined
          ? url.endsWith('/signout')
          : url === `${authBaseURL}/signout`)
      ) {
        // Refresh rotates the token but retains its ID. A new sign-in gets a new ID.
        const sessionId = signOutSessionId(storage, options.body);
        try {
          return await next(url, options);
        } finally {
          try {
            if (sessionId && storage.get()?.refreshTokenId === sessionId) {
              storage.remove();
            }
          } catch {
            console.warn('Could not clear the local session on sign-out');
          }
        }
      }

      // A late rotation must not restore a signed-out or replaced session.
      const rotating = url.endsWith('/token');
      const originalToken = rotating ? storage.get()?.refreshToken : undefined;
      const response = await next(url, options);

      try {
        // A successful password change revokes every refresh token for the
        // user on the server (including the caller's), so the locally stored
        // session is no longer valid. Clear it so the user is treated as
        // signed out on the client too.
        if (url.endsWith('/user/password') && response.ok) {
          storage.remove();
          return response;
        }

        // Check if this is an auth-related endpoint that might return session data.
        // The `/elevate/` endpoints (`/elevate/totp`, `/elevate/webauthn/verify`,
        // `/elevate/otp/email/verify` and `/elevate/otp/sms/verify`) return a new
        // session carrying the elevated claim; persisting it is what lets a following
        // sensitive call (e.g. changing the password) be sent with the elevated token.
        // `/elevate/webauthn` only returns a challenge and `/elevate/otp/email` and
        // `/elevate/otp/sms` only an OK, so the extractor below finds no session for
        // them and nothing is stored.
        if (
          rotating ||
          url.includes('/token/exchange') ||
          url.includes('/signin/') ||
          url.includes('/signup/') ||
          url.includes('/elevate/')
        ) {
          // Clone the response to avoid consuming it
          const clonedResponse = response.clone();

          // Parse the JSON data
          const body = (await clonedResponse.json().catch(() => null)) as
            | Session
            | SessionPayload;

          if (body) {
            // Extract session data from response using provided extractor
            const session = sessionExtractor(body);

            // If session data is found, store it
            if (
              session?.accessToken &&
              session.refreshToken &&
              (!rotating || storage.get()?.refreshToken === originalToken)
            ) {
              storage.set(session);
            }
          }
        }
      } catch (error) {
        console.warn('Error in session response middleware:', error);
      }

      // Return the original response
      return response;
    };
};
