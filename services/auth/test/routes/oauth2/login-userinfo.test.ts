import { describe, it, expect, beforeAll } from 'bun:test';
import { createNhostClient } from '@nhost/nhost-js';
import type { OAuth2LoginResponse } from '@nhost/nhost-js/auth';
import { FetchError } from '@nhost/nhost-js/fetch';
import * as jose from 'jose';
import { randomBytes } from 'crypto';

import { request, resetEnvironment } from '../../server';

const AUTH_URL = 'http://127.0.0.1:4000';
const HASURA_URL = 'http://127.0.0.1:8080/v1/graphql';
const HASURA_ADMIN_SECRET = 'nhost-admin-secret';
const REDIRECT_URI = 'http://localhost:9999/callback';
const DEMO_EMAIL = 'login-ui-errors@example.com';
const DEMO_PASSWORD = 'Demo1234!';

const nhost = createNhostClient({
  authUrl: AUTH_URL,
  graphqlUrl: HASURA_URL,
  configure: [],
});

const adminHeaders = {
  headers: { 'x-hasura-admin-secret': HASURA_ADMIN_SECRET },
};

async function hashSecret(secret: string): Promise<string> {
  return Bun.password.hash(secret, { algorithm: 'bcrypt', cost: 10 });
}

/** Run the authorize step and return the request_id (without completing login). */
async function getRequestId(clientId: string, state?: string): Promise<string> {
  const authorizeUrl = nhost.auth.oauth2AuthorizeURL({
    client_id: clientId,
    redirect_uri: REDIRECT_URI,
    response_type: 'code',
    scope: 'openid profile email',
    state,
  });

  const authResp = await fetch(authorizeUrl, { redirect: 'manual' });
  return new URL(authResp.headers.get('location')!).searchParams.get('request_id')!;
}

/**
 * Build the redirect a consent page sends when the user declines, as the
 * consent-page guide describes. Auth has no deny endpoint: the page sends the
 * error response to the client's callback itself.
 */
function declineRedirectURL(loginInfo: OAuth2LoginResponse): URL {
  const callback = new URL(loginInfo.redirectUri);
  callback.searchParams.set('error', 'access_denied');
  callback.searchParams.set('iss', loginInfo.issuer);
  if (loginInfo.state !== undefined) {
    callback.searchParams.set('state', loginInfo.state);
  }
  return callback;
}

/** Read whether an authorization request was completed, as admin. */
async function getAuthRequestCompletion(requestId: string) {
  const { body: { data } } = await nhost.graphql.request<{
    authOauth2AuthRequest: {
      done: boolean;
      userId: string | null;
      authorizationCodes: { id: string }[];
    } | null;
  }>(
    {
      query: `query ($id: uuid!) {
        authOauth2AuthRequest(id: $id) { done userId authorizationCodes { id } }
      }`,
      variables: { id: requestId },
    },
    adminHeaders,
  );
  return data!.authOauth2AuthRequest;
}

/** Run full auth code flow and return an OAuth2 access token. */
async function getOAuth2AccessToken(jwt: string, clientId: string, clientSecret: string): Promise<string> {
  const requestId = await getRequestId(clientId);

  const { body: loginResp } = await nhost.auth.oauth2LoginPost(
    { requestId },
    { headers: { Authorization: `Bearer ${jwt}` } },
  );
  const authCode = new URL(loginResp.redirectUri).searchParams.get('code')!;

  const { body: tokenResp } = await nhost.auth.oauth2Token({
    grant_type: 'authorization_code',
    code: authCode,
    redirect_uri: REDIRECT_URI,
    client_id: clientId,
    client_secret: clientSecret,
  });

  return tokenResp.access_token;
}

describe('login-userinfo', () => {
  let jwt: string;
  let userId: string;
  let clientId: string;
  let clientSecret: string;

  beforeAll(async () => {
    await resetEnvironment();
    await request.post('/change-env').send({
      AUTH_DISABLE_NEW_USERS: false,
      AUTH_EMAIL_SIGNIN_EMAIL_VERIFIED_REQUIRED: false,
      AUTH_OAUTH2_PROVIDER_ENABLED: true,
    });

    try {
      await nhost.auth.signUpEmailPassword({
        email: DEMO_EMAIL,
        password: DEMO_PASSWORD,
      });
    } catch (err) {
      if (!(err instanceof FetchError) || err.status !== 409) {
        throw err;
      }
    }

    const { body: signInResp } = await nhost.auth.signInEmailPassword({
      email: DEMO_EMAIL,
      password: DEMO_PASSWORD,
    });
    jwt = signInResp.session!.accessToken;
    userId = jose.decodeJwt(jwt).sub!;

    // Create a confidential client via GraphQL
    const secret = randomBytes(32).toString('hex');
    const secretHash = await hashSecret(secret);
    const { body: { data } } = await nhost.graphql.request<{ insertAuthOauth2Client: { clientId: string } }>(
      {
        query: `mutation ($object: authOauth2Clients_insert_input!) {
          insertAuthOauth2Client(object: $object) { clientId }
        }`,
        variables: {
          object: {
            clientSecretHash: secretHash,
            redirectUris: [REDIRECT_URI],
            scopes: ['openid', 'profile', 'email'],
          },
        },
      },
      adminHeaders,
    );
    clientId = data!.insertAuthOauth2Client.clientId;
    clientSecret = secret;
  });

  // --- GET /oauth2/login tests ---

  it('should return client info for valid request_id via GET /oauth2/login', async () => {
    const state = 'opaque-state &?=value';
    const requestId = await getRequestId(clientId, state);
    const { body: discovery } = await nhost.auth.getOpenIDConfiguration();

    const { body: loginInfo } = await nhost.auth.oauth2LoginGet({ request_id: requestId });

    expect(loginInfo).toEqual({
      requestId,
      clientId,
      scopes: ['openid', 'profile', 'email'],
      redirectUri: REDIRECT_URI,
      state,
      issuer: discovery.issuer,
    });
  });

  it.each([
    ['omitted', undefined],
    ['empty', ''],
  ])('should omit %s state from login details and the success redirect', async (_, state) => {
    const requestId = await getRequestId(clientId, state);
    const { body: discovery } = await nhost.auth.getOpenIDConfiguration();
    const { body: loginInfo } = await nhost.auth.oauth2LoginGet({ request_id: requestId });

    expect(loginInfo).not.toHaveProperty('state');
    expect(loginInfo.issuer).toBe(discovery.issuer);

    const { body: loginResp } = await nhost.auth.oauth2LoginPost(
      { requestId },
      { headers: { Authorization: `Bearer ${jwt}` } },
    );
    const callback = new URL(loginResp.redirectUri);
    expect(callback.searchParams.has('state')).toBe(false);
    expect(callback.searchParams.get('code')).toBeTruthy();
    expect(callback.searchParams.get('iss')).toBe(discovery.issuer);
  });

  it('should reject GET /oauth2/login with unknown request_id', async () => {
    try {
      await nhost.auth.oauth2LoginGet({
        request_id: '00000000-0000-0000-0000-000000000000',
      });
      expect(true).toBe(false);
    } catch (err) {
      expect(err).toBeInstanceOf(FetchError);
      expect((err as FetchError).status).toBeGreaterThanOrEqual(400);
    }
  });

  // --- Declining consent ---

  it.each([
    { name: 'the original state', sent: 'opaque-state &?=value', returned: 'opaque-state &?=value' },
    { name: 'no state when the client sent none', sent: undefined, returned: null },
    { name: 'no state when the client sent an empty one', sent: '', returned: null },
  ])('should let a consent page decline with $name', async ({ sent, returned }) => {
    const requestId = await getRequestId(clientId, sent);
    const { body: discovery } = await nhost.auth.getOpenIDConfiguration();

    // Declining needs no sign-in: this request carries no session.
    const { body: loginInfo } = await nhost.auth.oauth2LoginGet({ request_id: requestId });
    const callback = declineRedirectURL(loginInfo);

    expect(`${callback.origin}${callback.pathname}`).toBe(REDIRECT_URI);
    expect(callback.searchParams.get('error')).toBe('access_denied');
    expect(callback.searchParams.get('iss')).toBe(discovery.issuer);
    expect(callback.searchParams.get('state')).toBe(returned);

    // The request is never completed, so the client has no code to exchange.
    expect(await getAuthRequestCompletion(requestId)).toEqual({
      done: false,
      userId: null,
      authorizationCodes: [],
    });
  });

  // --- POST /oauth2/login tests ---

  it('should reject POST /oauth2/login without authentication', async () => {
    const requestId = await getRequestId(clientId);

    try {
      await nhost.auth.oauth2LoginPost({ requestId });
      expect(true).toBe(false);
    } catch (err) {
      expect(err).toBeInstanceOf(FetchError);
      expect((err as FetchError).status).toBe(401);
    }
  });

  it('should reject POST /oauth2/login with already-completed request', async () => {
    const requestId = await getRequestId(clientId);

    // First call completes the request
    await nhost.auth.oauth2LoginPost(
      { requestId },
      { headers: { Authorization: `Bearer ${jwt}` } },
    );

    // Second call should fail (already completed)
    try {
      await nhost.auth.oauth2LoginPost(
        { requestId },
        { headers: { Authorization: `Bearer ${jwt}` } },
      );
      expect(true).toBe(false);
    } catch (err) {
      expect(err).toBeInstanceOf(FetchError);
      expect((err as FetchError).status).toBeGreaterThanOrEqual(400);
    }
  });

  it('should not show a completed request again', async () => {
    const requestId = await getRequestId(clientId);
    await nhost.auth.oauth2LoginPost(
      { requestId },
      { headers: { Authorization: `Bearer ${jwt}` } },
    );

    await expect(nhost.auth.oauth2LoginGet({ request_id: requestId })).rejects.toMatchObject({
      status: 400,
      body: { message: 'Authorization request already completed' },
    });
  });

  // --- Userinfo POST tests ---

  it('should return userinfo via POST method', async () => {
    const accessToken = await getOAuth2AccessToken(jwt, clientId, clientSecret);

    const { body: userinfo } = await nhost.auth.oauth2UserinfoPost({
      headers: { Authorization: `Bearer ${accessToken}` },
    });

    expect(userinfo).toEqual({
      sub: userId,
      email: DEMO_EMAIL,
      email_verified: false,
      locale: 'en',
      name: DEMO_EMAIL,
      picture: expect.stringContaining('gravatar.com'),
    });
  });

  it('should reject userinfo POST without access token', async () => {
    try {
      await nhost.auth.oauth2UserinfoPost({});
      expect(true).toBe(false);
    } catch (err) {
      expect(err).toBeInstanceOf(FetchError);
      expect((err as FetchError).status).toBeGreaterThanOrEqual(400);
    }
  });

  it('should reject userinfo GET without access token', async () => {
    try {
      await nhost.auth.oauth2UserinfoGet({});
      expect(true).toBe(false);
    } catch (err) {
      expect(err).toBeInstanceOf(FetchError);
      expect((err as FetchError).status).toBeGreaterThanOrEqual(400);
    }
  });

});
