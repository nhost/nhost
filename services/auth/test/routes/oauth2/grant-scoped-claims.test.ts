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
const NAMESPACE = 'https://hasura.io/jwt/claims';
const USER_TABLE = { schema: 'auth', name: 'users' };
const GRANT_TABLE = { schema: 'auth', name: 'oauth2_grants' };
const MEMBERSHIPS = { schema: 'public', name: 'oauth2_test_memberships' };
const ITEMS = { schema: 'public', name: 'oauth2_test_grant_items' };
const CLAIMS = [
  {
    key: 'items',
    value: 'oauth2TestMemberships[*].item_id',
    grantValue: 'oauth2TestItems[*].item_id',
  },
  { key: 'oauth2-grant-id', grantValue: 'id' },
  { key: 'oauth2-name', value: 'displayName' },
];

interface Consent {
  clientId: string;
  grantId: string;
  requestId: string;
  code: string;
  verifier: string;
}

interface Tokens {
  access_token: string;
  refresh_token: string;
  id_token: string;
}

async function hasura(
  endpoint: '/v1/metadata' | '/v2/query',
  type: string,
  args: Record<string, unknown>,
) {
  const url = new URL(endpoint, ENV.HASURA_GRAPHQL_GRAPHQL_URL);
  const response = await fetch(url, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      'x-hasura-admin-secret': ENV.HASURA_GRAPHQL_ADMIN_SECRET,
    },
    body: JSON.stringify({ type, args: { source: 'default', ...args } }),
  });
  if (!response.ok) {
    throw new Error(`Hasura ${type} failed: ${await response.text()}`);
  }
}

// Dropping through Hasura with cascade also removes the tables' tracking and
// the relationships on auth tables, so tables left by an interrupted run never
// leave metadata pointing at missing tables.
async function dropTestTables() {
  await hasura('/v2/query', 'run_sql', {
    sql: 'DROP TABLE IF EXISTS public.oauth2_test_grant_items, public.oauth2_test_memberships',
    cascade: true,
  });
}

async function configure(claims: typeof CLAIMS | '') {
  await request
    .post('/change-env')
    .send({
      AUTH_OAUTH2_PROVIDER_ACCESS_TOKEN_CUSTOM_CLAIMS:
        claims === '' ? '' : JSON.stringify(claims),
    })
    .expect(200);
}

function tokenClaims(tokens: Tokens): Record<string, unknown> {
  expect(decodeJwt(tokens.id_token)).not.toHaveProperty('grant_id');
  expect(decodeJwt(tokens.id_token)).not.toHaveProperty([NAMESPACE]);
  return decodeJwt(tokens.access_token)[NAMESPACE] as Record<string, unknown>;
}

describe('OAuth2 grant-scoped access-token claims', () => {
  const database = new Client({
    connectionString: ENV.HASURA_GRAPHQL_DATABASE_URL,
  });
  const users: string[] = [];
  const clients: string[] = [];
  let sessionToken: string;
  let userId: string;

  beforeAll(async () => {
    await database.connect();
    await resetEnvironment();
    await dropTestTables();
    await database.query(`
      CREATE TABLE public.oauth2_test_memberships (
        user_id uuid NOT NULL REFERENCES auth.users(id) ON DELETE CASCADE,
        item_id text NOT NULL,
        PRIMARY KEY (user_id, item_id)
      );
      CREATE TABLE public.oauth2_test_grant_items (
        grant_id uuid NOT NULL REFERENCES auth.oauth2_grants(id) ON DELETE CASCADE,
        item_id text NOT NULL,
        PRIMARY KEY (grant_id, item_id)
      );
    `);
    for (const table of [MEMBERSHIPS, ITEMS]) {
      await hasura('/v1/metadata', 'pg_track_table', { table });
    }
    for (const [table, name, remoteTable, column] of [
      [USER_TABLE, 'oauth2TestMemberships', MEMBERSHIPS, 'user_id'],
      [GRANT_TABLE, 'oauth2TestItems', ITEMS, 'grant_id'],
    ] as const) {
      await hasura('/v1/metadata', 'pg_create_array_relationship', {
        table,
        name,
        using: { foreign_key_constraint_on: { table: remoteTable, column } },
      });
    }
    await request
      .post('/change-env')
      .send({
        AUTH_OAUTH2_PROVIDER_ENABLED: true,
        AUTH_JWT_CUSTOM_CLAIMS: JSON.stringify({
          'session-only': 'displayName',
          items: 'oauth2TestMemberships[*].item_id',
        }),
      })
      .expect(200);
    await configure(CLAIMS);
  });

  beforeEach(async () => {
    await configure(CLAIMS);
    const response = await request
      .post('/signup/email-password')
      .send({
        email: `oauth2-claims-${randomUUID()}@example.com`,
        password: 'GrantClaims123!',
        options: { displayName: 'Claims user' },
      })
      .expect(200);
    sessionToken = response.body.session.accessToken;
    userId = response.body.session.user.id;
    users.push(userId);
    await database.query(
      'INSERT INTO public.oauth2_test_memberships(user_id, item_id) VALUES ($1, $2), ($1, $3)',
      [userId, 'a', 'b'],
    );
  });

  afterAll(async () => {
    await resetEnvironment();
    try {
      await database.query(
        'DELETE FROM auth.oauth2_clients WHERE client_id = ANY($1::text[])',
        [clients],
      );
      await database.query(
        'DELETE FROM auth.users WHERE id = ANY($1::uuid[])',
        [users],
      );
      await dropTestTables();
    } finally {
      await database.end();
    }
  });

  async function consent(
    scope = 'openid offline_access graphql',
  ): Promise<Consent> {
    const result = await database.query<{ client_id: string }>(
      'INSERT INTO auth.oauth2_clients(redirect_uris) VALUES ($1) RETURNING client_id',
      [[REDIRECT_URI]],
    );
    const clientId = result.rows[0].client_id;
    clients.push(clientId);
    const verifier = randomBytes(32).toString('base64url');
    const challenge = createHash('sha256').update(verifier).digest('base64url');
    const authorize = await request
      .get('/oauth2/authorize')
      .query({
        client_id: clientId,
        redirect_uri: REDIRECT_URI,
        response_type: 'code',
        scope,
        code_challenge: challenge,
        code_challenge_method: 'S256',
      })
      .expect(302);
    const requestId = new URL(authorize.headers.location).searchParams.get(
      'request_id',
    );
    if (!requestId) throw new Error('Missing authorization request ID');
    const login = await request
      .post('/oauth2/login')
      .set('Authorization', `Bearer ${sessionToken}`)
      .send({ requestId })
      .expect(200);
    const code = new URL(login.body.redirectUri).searchParams.get('code');
    if (!code) throw new Error('Missing authorization code');
    return { clientId, grantId: login.body.grantId, requestId, code, verifier };
  }

  function exchange(connection: Consent) {
    return request.post('/oauth2/token').type('form').send({
      grant_type: 'authorization_code',
      code: connection.code,
      code_verifier: connection.verifier,
      redirect_uri: REDIRECT_URI,
      client_id: connection.clientId,
    });
  }

  function refresh(connection: Consent, tokens: Tokens) {
    return request.post('/oauth2/token').type('form').send({
      grant_type: 'refresh_token',
      refresh_token: tokens.refresh_token,
      client_id: connection.clientId,
    });
  }

  async function selectItems(connection: Consent, items: string[]) {
    await database.query(
      'INSERT INTO public.oauth2_test_grant_items(grant_id, item_id) SELECT $1, unnest($2::text[])',
      [connection.grantId, items],
    );
  }

  function assertScoped(tokens: Tokens, connection: Consent, items: string) {
    expect(decodeJwt(tokens.access_token).grant_id).toBe(connection.grantId);
    const { 'x-hasura-allowed-roles': roles, ...claims } = tokenClaims(tokens);
    expect(Array.isArray(roles) ? [...roles].sort() : roles).toEqual([
      'editor',
      'me',
      'user',
    ]);
    expect(claims).toEqual({
      'x-hasura-default-role': 'user',
      'x-hasura-user-id': userId,
      'x-hasura-user-is-anonymous': 'false',
      'x-hasura-items': items,
      'x-hasura-oauth2-grant-id': connection.grantId,
      'x-hasura-oauth2-name': 'Claims user',
    });
  }

  function assertLegacy(tokens: Tokens) {
    expect(decodeJwt(tokens.access_token)).not.toHaveProperty('grant_id');
    const claims = tokenClaims(tokens);
    expect(claims['x-hasura-session-only']).toBe('Claims user');
    expect(claims['x-hasura-items']).toBe('{"a","b"}');
    expect(claims).not.toHaveProperty('x-hasura-oauth2-grant-id');
  }

  function userinfo(tokens: Tokens, method: 'get' | 'post') {
    return request[method]('/oauth2/userinfo').set(
      'Authorization',
      `Bearer ${tokens.access_token}`,
    );
  }

  async function assertUserinfoMatchesToken(tokens: Tokens) {
    const claims = tokenClaims(tokens);
    const items = claims['x-hasura-items'] as string;
    const expected = {
      ...claims,
      'x-hasura-user-is-anonymous': false,
      'x-hasura-items': JSON.parse(`[${items.slice(1, -1)}]`),
    };
    for (const method of ['get', 'post'] as const) {
      const response = await userinfo(tokens, method).expect(200);
      expect(response.body[NAMESPACE]).toEqual(expected);
    }
  }

  function introspect(connection: Consent, tokens: Tokens) {
    return request.post('/oauth2/introspect').type('form').send({
      token: tokens.access_token,
      client_id: connection.clientId,
      token_type_hint: 'access_token',
    });
  }

  async function assertUserinfoRecomputed(connection: Consent) {
    await selectItems(connection, ['b', 'not-a-membership']);
    const minted = await exchange(connection).expect(200);
    await assertUserinfoMatchesToken(minted.body);
    await database.query(
      'DELETE FROM public.oauth2_test_memberships WHERE user_id = $1 AND item_id = $2',
      [userId, 'b'],
    );
    const changed = await userinfo(minted.body, 'get').expect(200);
    expect(changed.body[NAMESPACE]['x-hasura-items']).toEqual([]);
    const refreshed = await refresh(connection, minted.body).expect(200);
    await assertUserinfoMatchesToken(refreshed.body);
  }

  it('recomputes narrowed userinfo claims for GET and POST', async () => {
    const connection = await consent();
    await assertUserinfoRecomputed(connection);
  });

  it('recomputes narrowed userinfo claims for a role-scoped GraphQL grant', async () => {
    const connection = await consent(
      'openid offline_access graphql:role:editor',
    );
    await assertUserinfoRecomputed(connection);
  });

  async function exchangeWithActiveAccess(
    connection: Consent,
  ): Promise<Tokens> {
    const minted = await exchange(connection).expect(200);
    const initial = await userinfo(minted.body, 'get').expect(200);
    expect(initial.body.sub).toBe(userId);
    const active = await introspect(connection, minted.body).expect(200);
    expect(active.body.active).toBe(true);
    return minted.body;
  }

  async function revokeAndAssertAccessEnded(
    connection: Consent,
    tokens: Tokens,
  ) {
    await request
      .post('/oauth2/revoke')
      .type('form')
      .send({ token: tokens.refresh_token, client_id: connection.clientId })
      .expect(200);
    for (const method of ['get', 'post'] as const) {
      const revoked = await userinfo(tokens, method).expect(401);
      expect(revoked.body.error).toBe('invalid_token');
    }
    const inactive = await introspect(connection, tokens).expect(200);
    expect(inactive.body).toEqual({ active: false });
  }

  it('rejects userinfo and deactivates introspection after revoke', async () => {
    const connection = await consent();
    const tokens = await exchangeWithActiveAccess(connection);
    await revokeAndAssertAccessEnded(connection, tokens);
  });

  it('rejects userinfo and deactivates introspection after revoking an identity-only grant', async () => {
    const connection = await consent('openid offline_access');
    const tokens = await exchangeWithActiveAccess(connection);
    await revokeAndAssertAccessEnded(connection, tokens);
  });

  it('rejects userinfo and deactivates introspection after revoke with the claims block unset', async () => {
    const connection = await consent('openid offline_access');
    const tokens = await exchangeWithActiveAccess(connection);
    await configure('');
    await revokeAndAssertAccessEnded(connection, tokens);
  });

  async function grantScopedClaimsAfter(
    claims: Parameters<typeof configure>[0],
  ): Promise<boolean> {
    const connection = await consent();
    await configure(claims);
    const login = await request
      .get('/oauth2/login')
      .query({ request_id: connection.requestId })
      .expect(200);
    return login.body.grantScopedClaims;
  }

  it('reports grantScopedClaims when a claim reads from the grant', async () => {
    expect(await grantScopedClaimsAfter(CLAIMS)).toBe(true);
    expect(
      await grantScopedClaimsAfter([{ key: 'grant-id', grantValue: 'id' }]),
    ).toBe(true);
  });

  it('does not report grantScopedClaims when no claim reads from the grant', async () => {
    expect(
      await grantScopedClaimsAfter([{ key: 'name', value: 'displayName' }]),
    ).toBe(false);
    expect(await grantScopedClaimsAfter([])).toBe(false);
    expect(await grantScopedClaimsAfter('')).toBe(false);
  });

  it('fails userinfo on a claims-query error without falling back', async () => {
    const connection = await consent();
    const minted = await exchange(connection).expect(200);
    await configure([
      { key: 'items', grantValue: 'missingRelationship[*].item_id' },
    ]);
    for (const method of ['get', 'post'] as const) {
      const failed = await userinfo(minted.body, method).expect(500);
      expect(failed.body.error).toBe('server_error');
      expect(failed.body).not.toHaveProperty([NAMESPACE]);
    }
  });

  it('narrows at mint and refresh, and recomputes after membership removal', async () => {
    const connection = await consent();
    await selectItems(connection, ['b', 'not-a-membership']);
    const minted = await exchange(connection).expect(200);
    assertScoped(minted.body, connection, '{"b"}');
    const refreshed = await refresh(connection, minted.body).expect(200);
    assertScoped(refreshed.body, connection, '{"b"}');
    await database.query(
      'DELETE FROM public.oauth2_test_memberships WHERE user_id = $1 AND item_id = $2',
      [userId, 'b'],
    );
    const narrowed = await refresh(connection, refreshed.body).expect(200);
    assertScoped(narrowed.body, connection, '{}');
  });

  it('keeps empty grants scoped instead of falling back to session claims', async () => {
    const connection = await consent();
    const minted = await exchange(connection).expect(200);
    assertScoped(minted.body, connection, '{}');
    await assertUserinfoMatchesToken(minted.body);
    const refreshed = await refresh(connection, minted.body).expect(200);
    assertScoped(refreshed.body, connection, '{}');
    await assertUserinfoMatchesToken(refreshed.body);
  });

  it('supports grant-only list and scalar entries without intersection', async () => {
    await configure([
      { key: 'items', grantValue: 'oauth2TestItems[*].item_id' },
      { key: 'oauth2-grant-id', grantValue: 'id' },
    ]);
    const connection = await consent();
    await selectItems(connection, ['not-a-membership']);
    const minted = await exchange(connection).expect(200);
    const claims = tokenClaims(minted.body);
    expect(claims['x-hasura-items']).toBe('{"not-a-membership"}');
    expect(claims['x-hasura-oauth2-grant-id']).toBe(connection.grantId);
    expect(claims).not.toHaveProperty('x-hasura-session-only');
    await assertUserinfoMatchesToken(minted.body);
  });

  it('keeps session claims with the block unset, including after disabling it', async () => {
    const connection = await consent();
    await configure('');
    const minted = await exchange(connection).expect(200);
    assertLegacy(minted.body);
    await configure(CLAIMS);
    const scoped = await refresh(connection, minted.body).expect(200);
    assertScoped(scoped.body, connection, '{}');
    await configure('');
    const restored = await userinfo(scoped.body, 'get').expect(200);
    expect(restored.body[NAMESPACE]['x-hasura-items']).toEqual(['a', 'b']);
    expect(restored.body[NAMESPACE]['x-hasura-session-only']).toBe(
      'Claims user',
    );
    expect(restored.body[NAMESPACE]).not.toHaveProperty(
      'x-hasura-oauth2-grant-id',
    );
    const legacy = await refresh(connection, scoped.body).expect(200);
    assertLegacy(legacy.body);
  });

  it('keeps session claims for NULL grant IDs at exchange and refresh', async () => {
    const connection = await consent();
    await database.query(
      'UPDATE auth.oauth2_auth_requests SET grant_id = NULL WHERE id = $1',
      [connection.requestId],
    );
    const minted = await exchange(connection).expect(200);
    assertLegacy(minted.body);
    const refreshed = await refresh(connection, minted.body).expect(200);
    assertLegacy(refreshed.body);
    const legacy = await userinfo(refreshed.body, 'post').expect(200);
    expect(legacy.body[NAMESPACE]['x-hasura-items']).toEqual(['a', 'b']);
    expect(legacy.body[NAMESPACE]['x-hasura-session-only']).toBe('Claims user');
  });

  async function assertFailsClosedThenRetries(connection: Consent) {
    await configure([
      { key: 'items', grantValue: 'missingRelationship[*].item_id' },
    ]);
    const failed = await exchange(connection).expect(500);
    expect(failed.body.error).toBe('server_error');
    expect(failed.body).not.toHaveProperty('access_token');
    await configure(CLAIMS);
    const minted = await exchange(connection).expect(200);
    await configure([
      { key: 'items', grantValue: 'missingRelationship[*].item_id' },
    ]);
    const failedRefresh = await refresh(connection, minted.body).expect(500);
    expect(failedRefresh.body.error).toBe('server_error');
    expect(failedRefresh.body).not.toHaveProperty('access_token');
    await configure(CLAIMS);
    const retried = await refresh(connection, minted.body).expect(200);
    expect(decodeJwt(retried.body.access_token).grant_id).toBe(
      connection.grantId,
    );
  }

  it('fails closed on a broken claims relationship and allows a retry', async () => {
    const connection = await consent();
    await assertFailsClosedThenRetries(connection);
  });

  it('fails closed on a broken claims relationship for identity-only grants', async () => {
    const connection = await consent('openid offline_access');
    await assertFailsClosedThenRetries(connection);
  });

  it('checks identity-only grants without adding the Hasura namespace', async () => {
    const connection = await consent('openid offline_access');
    const minted = await exchange(connection).expect(200);
    const refreshed = await refresh(connection, minted.body).expect(200);
    for (const tokens of [minted.body, refreshed.body]) {
      const claims = decodeJwt(tokens.access_token);
      expect(claims.grant_id).toBe(connection.grantId);
      expect(claims).not.toHaveProperty([NAMESPACE]);
      expect(decodeJwt(tokens.id_token)).not.toHaveProperty('grant_id');
    }
  });
});
