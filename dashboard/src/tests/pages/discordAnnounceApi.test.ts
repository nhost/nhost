import { HttpResponse, http } from 'msw';
import { setupServer } from 'msw/node';
import type { NextApiRequest, NextApiResponse } from 'next';
import handler from '@/pages/api/discord-announce';
import { MAX_DISCORD_CONTENT_LENGTH } from '@/utils/discordAnnounce/constants';

const AUTH_URL = 'https://auth.test/v1';
const WEBHOOK_URL = 'https://discord.test/api/webhooks/1/secret-token';

const discordMessages: Array<{ content: string; allowed_mentions: unknown }> =
  [];

const server = setupServer(
  // The token names the user, so each test gets its own rate limit.
  http.get(`${AUTH_URL}/user`, ({ request }) => {
    const token = request.headers.get('Authorization')?.replace('Bearer ', '');

    return token === 'invalid'
      ? HttpResponse.json({ message: 'unauthorized' }, { status: 401 })
      : HttpResponse.json({ id: token });
  }),
  http.post(WEBHOOK_URL, async ({ request }) => {
    discordMessages.push(
      (await request.json()) as (typeof discordMessages)[number],
    );

    return new HttpResponse(null, { status: 204 });
  }),
);

async function callApi({
  method = 'POST',
  token,
  body = { content: 'Something failed' },
}: {
  method?: string;
  token?: string;
  body?: unknown;
}) {
  const res = {
    setHeader: vi.fn().mockReturnThis(),
    status: vi.fn().mockReturnThis(),
    end: vi.fn().mockReturnThis(),
  };

  await handler(
    {
      method,
      headers: token ? { authorization: `Bearer ${token}` } : {},
      body,
    } as NextApiRequest,
    res as unknown as NextApiResponse,
  );

  return res.status.mock.calls[0][0];
}

describe('/api/discord-announce', () => {
  beforeAll(() => {
    server.listen({ onUnhandledRequest: 'error' });
  });

  beforeEach(() => {
    vi.stubEnv('NEXT_PUBLIC_NHOST_AUTH_URL', AUTH_URL);
    vi.stubEnv('DISCORD_LOGGING_WEBHOOK_URL', WEBHOOK_URL);
  });

  afterEach(() => {
    server.resetHandlers();
    discordMessages.length = 0;
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  afterAll(() => {
    server.close();
  });

  it('forwards the message of a signed-in user as inert text', async () => {
    const status = await callApi({
      token: 'user-1',
      body: { content: '@everyone ``` [click](https://evil.test)' },
    });

    expect(status).toBe(204);
    expect(discordMessages).toEqual([
      expect.objectContaining({
        content:
          "User user-1\n```\n@everyone ''' [click](https://evil.test)\n```",
        allowed_mentions: { parse: [] },
      }),
    ]);
  });

  it.each([
    ['a request without a token', { token: undefined }, 401],
    ['an invalid token', { token: 'invalid' }, 401],
    ['another method', { token: 'user-2', method: 'GET' }, 405],
    ['a missing body', { token: 'user-2', body: '' }, 400],
    ['empty content', { token: 'user-2', body: { content: ' ' } }, 400],
    [
      'content over the limit',
      {
        token: 'user-2',
        body: { content: 'a'.repeat(MAX_DISCORD_CONTENT_LENGTH + 1) },
      },
      400,
    ],
  ])('rejects %s', async (_, request, expectedStatus) => {
    expect(await callApi(request)).toBe(expectedStatus);
    expect(discordMessages).toHaveLength(0);
  });

  it('limits how many messages each user can send', async () => {
    for (let i = 0; i < 5; i += 1) {
      expect(await callApi({ token: 'user-3' })).toBe(204);
    }

    expect(await callApi({ token: 'user-3' })).toBe(429);
    expect(await callApi({ token: 'user-4' })).toBe(204);
    expect(discordMessages).toHaveLength(6);
  });

  it.each([
    ['warns on the Nhost platform', 'true', 1],
    ['stays silent outside the Nhost platform', 'false', 0],
  ])(
    'sends nothing and %s when no webhook is configured',
    async (_, platform, expectedWarnings) => {
      const consoleWarn = vi.spyOn(console, 'warn').mockReturnValue();
      vi.stubEnv('NEXT_PUBLIC_NHOST_PLATFORM', platform);
      vi.stubEnv('DISCORD_LOGGING_WEBHOOK_URL', '');

      expect(await callApi({ token: 'user-5' })).toBe(204);
      expect(discordMessages).toHaveLength(0);
      expect(consoleWarn).toHaveBeenCalledTimes(expectedWarnings);
    },
  );

  it('reports a Discord failure without logging the webhook URL', async () => {
    const consoleError = vi.spyOn(console, 'error').mockReturnValue();
    server.use(
      http.post(WEBHOOK_URL, () => new HttpResponse(null, { status: 500 })),
    );

    expect(await callApi({ token: 'user-6' })).toBe(502);
    expect(JSON.stringify(consoleError.mock.calls)).not.toContain(
      'secret-token',
    );
  });

  it('redacts a malformed webhook URL from the logged error', async () => {
    const consoleError = vi.spyOn(console, 'error').mockReturnValue();
    vi.stubEnv('DISCORD_LOGGING_WEBHOOK_URL', `"${WEBHOOK_URL}"`);
    // MSW resolves unparseable URLs against jsdom's location, which the server
    // does not have.
    vi.stubGlobal('location', undefined);

    expect(await callApi({ token: 'user-8' })).toBe(502);
    expect(consoleError).toHaveBeenCalledExactlyOnceWith(
      'Failed to announce on Discord:',
      expect.stringContaining('<redacted>'),
    );
    expect(JSON.stringify(consoleError.mock.calls)).not.toContain(
      'secret-token',
    );
  });

  it('reports an Auth outage as a server error', async () => {
    vi.spyOn(console, 'error').mockReturnValue();
    server.use(
      http.get(`${AUTH_URL}/user`, () =>
        HttpResponse.json({ message: 'down' }, { status: 503 }),
      ),
    );

    expect(await callApi({ token: 'user-7' })).toBe(502);
    expect(discordMessages).toHaveLength(0);
  });
});
