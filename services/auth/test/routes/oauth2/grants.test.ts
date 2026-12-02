import {
  afterAll,
  beforeAll,
  beforeEach,
  describe,
  expect,
  it,
} from 'bun:test';
import { createHash, randomBytes, randomUUID } from 'node:crypto';
import { decodeJwt } from 'jose';
import { Client } from 'pg';
import { request, resetEnvironment } from '../../server';
import { ENV } from '../../src/env';

const REDIRECT_URI = 'http://localhost:9999/callback';
const PASSWORD = 'GrantTest123!';

interface Consent {
  clientId: string;
  requestId: string;
  grantId: string;
  code: string;
  verifier: string;
}

const hash = (token: string): string =>
  createHash('sha256').update(token).digest('hex');

describe('OAuth2 grant lifecycle', () => {
  const database = new Client({
    connectionString: ENV.HASURA_GRAPHQL_DATABASE_URL,
  });
  const users: string[] = [];
  const clients: string[] = [];
  let accessToken: string;
  let userId: string;

  beforeAll(async () => {
    await database.connect();
    await resetEnvironment();
    await request
      .post('/change-env')
      .send({ AUTH_OAUTH2_PROVIDER_ENABLED: true })
      .expect(200);
  });

  beforeEach(async () => {
    const response = await request
      .post('/signup/email-password')
      .send({
        email: `oauth2-grants-${randomUUID()}@example.com`,
        password: PASSWORD,
      })
      .expect(200);
    accessToken = response.body.session.accessToken;
    userId = response.body.session.user.id;
    users.push(userId);
  });

  afterAll(async () => {
    await database.query(
      'DELETE FROM auth.oauth2_clients WHERE client_id = ANY($1::text[])',
      [clients],
    );
    await database.query('DELETE FROM auth.users WHERE id = ANY($1::uuid[])', [
      users,
    ]);
    await database.end();
    await resetEnvironment();
  });

  async function createClient(): Promise<string> {
    const result = await database.query<{ client_id: string }>(
      'INSERT INTO auth.oauth2_clients(redirect_uris) VALUES ($1) RETURNING client_id',
      [[REDIRECT_URI]],
    );
    const clientId = result.rows[0].client_id;
    clients.push(clientId);
    return clientId;
  }

  async function authorize(
    clientId: string,
    state?: string,
  ): Promise<{ requestId: string; verifier: string }> {
    const verifier = randomBytes(32).toString('base64url');
    const challenge = createHash('sha256').update(verifier).digest('base64url');
    const response = await request
      .get('/oauth2/authorize')
      .query({
        client_id: clientId,
        redirect_uri: REDIRECT_URI,
        response_type: 'code',
        scope: 'openid offline_access',
        code_challenge: challenge,
        code_challenge_method: 'S256',
        state,
      })
      .expect(302);
    const requestId = new URL(response.headers.location).searchParams.get(
      'request_id',
    );
    if (!requestId) {
      throw new Error('Missing authorization request ID');
    }
    return { requestId, verifier };
  }

  async function consent(existingClientId?: string): Promise<Consent> {
    const clientId = existingClientId ?? (await createClient());
    const { requestId, verifier } = await authorize(clientId);
    const login = await request
      .post('/oauth2/login')
      .set('Authorization', `Bearer ${accessToken}`)
      .send({ requestId })
      .expect(200);
    expect(Object.keys(login.body).sort()).toEqual(['grantId', 'redirectUri']);
    const code = new URL(login.body.redirectUri).searchParams.get('code');
    if (!code) {
      throw new Error('Missing authorization code');
    }
    const grants = await database.query<{ id: string }>(
      `SELECT g.id FROM auth.oauth2_grants g
       JOIN auth.oauth2_auth_requests ar ON ar.grant_id = g.id
       WHERE ar.id = $1 AND g.user_id = $2 AND g.client_id = $3`,
      [requestId, userId, clientId],
    );
    expect(grants.rows).toEqual([{ id: login.body.grantId }]);
    return { clientId, requestId, grantId: login.body.grantId, code, verifier };
  }

  async function exchange(connection: Consent): Promise<string> {
    const response = await request
      .post('/oauth2/token')
      .type('form')
      .send({
        grant_type: 'authorization_code',
        code: connection.code,
        code_verifier: connection.verifier,
        redirect_uri: REDIRECT_URI,
        client_id: connection.clientId,
      })
      .expect(200);
    expect(JSON.stringify(decodeJwt(response.body.access_token))).not.toContain(
      connection.grantId,
    );
    expect(JSON.stringify(decodeJwt(response.body.id_token))).not.toContain(
      connection.grantId,
    );
    return response.body.refresh_token;
  }

  async function assertRefreshGrant(token: string, grantId: string) {
    const result = await database.query<{ grant_id: string }>(
      'SELECT grant_id FROM auth.oauth2_refresh_tokens WHERE token_hash = $1',
      [hash(token)],
    );
    expect(result.rows).toEqual([{ grant_id: grantId }]);
  }

  it('returns the consent details, including the request state, without sign-in', async () => {
    const clientId = await createClient();
    const { requestId } = await authorize(clientId, 'client-state-123');
    const discovery = await request
      .get('/.well-known/openid-configuration')
      .expect(200);

    const details = await request
      .get('/oauth2/login')
      .query({ request_id: requestId })
      .expect(200);

    expect(details.body).toEqual({
      requestId,
      clientId,
      clientType: 'registered',
      scopes: ['openid', 'offline_access'],
      redirectUri: REDIRECT_URI,
      grantScopedClaims: false,
      issuer: discovery.body.issuer,
      state: 'client-state-123',
    });
  });

  it('omits state from the consent details when the request had none', async () => {
    const clientId = await createClient();
    const { requestId } = await authorize(clientId);

    const details = await request
      .get('/oauth2/login')
      .query({ request_id: requestId })
      .expect(200);

    expect(details.body).not.toHaveProperty('state');
  });

  it('creates one distinct grant per consent and preserves it through refresh', async () => {
    const first = await consent();
    const second = await consent(first.clientId);
    expect(first.grantId).not.toBe(second.grantId);
    const grants = await database.query(
      'SELECT id FROM auth.oauth2_grants WHERE user_id = $1',
      [userId],
    );
    expect(grants.rows).toHaveLength(2);
    await request
      .post('/oauth2/login')
      .set('Authorization', `Bearer ${accessToken}`)
      .send({ requestId: first.requestId })
      .expect(400);
    const unchanged = await database.query(
      'SELECT id FROM auth.oauth2_grants WHERE user_id = $1',
      [userId],
    );
    expect(unchanged.rows).toHaveLength(2);
    const token = await exchange(first);
    await assertRefreshGrant(token, first.grantId);
    const refreshed = await request
      .post('/oauth2/token')
      .type('form')
      .send({
        grant_type: 'refresh_token',
        refresh_token: token,
        client_id: first.clientId,
      })
      .expect(200);
    await assertRefreshGrant(refreshed.body.refresh_token, first.grantId);
    expect(refreshed.body.refresh_token).not.toBe(token);
  });

  it('revoke removes the grant and its linked request and refresh token', async () => {
    const connection = await consent();
    const token = await exchange(connection);
    await request
      .post('/oauth2/revoke')
      .type('form')
      .send({
        token,
        client_id: connection.clientId,
      })
      .expect(200);
    for (const statement of [
      'SELECT id FROM auth.oauth2_grants WHERE id = $1',
      'SELECT id FROM auth.oauth2_auth_requests WHERE grant_id = $1',
      'SELECT id FROM auth.oauth2_refresh_tokens WHERE grant_id = $1',
    ]) {
      expect(
        (await database.query(statement, [connection.grantId])).rows,
      ).toHaveLength(0);
    }
    await request
      .post('/oauth2/token')
      .type('form')
      .send({
        grant_type: 'refresh_token',
        refresh_token: token,
        client_id: connection.clientId,
      })
      .expect(400);
  });

  it('password change removes all user grants', async () => {
    const first = await consent();
    const second = await consent(first.clientId);
    const token = await exchange(first);
    await exchange(second);
    await request
      .post('/user/password')
      .set('Authorization', `Bearer ${accessToken}`)
      .send({ newPassword: 'Replacement123!' })
      .expect(200);
    expect(
      (
        await database.query(
          'SELECT id FROM auth.oauth2_grants WHERE user_id = $1',
          [userId],
        )
      ).rows,
    ).toHaveLength(0);
    expect(
      (
        await database.query(
          'SELECT id FROM auth.oauth2_refresh_tokens WHERE user_id = $1',
          [userId],
        )
      ).rows,
    ).toHaveLength(0);
    await request
      .post('/oauth2/token')
      .type('form')
      .send({
        grant_type: 'refresh_token',
        refresh_token: token,
        client_id: first.clientId,
      })
      .expect(400);
  });

  it('does not refresh an expired token', async () => {
    const connection = await consent();
    const token = await exchange(connection);
    await database.query(
      "UPDATE auth.oauth2_refresh_tokens SET expires_at = now() - interval '1 second' WHERE token_hash = $1",
      [hash(token)],
    );
    const response = await request
      .post('/oauth2/token')
      .type('form')
      .send({
        grant_type: 'refresh_token',
        refresh_token: token,
        client_id: connection.clientId,
      })
      .expect(400);
    expect(response.body.error).toBe('invalid_grant');
  });
});
