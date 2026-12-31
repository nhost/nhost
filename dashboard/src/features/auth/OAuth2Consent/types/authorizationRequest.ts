import type { OAuth2LoginResponse } from '@nhost/nhost-js/auth';

export type AuthorizationRequest = Omit<OAuth2LoginResponse, 'issuer'> & {
  // Older Auth releases do not return an issuer.
  issuer?: string;
};
