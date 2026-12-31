import {
  afterEach,
  beforeEach,
  describe,
  expect,
  jest,
  test,
} from '@jest/globals';
import { createClient, createServerClient } from '../../nhost';
import { MemoryStorage } from '../../session/storageBackend';

function toBase64Url(str: string): string {
  const bytes = new TextEncoder().encode(str);
  const binaryString = Array.from(bytes, (b) => String.fromCharCode(b)).join(
    '',
  );
  return btoa(binaryString)
    .replace(/\+/g, '-')
    .replace(/\//g, '_')
    .replace(/=+$/, '');
}

function createJWT(payload: Record<string, unknown>): string {
  const header = toBase64Url(JSON.stringify({ alg: 'HS256', typ: 'JWT' }));
  const body = toBase64Url(JSON.stringify(payload));
  const signature = toBase64Url('fake-signature');
  return `${header}.${body}.${signature}`;
}

const userId = 'db477732-48fa-4289-b694-2886a646b6eb';

function createSession(accessToken: string) {
  return {
    accessToken,
    accessTokenExpiresIn: 900,
    refreshTokenId: '2c35b6f3-c4b9-48e3-978a-d4d0f1d42e24',
    refreshToken: 'a1b2c3d4-c4b9-48e3-978a-d4d0f1d42e24',
  };
}

function createAccessToken(expSeconds: number): string {
  return createJWT({
    sub: userId,
    iat: expSeconds - 900,
    exp: expSeconds,
    iss: 'hasura-auth',
    'https://hasura.io/jwt/claims': {
      'x-hasura-user-id': userId,
      'x-hasura-default-role': 'user',
      'x-hasura-allowed-roles': '{user}',
    },
  });
}

const nowSeconds = Math.floor(Date.now() / 1000);
const expiredAccessToken = createAccessToken(nowSeconds - 60);
const refreshedAccessToken = createAccessToken(nowSeconds + 900);

// A recursive refresh never resolves (it deadlocks on navigator.locks or loops
// forever without one), so race the request against a short timer to fail
// with a clear message instead of jest's generic timeout.
async function withinTimeout<T>(promise: Promise<T>, ms = 1000): Promise<T> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const timeout = new Promise<never>((_, reject) => {
    timer = setTimeout(
      () => reject(new Error(`request did not complete within ${ms}ms`)),
      ms,
    );
  });
  try {
    return await Promise.race([promise, timeout]);
  } finally {
    clearTimeout(timer);
  }
}

const mockFetch = jest.fn<typeof fetch>();
const originalFetch = global.fetch;

describe('session refresh middleware', () => {
  beforeEach(() => {
    mockFetch.mockReset();
    mockFetch.mockImplementation(async (input, init) => {
      if (String(input).endsWith('/token') && init?.method === 'POST') {
        return new Response(
          JSON.stringify(createSession(refreshedAccessToken)),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        );
      }
      return new Response(JSON.stringify({ ok: true }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    });
    global.fetch = mockFetch;
  });

  afterEach(() => {
    global.fetch = originalFetch;
  });

  test.each([
    {
      name: 'default /v1 url',
      options: { subdomain: 'local', region: 'local' },
    },
    {
      name: 'custom url without /v1',
      options: { authUrl: 'https://auth.example.com' },
    },
    {
      name: 'custom base path',
      options: { authUrl: 'https://example.com/auth' },
    },
    {
      name: 'custom url with trailing slash',
      options: { authUrl: 'https://auth.example.com/' },
    },
  ])('refreshes exactly once with $name', async ({ options }) => {
    const nhost = createClient({
      ...options,
      functionsUrl: 'https://functions.example.com',
    });
    nhost.sessionStorage.set(createSession(expiredAccessToken));

    const res = await withinTimeout(nhost.functions.fetch('/hello'));
    expect(res.status).toBe(200);

    const tokenUrl = `${nhost.auth.baseURL}/token`;
    const tokenCalls = mockFetch.mock.calls.filter(
      ([url]) => String(url) === tokenUrl,
    );
    expect(tokenCalls).toHaveLength(1);

    const [, functionInit] = mockFetch.mock.calls.find(
      ([url]) => String(url) === 'https://functions.example.com/hello',
    ) ?? [undefined, undefined];
    expect(new Headers(functionInit?.headers).get('Authorization')).toBe(
      `Bearer ${refreshedAccessToken}`,
    );
  });

  test('signs out locally and propagates the original network error', async () => {
    const nhost = createClient();
    const session = createSession(refreshedAccessToken);
    nhost.sessionStorage.set(session);
    const onChange = jest.fn();
    nhost.sessionStorage.onChange(onChange);
    const offline = new TypeError('offline');
    mockFetch.mockRejectedValue(offline);

    await expect(
      nhost.auth.signOut({ refreshToken: session.refreshToken }),
    ).rejects.toBe(offline);

    expect(nhost.getUserSession()).toBeNull();
    expect(onChange).toHaveBeenCalledTimes(1);
    expect(onChange).toHaveBeenCalledWith(null);
  });

  test.each([200, 500])('signs out locally on HTTP %i', async (status) => {
    const nhost = createClient();
    const session = createSession(refreshedAccessToken);
    nhost.sessionStorage.set(session);
    mockFetch.mockResolvedValue(new Response('{}', { status }));

    const result = nhost.auth.signOut({ refreshToken: session.refreshToken });
    if (status === 200) {
      await expect(result).resolves.toMatchObject({ status });
    } else {
      await expect(result).rejects.toMatchObject({ status });
    }
    expect(nhost.getUserSession()).toBeNull();
  });

  test('an in-flight refresh cannot undo offline sign-out', async () => {
    const nhost = createClient();
    const session = createSession(expiredAccessToken);
    nhost.sessionStorage.set(session);
    const offline = new TypeError('offline');
    const started = Promise.withResolvers<void>();
    const rotation = Promise.withResolvers<Response>();
    mockFetch.mockImplementationOnce(() => {
      started.resolve();
      return rotation.promise;
    });
    mockFetch.mockRejectedValueOnce(offline);
    const loading = nhost.functions.fetch('/hello');
    await withinTimeout(started.promise);
    await expect(
      nhost.auth.signOut({ refreshToken: session.refreshToken }),
    ).rejects.toBe(offline);
    expect(nhost.getUserSession()).toBeNull();
    rotation.resolve(
      Response.json({
        ...createSession(refreshedAccessToken),
        refreshToken: 'rotated',
        user: { id: userId },
      }),
    );
    await withinTimeout(loading);
    expect(nhost.getUserSession()).toBeNull();
    expect(mockFetch).toHaveBeenCalledTimes(3);
    expect(
      new Headers(mockFetch.mock.calls[2]?.[1]?.headers).has('Authorization'),
    ).toBe(false);
  });

  test('does not rotate the token being revoked on single-session sign-out', async () => {
    const nhost = createClient();
    const session = createSession(expiredAccessToken);
    nhost.sessionStorage.set(session);
    await nhost.auth.signOut({ refreshToken: session.refreshToken });
    expect(mockFetch).toHaveBeenCalledTimes(1);
    expect(mockFetch.mock.calls[0]?.[0]).toBe(`${nhost.auth.baseURL}/signout`);
    expect(nhost.getUserSession()).toBeNull();
  });

  test('signs out the same session after automatic refresh rotates its token', async () => {
    const nhost = createClient({ authUrl: 'https://example.com/auth' });
    const session = createSession(expiredAccessToken);
    nhost.sessionStorage.set(session);
    const rotated = {
      ...createSession(refreshedAccessToken),
      refreshToken: 'rotated',
    };
    const offline = new TypeError('offline');
    mockFetch
      .mockResolvedValueOnce(Response.json(rotated))
      .mockRejectedValue(offline);

    await expect(nhost.auth.signOut({ all: true })).rejects.toBe(offline);

    expect(mockFetch.mock.calls.map(([url]) => url)).toEqual([
      'https://example.com/auth/token',
      'https://example.com/auth/signout',
    ]);
    expect(nhost.getUserSession()).toBeNull();
  });

  test('preserves a replacement session installed while refresh is pending', async () => {
    const nhost = createClient();
    const session = createSession(refreshedAccessToken);
    nhost.sessionStorage.set(session);
    const replacement = {
      ...session,
      refreshTokenId: 'new-id',
      refreshToken: 'new-token',
    };
    const result = nhost.auth.signOut({ all: true });
    nhost.sessionStorage.set(replacement);

    await expect(result).rejects.toThrow('Session changed before sign-out');
    expect(mockFetch).not.toHaveBeenCalled();
    expect(nhost.getUserSession()).toMatchObject(replacement);
  });

  test('a late sign-out response does not clear a new server-client session', async () => {
    const nhost = createServerClient({ storage: new MemoryStorage() });
    const session = createSession(refreshedAccessToken);
    nhost.sessionStorage.set(session);

    const result = nhost.auth.signOut({ refreshToken: session.refreshToken });
    nhost.sessionStorage.set({
      ...session,
      refreshTokenId: 'new-id',
      refreshToken: 'new-token',
    });

    await expect(result).resolves.toMatchObject({ status: 200 });
    expect(nhost.getUserSession()?.refreshTokenId).toBe('new-id');
  });

  test('does not sign out a different session when given a stale refresh token', async () => {
    const nhost = createClient();
    const session = createSession(refreshedAccessToken);
    nhost.sessionStorage.set(session);
    const offline = new TypeError('offline');
    mockFetch.mockRejectedValue(offline);

    await expect(
      nhost.auth.signOut({ refreshToken: 'old-token' }),
    ).rejects.toBe(offline);
    expect(nhost.getUserSession()).toMatchObject(session);
  });

  test('a function named signout does not end the Auth session', async () => {
    const nhost = createClient();
    const session = createSession(refreshedAccessToken);
    nhost.sessionStorage.set(session);
    const offline = new TypeError('offline');
    mockFetch.mockRejectedValue(offline);

    await expect(nhost.functions.post('/signout', {})).rejects.toBe(offline);
    expect(nhost.getUserSession()).toMatchObject(session);
  });

  test('skips refresh when Authorization is explicitly set', async () => {
    const nhost = createClient({
      authUrl: 'https://auth.example.com',
      functionsUrl: 'https://functions.example.com',
    });
    nhost.sessionStorage.set(createSession(expiredAccessToken));

    await withinTimeout(
      nhost.functions.fetch('/hello', {
        headers: { Authorization: 'Bearer explicit' },
      }),
    );

    expect(mockFetch).toHaveBeenCalledTimes(1);
    const [url, init] = mockFetch.mock.calls[0] ?? [];
    expect(String(url)).toBe('https://functions.example.com/hello');
    expect(new Headers(init?.headers).get('Authorization')).toBe(
      'Bearer explicit',
    );
  });
});
