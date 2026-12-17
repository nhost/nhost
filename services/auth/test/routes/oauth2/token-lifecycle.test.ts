import { afterAll, beforeAll, describe, expect, it } from 'bun:test';
import { createNhostClient } from '@nhost/nhost-js';
import { FetchError } from '@nhost/nhost-js/fetch';
import { randomBytes } from 'crypto';
import * as jose from 'jose';
import { Client } from 'pg';

import { request, resetEnvironment } from '../../server';
import { ENV } from '../../src/env';

const AUTH_URL = 'http://127.0.0.1:4000';
const HASURA_URL = 'http://127.0.0.1:8080/v1/graphql';
const HASURA_ADMIN_SECRET = 'nhost-admin-secret';
const REDIRECT_URI = 'http://localhost:9999/callback';
const DEMO_EMAIL = 'token-lifecycle@example.com';
const DEMO_PASSWORD = 'Demo1234!';

const nhost = createNhostClient({
  authUrl: AUTH_URL,
  graphqlUrl: HASURA_URL,
  configure: [],
});

const adminHeaders = {
  headers: { 'x-hasura-admin-secret': HASURA_ADMIN_SECRET },
};

const exchangeSession = { ip: '192.0.2.3', userAgent: 'oauth2-exchange/1.0' };

function generateSecret(): string {
  return randomBytes(32).toString('hex');
}

async function hashSecret(secret: string): Promise<string> {
  return Bun.password.hash(secret, { algorithm: 'bcrypt', cost: 10 });
}

/** Create a confidential client and run the auth code flow, returns tokens + client credentials. */
async function getTokens(jwt: string) {
  const clientSecret = generateSecret();
  const secretHash = await hashSecret(clientSecret);

  const {
    body: { data },
  } = await nhost.graphql.request<{
    insertAuthOauth2Client: { clientId: string };
  }>(
    {
      query: `mutation ($object: authOauth2Clients_insert_input!) {
        insertAuthOauth2Client(object: $object) {
          clientId
        }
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

  const clientId = data!.insertAuthOauth2Client.clientId;

  // Authorize
  const authorizeUrl = nhost.auth.oauth2AuthorizeURL({
    client_id: clientId,
    redirect_uri: REDIRECT_URI,
    response_type: 'code',
    scope: 'openid profile email',
    state: `lifecycle-${Date.now()}`,
  });

  const authResp = await fetch(authorizeUrl, { redirect: 'manual' });
  const requestId = new URL(authResp.headers.get('location')!).searchParams.get(
    'request_id',
  )!;

  // Consent
  const { body: loginResp } = await nhost.auth.oauth2LoginPost(
    { requestId },
    {
      headers: {
        Authorization: `Bearer ${jwt}`,
        'X-Forwarded-For': '192.0.2.2',
        'User-Agent': 'oauth2-consent/1.0',
      },
    },
  );
  const authCode = new URL(loginResp.redirectUri).searchParams.get('code')!;

  // Exchange
  const { body: tokenResp } = await nhost.auth.oauth2Token(
    {
      grant_type: 'authorization_code',
      code: authCode,
      redirect_uri: REDIRECT_URI,
      client_id: clientId,
      client_secret: clientSecret,
    },
    {
      headers: {
        'X-Forwarded-For': exchangeSession.ip,
        'User-Agent': exchangeSession.userAgent,
      },
    },
  );

  return { tokenResp, clientId, clientSecret };
}

function rotateToken(
  refreshToken: string,
  clientId: string,
  clientSecret: string,
) {
  return nhost.auth.oauth2Token(
    {
      grant_type: 'refresh_token',
      refresh_token: refreshToken,
      client_id: clientId,
      client_secret: clientSecret,
    },
    {
      headers: {
        'X-Forwarded-For': '192.0.2.4',
        'User-Agent': 'oauth2-refresh/1.0',
      },
    },
  );
}

describe('token-lifecycle', () => {
  const db = new Client({ connectionString: ENV.HASURA_GRAPHQL_DATABASE_URL });
  let jwt: string;
  let userId: string;
  let issuer: string;

  beforeAll(async () => {
    await resetEnvironment();
    await db.connect();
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

    const { body: signInResp } = await nhost.auth.signInEmailPassword(
      { email: DEMO_EMAIL, password: DEMO_PASSWORD },
      {
        headers: {
          'X-Forwarded-For': '192.0.2.1',
          'User-Agent': 'oauth2-signin/1.0',
        },
      },
    );
    jwt = signInResp.session!.accessToken;

    const sessionPayload = jose.decodeJwt(jwt);
    userId = sessionPayload.sub!;
    issuer = sessionPayload.iss!;
  });

  afterAll(async () => {
    await db.end();
  });

  it('should introspect an active access token', async () => {
    const { tokenResp, clientId, clientSecret } = await getTokens(jwt);
    const payload = jose.decodeJwt(tokenResp.access_token);
    expect(payload.aud).toBe('https://local.nhost.run');
    expect(payload.client_id).toBe(clientId);
    expect(payload.sid).toEqual(expect.any(String));
    expect(payload.jti).toEqual(expect.any(String));
    expect(jose.decodeProtectedHeader(tokenResp.access_token).typ).toBe(
      'at+jwt',
    );

    const { body: introspection } = await nhost.auth.oauth2Introspect({
      token: tokenResp.access_token,
      token_type_hint: 'access_token',
      client_id: clientId,
      client_secret: clientSecret,
    });

    expect(introspection).toEqual({
      active: true,
      sub: userId,
      client_id: clientId,
      scope: 'openid profile email',
      exp: expect.any(Number),
      iat: expect.any(Number),
      iss: issuer,
      token_type: 'access_token',
      aud: ['https://local.nhost.run'],
      sid: payload.sid,
      jti: payload.jti,
    });
  });

  it('should introspect an active refresh token', async () => {
    const { tokenResp, clientId, clientSecret } = await getTokens(jwt);

    const { body: introspection } = await nhost.auth.oauth2Introspect({
      token: tokenResp.refresh_token!,
      token_type_hint: 'refresh_token',
      client_id: clientId,
      client_secret: clientSecret,
    });

    expect(introspection).toEqual({
      active: true,
      sub: userId,
      client_id: clientId,
      scope: 'openid profile email',
      token_type: 'refresh_token',
      sid: jose.decodeJwt(tokenResp.access_token).sid,
      exp: expect.any(Number),
      iat: expect.any(Number),
      iss: issuer,
    });
  });

  it('should preserve code exchange metadata and reject the old token after rotation', async () => {
    const { tokenResp, clientId, clientSecret } = await getTokens(jwt);
    const oldRefreshToken = tokenResp.refresh_token!;
    const initialClaims = jose.decodeJwt(tokenResp.access_token);
    const sessionQuery =
      'SELECT metadata FROM auth.oauth2_refresh_tokens WHERE id = $1';
    const expectedRows = [{ metadata: { session: exchangeSession } }];
    const initial = await db.query(sessionQuery, [initialClaims.sid]);
    expect(initial.rows).toEqual(expectedRows);

    const { body: refreshResp } = await rotateToken(
      oldRefreshToken,
      clientId,
      clientSecret,
    );

    expect(refreshResp).toEqual({
      access_token: expect.any(String),
      token_type: 'Bearer',
      expires_in: 900,
      id_token: expect.any(String),
      refresh_token: expect.any(String),
      scope: 'openid profile email',
    });

    const rotatedClaims = jose.decodeJwt(refreshResp.access_token);
    expect(rotatedClaims.sid).toBe(initialClaims.sid);
    expect(rotatedClaims.jti).toEqual(expect.any(String));
    expect(rotatedClaims.jti).not.toBe(initialClaims.jti);
    expect(rotatedClaims.aud).toBe('https://local.nhost.run');
    expect(rotatedClaims.client_id).toBe(clientId);

    const rotated = await db.query(sessionQuery, [rotatedClaims.sid]);
    expect(rotated.rows).toEqual(expectedRows);

    // Old refresh token should now be inactive
    const { body: oldIntrospection } = await nhost.auth.oauth2Introspect({
      token: oldRefreshToken,
      token_type_hint: 'refresh_token',
      client_id: clientId,
      client_secret: clientSecret,
    });

    expect(oldIntrospection).toEqual({
      active: false,
    });
    await expect(
      rotateToken(oldRefreshToken, clientId, clientSecret),
    ).rejects.toMatchObject({
      status: 400,
      body: { error: 'invalid_grant' },
    });
  });

  it('should leave legacy session metadata NULL on rotation', async () => {
    const { tokenResp, clientId, clientSecret } = await getTokens(jwt);
    const { sid } = jose.decodeJwt(tokenResp.access_token);
    await db.query(
      'UPDATE auth.oauth2_refresh_tokens SET metadata = NULL WHERE id = $1',
      [sid],
    );

    const { body } = await rotateToken(
      tokenResp.refresh_token!,
      clientId,
      clientSecret,
    );
    expect(jose.decodeJwt(body.access_token).sid).toBe(sid);
    const rotated = await db.query(
      'SELECT id FROM auth.oauth2_refresh_tokens WHERE id = $1 AND metadata IS NULL',
      [sid],
    );
    expect(rotated.rows).toEqual([{ id: sid }]);
  });

  it('should revoke a refresh token (RFC 7009)', async () => {
    const { tokenResp, clientId, clientSecret } = await getTokens(jwt);
    const refreshToken = tokenResp.refresh_token!;

    // Revoke the token
    await nhost.auth.oauth2Revoke({
      token: refreshToken,
      token_type_hint: 'refresh_token',
      client_id: clientId,
      client_secret: clientSecret,
    });

    // Introspect the revoked token — should be inactive
    const { body: introspection } = await nhost.auth.oauth2Introspect({
      token: refreshToken,
      token_type_hint: 'refresh_token',
      client_id: clientId,
      client_secret: clientSecret,
    });

    expect(introspection).toEqual({
      active: false,
    });
  });

  it('should reject refresh with a revoked token', async () => {
    const { tokenResp, clientId, clientSecret } = await getTokens(jwt);
    const refreshToken = tokenResp.refresh_token!;

    // Revoke first
    await nhost.auth.oauth2Revoke({
      token: refreshToken,
      token_type_hint: 'refresh_token',
      client_id: clientId,
      client_secret: clientSecret,
    });

    // Try to use the revoked token — should fail
    try {
      await nhost.auth.oauth2Token({
        grant_type: 'refresh_token',
        refresh_token: refreshToken,
        client_id: clientId,
        client_secret: clientSecret,
      });
      expect(true).toBe(false);
    } catch (err) {
      expect(err).toBeInstanceOf(FetchError);
      expect((err as FetchError).status).toBeGreaterThanOrEqual(400);
    }
  });

  it('should keep refresh tokens when the user signs out from all sessions', async () => {
    const { tokenResp, clientId, clientSecret } = await getTokens(jwt);
    const refreshToken = tokenResp.refresh_token!;

    await nhost.auth.signOut(
      { all: true },
      { headers: { Authorization: `Bearer ${jwt}` } },
    );

    const { body: introspection } = await nhost.auth.oauth2Introspect({
      token: refreshToken,
      token_type_hint: 'refresh_token',
      client_id: clientId,
      client_secret: clientSecret,
    });

    expect(introspection).toEqual({
      active: true,
      sub: userId,
      client_id: clientId,
      scope: 'openid profile email',
      token_type: 'refresh_token',
      sid: jose.decodeJwt(tokenResp.access_token).sid,
      exp: expect.any(Number),
      iat: expect.any(Number),
      iss: issuer,
    });

    const { body: refreshResp } = await nhost.auth.oauth2Token({
      grant_type: 'refresh_token',
      refresh_token: refreshToken,
      client_id: clientId,
      client_secret: clientSecret,
    });

    expect(refreshResp).toEqual({
      access_token: expect.any(String),
      token_type: 'Bearer',
      expires_in: 900,
      id_token: expect.any(String),
      refresh_token: expect.any(String),
      scope: 'openid profile email',
    });
  });
});
