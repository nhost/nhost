/**
 * Auth token refresh middleware for the Nhost SDK.
 *
 * This module provides middleware functionality to automatically refresh
 * authentication tokens before they expire, ensuring seamless API access
 * without requiring manual token refresh by the application.
 */

import type { Client, SignOutRequest } from '../auth';
import { refreshSession } from '../session/refreshSession';
import type { SessionStorage } from '../session/storage';
import type { ChainFunction, FetchFunction } from './fetch';

/**
 * Creates a fetch middleware that automatically refreshes authentication tokens.
 *
 * This middleware:
 * 1. Checks if the current token is about to expire
 * 2. If so, uses the refresh token to obtain a new access token
 *
 * The middleware handles token refresh transparently, so the application
 * doesn't need to manually refresh tokens.
 *
 * @param auth - Auth API client for token refresh operations
 * @param storage - Storage implementation for persisting session data
 * @param options - Configuration options for token refresh behavior
 * @param options.marginSeconds - Number of seconds before token expiration to trigger a refresh, default is 60 seconds
 * @returns A middleware function that can be used in the fetch chain
 */
export const sessionRefreshMiddleware = (
  auth: Client,
  storage: SessionStorage,
  options?: {
    marginSeconds?: number;
  },
): ChainFunction => {
  const { marginSeconds = 60 } = options || {};

  // Create and return the chain function
  return (next: FetchFunction): FetchFunction =>
    async (url: string, options: RequestInit = {}): Promise<Response> => {
      // Skip token handling for certain requests
      if (shouldSkipTokenHandling(url, options, `${auth.baseURL}/token`)) {
        return next(url, options);
      }

      const signingOut =
        options.method === 'POST' && url === `${auth.baseURL}/signout`;
      if (signingOut && typeof options.body === 'string') {
        const request: SignOutRequest = JSON.parse(options.body);
        // Single-session sign-out revokes the token in the request body.
        // Rotating it first would leave the new credential active on the server.
        if (!request.all && request.refreshToken) {
          return next(url, options);
        }
      }
      const target = signingOut ? storage.get()?.refreshTokenId : undefined;
      try {
        await refreshSession(auth, storage, marginSeconds);
      } catch {
        // do nothing, we still want to call the next function
      }
      if (signingOut && target !== storage.get()?.refreshTokenId) {
        throw new Error('Session changed before sign-out');
      }
      return next(url, options);
    };
};

/**
 * Determines if token handling should be skipped for this request
 *
 * @param url - Request URL
 * @param options - Request options
 * @param refreshTokenUrl - URL the auth client uses to refresh the session
 * @returns True if token handling should be skipped, false otherwise
 */
function shouldSkipTokenHandling(
  url: string,
  options: RequestInit,
  refreshTokenUrl: string,
): boolean {
  const headers = new Headers(options.headers || {});

  // If Authorization header is explicitly set, skip token handling
  if (headers.has('Authorization')) {
    return true;
  }

  // If calling the token endpoint, skip to avoid infinite loops
  if (url === refreshTokenUrl) {
    return true;
  }

  return false;
}
