import { HttpResponse, http } from 'msw';
import { setupServer } from 'msw/node';
import { toast } from 'react-hot-toast';
import { mockMatchMediaValue, mockRouter, mockSession } from '@/tests/mocks';
import nhostGraphQLLink from '@/tests/msw/mocks/graphql/nhostGraphQLLink';
import {
  render,
  screen,
  TestUserEvent,
  waitFor,
  within,
} from '@/tests/testUtils';
import SessionsSettings from './SessionsSettings';

Object.defineProperty(window, 'matchMedia', {
  writable: true,
  value: vi.fn().mockImplementation(mockMatchMediaValue),
});

const server = setupServer();

const currentSessionId = mockSession.refreshTokenId;
const otherSessionId = '7d0f0c1e-5b4a-4c55-9f3a-2a1b6c8d9e01';
const expiresAt = new Date(Date.now() + 24 * 60 * 60 * 1000).toISOString();

const getUserSessions = nhostGraphQLLink.query('GetUserSessions', () =>
  HttpResponse.json({
    data: {
      sessions: [
        {
          id: otherSessionId,
          createdAt: new Date(Date.now() - 60 * 60 * 1000).toISOString(),
          expiresAt,
        },
        {
          id: currentSessionId,
          createdAt: new Date(Date.now() - 2 * 60 * 60 * 1000).toISOString(),
          expiresAt,
        },
      ],
    },
  }),
);

describe('SessionsSettings', () => {
  beforeAll(() => server.listen());
  beforeEach(() => {
    vi.mocked(mockRouter.push).mockClear();
  });
  afterEach(() => {
    server.resetHandlers();
    toast.remove();
  });
  afterAll(() => server.close());

  it('offers sign out for this browser and delete for the other session', async () => {
    server.use(getUserSessions);
    render(<SessionsSettings />);

    const rows = await screen.findAllByRole('row');
    expect(rows[0]).toHaveTextContent('This browser');
    expect(
      within(rows[0]).getByRole('button', { name: 'Sign out' }),
    ).toBeInTheDocument();
    expect(
      within(rows[0]).queryByRole('button', { name: 'Delete session' }),
    ).not.toBeInTheDocument();
    expect(rows[1]).toHaveTextContent('Other session');
    expect(
      within(rows[1]).getByRole('button', { name: 'Delete session' }),
    ).toBeInTheDocument();
    expect(
      within(rows[1]).queryByRole('button', { name: 'Sign out' }),
    ).not.toBeInTheDocument();
  });

  it('signs this browser out', async () => {
    let signedOutRefreshToken: string | undefined;
    server.use(
      getUserSessions,
      http.post(
        'https://local.auth.local.nhost.run/v1/signout',
        async ({ request }) => {
          const body = (await request.json()) as { refreshToken?: string };
          signedOutRefreshToken = body.refreshToken;
          return new HttpResponse(null, { status: 204 });
        },
      ),
    );
    render(<SessionsSettings />);

    const user = new TestUserEvent();
    await user.click(await screen.findByRole('button', { name: 'Sign out' }));

    await waitFor(() => {
      expect(signedOutRefreshToken).toBe(mockSession.refreshToken);
    });
    expect(mockRouter.push).toHaveBeenCalledWith('/signin');
  });

  it('deletes another session by its id', async () => {
    server.use(
      getUserSessions,
      nhostGraphQLLink.mutation('DeleteUserSession', ({ variables }) => {
        expect(variables).toEqual({ id: otherSessionId });
        return HttpResponse.json({
          data: { deleteAuthRefreshToken: { id: otherSessionId } },
        });
      }),
    );
    render(<SessionsSettings />);

    const user = new TestUserEvent();
    await user.click(
      await screen.findByRole('button', { name: 'Delete session' }),
    );

    expect(await screen.findByText('Session deleted.')).toBeInTheDocument();
  });

  it('deletes the other sessions and keeps this one', async () => {
    server.use(
      getUserSessions,
      nhostGraphQLLink.mutation('DeleteOtherUserSessions', ({ variables }) => {
        expect(variables).toEqual({ currentSessionId });
        return HttpResponse.json({
          data: { deleteAuthRefreshTokens: { affected_rows: 1 } },
        });
      }),
    );
    render(<SessionsSettings />);

    const user = new TestUserEvent();
    await user.click(
      await screen.findByRole('button', { name: 'Delete other sessions' }),
    );
    const dialog = await screen.findByRole('alertdialog');
    await user.click(within(dialog).getByRole('button', { name: 'Delete' }));

    expect(
      await screen.findByText('Other sessions deleted.'),
    ).toBeInTheDocument();
    await waitFor(() => {
      expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
    });
  });
});
