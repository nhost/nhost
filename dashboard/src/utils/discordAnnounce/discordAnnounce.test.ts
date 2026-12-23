import { MAX_DISCORD_CONTENT_LENGTH } from './constants';
import discordAnnounce from './discordAnnounce';

const mocks = vi.hoisted(() => ({
  refreshSession: vi.fn(),
  fetch: vi.fn(),
}));

vi.mock('@/utils/nhost', () => ({
  nhost: { refreshSession: mocks.refreshSession },
}));

describe('discordAnnounce', () => {
  beforeEach(() => {
    vi.stubEnv('NEXT_PUBLIC_NHOST_PLATFORM', 'true');
    vi.stubGlobal('fetch', mocks.fetch);
    mocks.refreshSession.mockResolvedValue({ accessToken: 'access-token' });
  });

  afterEach(() => {
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
    vi.resetAllMocks();
  });

  it('sends the content to the dashboard API with the access token', async () => {
    await discordAnnounce('Something failed');

    expect(mocks.fetch).toHaveBeenCalledExactlyOnceWith(
      '/api/discord-announce',
      {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          Authorization: 'Bearer access-token',
        },
        body: JSON.stringify({ content: 'Something failed' }),
      },
    );
  });

  it('truncates content over the limit', async () => {
    await discordAnnounce('a'.repeat(MAX_DISCORD_CONTENT_LENGTH + 1));

    const { body } = mocks.fetch.mock.calls[0][1];
    expect(JSON.parse(body).content).toHaveLength(MAX_DISCORD_CONTENT_LENGTH);
  });

  it('sends nothing without a session', async () => {
    mocks.refreshSession.mockResolvedValue(null);

    await discordAnnounce('Something failed');

    expect(mocks.fetch).not.toHaveBeenCalled();
  });

  it('sends nothing outside the Nhost platform', async () => {
    vi.stubEnv('NEXT_PUBLIC_NHOST_PLATFORM', 'false');

    await discordAnnounce('Something failed');

    expect(mocks.fetch).not.toHaveBeenCalled();
  });
});
