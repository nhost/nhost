// End-to-end integration tests for the generic OIDC provider against a real
// Dex identity provider (see build/dev/docker/docker-compose.yaml and
// build/dev/docker/oidc/). These cover browser and ID-token authentication,
// issuer-bound identities, and explicit account linking.
import { afterAll, beforeAll, describe, expect, it } from 'bun:test';
import { Client } from 'pg';

import { ENV } from '../../src/env';
import {
  AUTH_OIDC_BASE_URL,
  authenticateWithDexIdToken,
  CLIENT_URL,
  completeCallback,
  completeLinkFlow,
  DEX_ISSUER,
  driveDexLogin,
  exchangeCode,
  generatePKCE,
  getEmailPasswordSession,
  oidcFetch,
  signInWithDex,
  startBrowserFlow,
  startLinkFlow,
  waitForStack,
} from './dex-flow';

const PASSWORD = 'Password123!';
const ALICE = { login: 'alice@oidc.local', password: PASSWORD };
const BOB = { login: 'bob@oidc.local', password: PASSWORD };
const CAROL = { login: 'carol@oidc.local', password: PASSWORD };
const DAVE = { login: 'dave@oidc.local', password: PASSWORD };
const LINK_BASE_EMAIL = 'oidc-link-base@example.com';
const LINK_OTHER_EMAIL = 'oidc-link-other@example.com';
const STACK_READY_TIMEOUT_MS = 90_000;

// Every email this suite can create, so a repeated run starts from a clean slate.
const MANAGED_EMAILS = [
  ALICE.login,
  BOB.login,
  CAROL.login,
  DAVE.login,
  LINK_BASE_EMAIL,
  LINK_OTHER_EMAIL,
];

const oidcIdentities = async (client: Client, userId: string) =>
  client.query(
    `SELECT provider_id, provider_user_id, issuer FROM auth.user_providers
     WHERE user_id = $1 AND provider_id LIKE 'oidc:%'`,
    [userId],
  );

describe('oidc/dex', () => {
  let client: Client;
  let connected = false;
  let aliceUserId: string;

  beforeAll(async () => {
    await waitForStack(STACK_READY_TIMEOUT_MS);

    client = new Client({ connectionString: ENV.HASURA_GRAPHQL_DATABASE_URL });
    await client.connect();
    connected = true;
    // Deleting the users cascades to their identities and refresh tokens.
    await client.query(`DELETE FROM auth.users WHERE email = ANY($1)`, [
      MANAGED_EMAILS,
    ]);
  }, STACK_READY_TIMEOUT_MS + 10_000);

  afterAll(async () => {
    if (!connected) return;

    try {
      await client.query(`DELETE FROM auth.users WHERE email = ANY($1)`, [
        MANAGED_EMAILS,
      ]);
    } finally {
      await client.end();
    }
  });

  it('signs up through Dex with PKCE and preserves SDK signup options', async () => {
    const { session, authorizeUrl } = await signInWithDex('dex', ALICE, {
      flow: 'signup',
      state: 'app-state-1',
      displayName: 'Zoë 李',
      allowedRoles: ['user', 'editor'],
      defaultRole: 'editor',
      metadata: { team: 'R&D', timezone: 'Europe/Warsaw' },
    });

    // Upstream PKCE and nonce are presented to the IdP.
    const authorize = new URL(authorizeUrl);
    expect(authorize.origin).toBe(new URL(DEX_ISSUER).origin);
    expect(authorize.searchParams.get('code_challenge_method')).toBe('S256');
    expect(authorize.searchParams.get('code_challenge')).toBeTruthy();
    expect(authorize.searchParams.get('nonce')).toBeTruthy();
    // The client secret must never appear in the browser-visible authorize URL.
    expect(authorizeUrl).not.toContain('test-secret');

    // A real Nhost session is issued for the IdP user.
    expect(session.accessToken).toBeTruthy();
    expect(session.refreshToken).toBeTruthy();
    expect(session.user.email).toBe(ALICE.login);
    expect(session.user.displayName).toBe('Zoë 李');
    expect(session.user.roles.slice().sort()).toEqual(['editor', 'user']);
    expect(session.user.defaultRole).toBe('editor');
    expect(session.user.metadata).toEqual({
      team: 'R&D',
      timezone: 'Europe/Warsaw',
    });

    // The access token subject is the persisted Nhost user.
    const payload = JSON.parse(
      Buffer.from(session.accessToken.split('.')[1], 'base64url').toString(),
    );
    expect(payload.sub).toBe(session.user.id);

    aliceUserId = session.user.id;

    // The identity is persisted and bound to the real Dex issuer.
    const { rows } = await oidcIdentities(client, aliceUserId);
    expect(rows).toHaveLength(1);
    expect(rows[0].provider_id).toBe('oidc:dex');
    expect(rows[0].issuer).toBe(DEX_ISSUER);
    // provider_user_id is the issuer-bound SHA-256 identity key, not the raw sub.
    expect(rows[0].provider_user_id).toMatch(/^[0-9a-f]{64}$/);
  });

  it('resolves the same Nhost user on a repeat sign-in', async () => {
    const { session } = await signInWithDex('dex', ALICE);
    expect(session.user.id).toBe(aliceUserId);

    const users = await client.query(
      `SELECT id FROM auth.users WHERE email = $1`,
      [ALICE.login],
    );
    expect(users.rows).toHaveLength(1);

    const { rows } = await oidcIdentities(client, aliceUserId);
    expect(rows).toHaveLength(1);
  });

  it('enforces PKCE on the Nhost code exchange and single use', async () => {
    const pkce = generatePKCE();
    const { authorizeUrl, cookie } = await startBrowserFlow('dex', {
      codeChallenge: pkce.challenge,
    });
    const callbackUrl = await driveDexLogin(authorizeUrl, ALICE);
    const callback = await completeCallback(callbackUrl, cookie);
    const code = callback.params?.get('code');
    if (!code) {
      throw new Error('Callback did not return an Nhost authorization code');
    }

    // Wrong verifier is rejected, leaving the code usable.
    const wrong = await exchangeCode(code, generatePKCE().verifier);
    expect(wrong.status).toBe(400);
    expect(wrong.session).toBeNull();

    // Correct verifier yields the same user.
    const right = await exchangeCode(code, pkce.verifier);
    expect(right.status).toBe(200);
    expect(right.session?.user.id).toBe(aliceUserId);

    // The authorization code cannot be replayed.
    const replay = await exchangeCode(code, pkce.verifier);
    expect(replay.status).toBe(400);
    expect(replay.session).toBeNull();
  });

  it('links a Dex identity using the initiating session and PKCE verifier', async () => {
    const base = await getEmailPasswordSession(LINK_BASE_EMAIL, PASSWORD);
    const other = await getEmailPasswordSession(LINK_OTHER_EMAIL, PASSWORD);

    const { authorizeUrl, verifier } = await startLinkFlow(
      'dex',
      base.accessToken,
      'link-state',
    );
    expect(authorizeUrl).not.toContain(base.accessToken);
    const callbackUrl = await driveDexLogin(authorizeUrl, BOB);
    const callback = await completeCallback(callbackUrl);

    expect(callback.status).toBe(302);
    expect(callback.location?.startsWith(CLIENT_URL)).toBe(true);
    expect(callback.params?.get('code')).toBeNull();
    expect(callback.params?.get('error')).toBeNull();
    expect(callback.params?.get('state')).toBe('link-state');
    const code = callback.params?.get('linkCode');
    if (!code) {
      throw new Error('Callback did not return a link code');
    }

    expect((await oidcIdentities(client, base.user.id)).rows).toHaveLength(0);
    expect((await exchangeCode(code, verifier)).status).toBe(400);
    expect(await completeLinkFlow('dex', '', code, verifier)).toBe(401);

    const wrongUser = await completeLinkFlow(
      'dex',
      other.accessToken,
      code,
      verifier,
    );
    expect(wrongUser).toBe(400);
    expect((await oidcIdentities(client, other.user.id)).rows).toHaveLength(0);

    const wrongVerifier = await completeLinkFlow(
      'dex',
      base.accessToken,
      code,
      generatePKCE().verifier,
    );
    expect(wrongVerifier).toBe(400);

    const attempts = await Promise.all([
      completeLinkFlow('dex', base.accessToken, code, verifier),
      completeLinkFlow('dex', base.accessToken, code, verifier),
    ]);
    expect(attempts.sort()).toEqual([200, 400]);

    // The Bob identity is attached to the existing user, bound to the issuer.
    const { rows } = await oidcIdentities(client, base.user.id);
    expect(rows).toHaveLength(1);
    expect(rows[0].provider_id).toBe('oidc:dex');
    expect(rows[0].issuer).toBe(DEX_ISSUER);

    // No standalone user was created for the IdP email.
    const bob = await client.query(
      `SELECT id FROM auth.users WHERE email = $1`,
      [BOB.login],
    );
    expect(bob.rows).toHaveLength(0);

    const { session } = await signInWithDex('dex', BOB);
    expect(session.user.id).toBe(base.user.id);
  });

  it('signs up and signs in with ID tokens issued by Dex', async () => {
    const signup = await authenticateWithDexIdToken(DAVE, 'signup');
    expect(signup.user.email).toBe(DAVE.login);
    expect(signup.accessToken).toBeTruthy();
    expect(signup.refreshToken).toBeTruthy();

    const signin = await authenticateWithDexIdToken(DAVE, 'signin');
    expect(signin.user.id).toBe(signup.user.id);
    expect(signin.accessToken).toBeTruthy();
    expect(signin.refreshToken).toBeTruthy();

    const { rows } = await oidcIdentities(client, signup.user.id);
    expect(rows).toHaveLength(1);
    expect(rows[0].provider_id).toBe('oidc:dex');
    expect(rows[0].issuer).toBe(DEX_ISSUER);
  });

  it('does not silently merge a Dex identity into a same-email account', async () => {
    // An email/password account already owns carol@oidc.local.
    const existing = await getEmailPasswordSession(CAROL.login, PASSWORD);

    const pkce = generatePKCE();
    const { authorizeUrl, cookie } = await startBrowserFlow('dex', {
      codeChallenge: pkce.challenge,
    });
    const callbackUrl = await driveDexLogin(authorizeUrl, CAROL);
    const callback = await completeCallback(callbackUrl, cookie);

    // The flow is rejected: an error redirect, never an Nhost session code.
    expect(callback.status).toBe(302);
    expect(callback.location?.startsWith(CLIENT_URL)).toBe(true);
    expect(callback.params?.get('error')).toBeTruthy();
    expect(callback.params?.get('code')).toBeNull();

    // The pre-existing account is untouched and gained no OIDC identity.
    const users = await client.query(
      `SELECT id FROM auth.users WHERE email = $1`,
      [CAROL.login],
    );
    expect(users.rows).toHaveLength(1);
    expect(users.rows[0].id).toBe(existing.user.id);

    const { rows } = await oidcIdentities(client, existing.user.id);
    expect(rows).toHaveLength(0);
  });

  it('rejects a tampered state at the callback with no session', async () => {
    const pkce = generatePKCE();
    const { authorizeUrl, cookie } = await startBrowserFlow('dex', {
      codeChallenge: pkce.challenge,
    });
    const callbackUrl = await driveDexLogin(authorizeUrl, ALICE);

    const tampered = new URL(callbackUrl);
    tampered.searchParams.set('state', 'not-a-valid-signed-state');
    const res = await oidcFetch(tampered, { headers: { Cookie: cookie } });

    expect(res.status).toBe(400);
    const body = (await res.json()) as { error: string };
    expect(body.error).toBe('invalid-state');
  });

  it('redirects discovery failures to the app without starting authorization', async () => {
    const pkce = generatePKCE();
    const url = new URL('/signin/oidc/dexwrongissuer', AUTH_OIDC_BASE_URL);
    url.searchParams.set('codeChallenge', pkce.challenge);

    const res = await oidcFetch(url);
    // Discovery sees a different issuer than configured, so no flow can start.
    expect(res.status).toBe(302);
    const location = new URL(res.headers.get('location') ?? '');
    expect(location.origin).toBe(CLIENT_URL);
    expect(location.searchParams.get('error')).toBe('oauth-provider-error');
    expect(res.headers.has('set-cookie')).toBe(false);
  });

  it('redirects unknown providers to the disabled-endpoint error', async () => {
    const pkce = generatePKCE();
    const url = new URL('/signin/oidc/doesnotexist', AUTH_OIDC_BASE_URL);
    url.searchParams.set('codeChallenge', pkce.challenge);

    const res = await oidcFetch(url);
    expect(res.status).toBe(302);
    expect(res.headers.get('location')).toContain('error=disabled-endpoint');
  });
});
