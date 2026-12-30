import { afterAll, beforeAll, describe, expect, it } from 'bun:test';
import { randomBytes } from 'node:crypto';
import { createNhostClient } from '@nhost/nhost-js';
import { FetchError } from '@nhost/nhost-js/fetch';
import * as jose from 'jose';
import { Client } from 'pg';
import { request, resetEnvironment } from '../../server';
import { ENV } from '../../src/env';

const REDIRECT_URI = 'http://localhost:9999/callback';
const EMAIL = 'consent-scopes@example.com';
const PHONE = '+15554440001';
const REQUESTED = [
  'openid',
  'profile',
  'email',
  'phone',
  'offline_access',
  'graphql:role:user',
  'graphql:role:me',
  'graphql:role:editor',
];
function required<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) {
    throw new Error('Expected a value');
  }
  return value;
}

const CLAIMS = 'https://hasura.io/jwt/claims';
const nhost = createNhostClient({
  authUrl: 'http://127.0.0.1:4000',
  graphqlUrl: 'http://127.0.0.1:8080/v1/graphql',
  configure: [],
});

describe('consent scope selection', () => {
  let db: Client;
  let jwt: string;
  let userId: string;
  let clientId: string;
  let clientSecret: string;

  beforeAll(async () => {
    db = new Client({ connectionString: ENV.HASURA_GRAPHQL_DATABASE_URL });
    await db.connect();
    await resetEnvironment();
    await request
      .post('/change-env')
      .send({
        AUTH_DISABLE_NEW_USERS: false,
        AUTH_EMAIL_SIGNIN_EMAIL_VERIFIED_REQUIRED: false,
        AUTH_OAUTH2_PROVIDER_ENABLED: true,
      })
      .expect(200);

    try {
      await nhost.auth.signUpEmailPassword({
        email: EMAIL,
        password: 'Demo1234!',
      });
    } catch (error) {
      if (!(error instanceof FetchError) || error.status !== 409) {
        throw error;
      }
    }
    const { body: signin } = await nhost.auth.signInEmailPassword({
      email: EMAIL,
      password: 'Demo1234!',
    });
    jwt = required(signin.session).accessToken;
    userId = required(jose.decodeJwt(jwt).sub);
    await db.query(
      'UPDATE auth.users SET phone_number = $1, phone_number_verified = true WHERE id = $2',
      [PHONE, userId],
    );
    clientSecret = randomBytes(32).toString('hex');
    const clientSecretHash = await Bun.password.hash(clientSecret, {
      algorithm: 'bcrypt',
      cost: 10,
    });
    const {
      body: { data },
    } = await nhost.graphql.request<{
      insertAuthOauth2Client: { clientId: string };
    }>(
      {
        query: `mutation ($object: authOauth2Clients_insert_input!) {
        insertAuthOauth2Client(object: $object) { clientId }
      }`,
        variables: {
          object: {
            clientSecretHash,
            redirectUris: [REDIRECT_URI],
            scopes: [...REQUESTED, 'graphql'],
          },
        },
      },
      { headers: { 'x-hasura-admin-secret': 'nhost-admin-secret' } },
    );
    clientId = required(data).insertAuthOauth2Client.clientId;
  });

  afterAll(async () => {
    await db.end();
  });

  async function getRequestId(scopes = REQUESTED): Promise<string> {
    const url = nhost.auth.oauth2AuthorizeURL({
      client_id: clientId,
      redirect_uri: REDIRECT_URI,
      response_type: 'code',
      scope: scopes.join(' '),
    });
    const response = await fetch(url, { redirect: 'manual' });
    expect(response.status).toBe(302);
    return required(
      new URL(required(response.headers.get('location'))).searchParams.get(
        'request_id',
      ),
    );
  }

  async function snapshot(requestId: string) {
    const { rows: requests } = await db.query(
      'SELECT * FROM auth.oauth2_auth_requests WHERE id = $1',
      [requestId],
    );
    const { rows: codes } = await db.query(
      'SELECT * FROM auth.oauth2_authorization_codes WHERE auth_request_id = $1 ORDER BY id',
      [requestId],
    );
    return { requests, codes };
  }

  async function approve(requestId: string, scopes?: string[]) {
    const { body } = await nhost.auth.oauth2LoginPost(
      { requestId, ...(scopes === undefined ? {} : { scopes }) },
      { headers: { Authorization: `Bearer ${jwt}` } },
    );
    return body;
  }

  async function exchange(redirectUri: string) {
    const code = required(new URL(redirectUri).searchParams.get('code'));
    const { body } = await nhost.auth.oauth2Token({
      grant_type: 'authorization_code',
      code,
      redirect_uri: REDIRECT_URI,
      client_id: clientId,
      client_secret: clientSecret,
    });
    return body;
  }

  async function refresh(refreshToken: string) {
    const { body } = await nhost.auth.oauth2Token({
      grant_type: 'refresh_token',
      refresh_token: refreshToken,
      client_id: clientId,
      client_secret: clientSecret,
    });
    return body;
  }

  it('propagates the subset in request order to codes, tokens, userinfo and refreshes', async () => {
    const requestId = await getRequestId();
    const selected = [
      'graphql:role:me',
      'email',
      'graphql:role:user',
      'openid',
    ];
    const granted = ['openid', 'email', 'graphql:role:user', 'graphql:role:me'];
    const login = await approve(requestId, selected);
    const stored = await snapshot(requestId);
    expect(stored.requests[0].done).toBe(true);
    expect(stored.requests[0].scopes).toEqual(granted);
    expect(stored.codes).toHaveLength(1);

    const tokens = await exchange(login.redirectUri);
    const refreshed = await refresh(required(tokens.refresh_token));
    for (const token of [tokens, refreshed]) {
      expect(token.scope).toBe(granted.join(' '));
      expect(token.refresh_token).toBeTruthy();
      const access = jose.decodeJwt(token.access_token);
      expect(access.scope).toBe(granted.join(' '));
      expect(access[CLAIMS]).toEqual({
        'x-hasura-user-id': userId,
        'x-hasura-default-role': 'user',
        'x-hasura-allowed-roles': ['user', 'me'],
        'x-hasura-user-is-anonymous': 'false',
        'x-hasura-oauth2-session-id': requestId,
      });
      const identity = jose.decodeJwt(required(token.id_token));
      expect(identity.sub).toBe(userId);
      expect(identity.email).toBe(EMAIL);
      expect(identity.email_verified).toBe(false);
      for (const claim of [
        'name',
        'picture',
        'locale',
        'phone_number',
        'phone_number_verified',
      ]) {
        expect(identity).not.toHaveProperty(claim);
      }
      const { body: userinfo } = await nhost.auth.oauth2UserinfoGet({
        headers: { Authorization: `Bearer ${token.access_token}` },
      });
      expect(userinfo).toEqual({
        sub: userId,
        email: EMAIL,
        email_verified: false,
        [CLAIMS]: {
          'x-hasura-user-id': userId,
          'x-hasura-default-role': 'user',
          'x-hasura-allowed-roles': ['user', 'me'],
          'x-hasura-user-is-anonymous': false,
        },
      });
    }
  });

  it.each([
    { name: 'openid', selected: ['email'], hasIdToken: false },
    { name: 'offline_access', selected: ['openid'], hasIdToken: true },
  ])(
    'removing $name is preserved after refresh',
    async ({ selected, hasIdToken }) => {
      const requestId = await getRequestId();
      const login = await approve(requestId, selected);
      const tokens = await exchange(login.redirectUri);
      const refreshed = await refresh(required(tokens.refresh_token));
      for (const token of [tokens, refreshed]) {
        expect(token.scope).toBe(selected.join(' '));
        expect(token.refresh_token).toBeTruthy();
        expect(Boolean(token.id_token)).toBe(hasIdToken);
        const access = jose.decodeJwt(token.access_token);
        expect(access.scope).toBe(selected.join(' '));
        expect(access).not.toHaveProperty([CLAIMS]);
        const { body: userinfo } = await nhost.auth.oauth2UserinfoGet({
          headers: { Authorization: `Bearer ${token.access_token}` },
        });
        expect(userinfo).not.toHaveProperty([CLAIMS]);
      }
    },
  );

  it.each([
    {
      name: 'not requested',
      scopes: ['graphql'],
      error: 'invalid-request',
      field: 'message',
      value: 'graphql',
    },
    {
      name: 'duplicate',
      scopes: ['openid', 'openid'],
      error: 'invalid-request',
      field: 'message',
      value: 'openid',
    },
    {
      name: 'empty selection',
      scopes: [],
      error: 'invalid-request',
      field: 'message',
      value: '[]',
    },
    {
      name: 'unknown',
      scopes: ['unknown'],
      error: 'invalid-request',
      field: 'message',
      value: 'unknown',
    },
    {
      name: 'empty scope',
      scopes: [''],
      error: 'invalid-request',
      field: 'message',
      value: '""',
    },
    {
      name: 'null',
      scopes: null,
      error: 'schema-validation-error',
      field: 'reason',
      value: 'not nullable',
    },
    {
      name: 'non-string',
      scopes: ['openid', 1],
      error: 'schema-validation-error',
      field: 'reason',
      value: 'must be a string',
    },
  ])(
    'rejects $name without changing the request or codes',
    async ({ scopes, error, field, value }) => {
      const requestId = await getRequestId();
      const before = await snapshot(requestId);
      expect(before.requests[0].done).toBe(false);
      expect(before.requests[0].scopes).toEqual(REQUESTED);
      expect(before.codes).toHaveLength(0);
      const response = await request
        .post('/oauth2/login')
        .set('Authorization', `Bearer ${jwt}`)
        .send({ requestId, scopes })
        .expect(400);
      expect(response.body.error).toBe(error);
      expect(response.body[field]).toContain(value);
      expect(await snapshot(requestId)).toEqual(before);
      const login = await approve(requestId);
      expect(new URL(login.redirectUri).searchParams.get('code')).toBeTruthy();
      const after = await snapshot(requestId);
      expect(after.requests[0].done).toBe(true);
      expect(after.requests[0].scopes).toEqual(REQUESTED);
      expect(after.codes).toHaveLength(1);
    },
  );

  it('allows exactly one concurrent completion and stores the winning scopes', async () => {
    const requestId = await getRequestId();
    const selections = [['openid', 'email'], ['profile']];
    const responses = await Promise.all(
      selections.map((scopes) =>
        request
          .post('/oauth2/login')
          .set('Authorization', `Bearer ${jwt}`)
          .send({ requestId, scopes }),
      ),
    );
    expect(responses.map((response) => response.status).sort()).toEqual([
      200, 400,
    ]);
    const winner = responses.findIndex((response) => response.status === 200);
    const loser = required(
      responses.find((response) => response.status === 400),
    );
    expect(loser.body.error).toBe('invalid-request');
    expect(loser.body.message).toBe('Authorization request already completed');
    const stored = await snapshot(requestId);
    expect(stored.requests[0].done).toBe(true);
    expect(stored.requests[0].scopes).toEqual(selections[winner]);
    expect(stored.codes).toHaveLength(1);
    const tokens = await exchange(responses[winner].body.redirectUri);
    expect(tokens.scope).toBe(selections[winner].join(' '));
  });

  it('grants everything when scopes are omitted', async () => {
    const requestId = await getRequestId();
    const login = await approve(requestId);
    expect((await snapshot(requestId)).requests[0].scopes).toEqual(REQUESTED);
    const tokens = await exchange(login.redirectUri);
    const refreshed = await refresh(required(tokens.refresh_token));
    for (const token of [tokens, refreshed]) {
      expect(token.scope).toBe(REQUESTED.join(' '));
      expect(token.refresh_token).toBeTruthy();
      const identity = jose.decodeJwt(required(token.id_token));
      expect(identity.phone_number).toBe(PHONE);
      expect(identity.phone_number_verified).toBe(true);
    }
  });
});
