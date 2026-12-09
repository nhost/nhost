import { HttpResponse, http } from 'msw';
import { setupServer } from 'msw/node';
import { useState } from 'react';
import { mockMatchMediaValue, mockSession } from '@/tests/mocks';
import nhostGraphQLLink from '@/tests/msw/mocks/graphql/nhostGraphQLLink';
import { render, screen, TestUserEvent, waitFor } from '@/tests/testUtils';
import { useElevation } from './useElevation';

Object.defineProperty(window, 'matchMedia', {
  writable: true,
  value: vi.fn().mockImplementation(mockMatchMediaValue),
});

// startAuthentication wraps the browser WebAuthn API, which jsdom can't drive.
vi.mock('@simplewebauthn/browser', () => ({
  startAuthentication: vi.fn().mockResolvedValue({ id: 'test-credential' }),
}));

const AUTH_URL = 'https://local.auth.local.nhost.run/v1';

const server = setupServer();

function passkeyElevation(refreshTokenId: string) {
  return [
    http.get(`${AUTH_URL}/elevate`, () =>
      HttpResponse.json({ elevationRequired: true, methods: ['webauthn'] }),
    ),
    http.post(`${AUTH_URL}/elevate/webauthn`, () => HttpResponse.json({})),
    http.post(`${AUTH_URL}/elevate/webauthn/verify`, () =>
      HttpResponse.json({ session: { ...mockSession, refreshTokenId } }),
    ),
  ];
}

function RequestElevation() {
  const { requestElevation } = useElevation();
  const [result, setResult] = useState('idle');

  return (
    <button
      type="button"
      onClick={async () => setResult(String(await requestElevation()))}
    >
      {result}
    </button>
  );
}

describe('ElevationProvider', () => {
  beforeAll(() => server.listen());
  afterEach(() => server.resetHandlers());
  afterAll(() => server.close());

  it('deletes the session that elevation replaced', async () => {
    const deletedSessionIds: unknown[] = [];
    server.use(
      ...passkeyElevation('5f1c2d3e-4b5a-4c6d-8e7f-901a2b3c4d5e'),
      nhostGraphQLLink.mutation('DeleteUserSession', ({ variables }) => {
        deletedSessionIds.push(variables.id);
        return HttpResponse.json({
          data: { deleteAuthRefreshToken: { id: variables.id } },
        });
      }),
    );
    render(<RequestElevation />);

    const user = new TestUserEvent();
    await user.click(screen.getByRole('button', { name: 'idle' }));

    expect(
      await screen.findByRole('button', { name: 'true' }),
    ).toBeInTheDocument();
    await waitFor(() => {
      expect(deletedSessionIds).toEqual([mockSession.refreshTokenId]);
    });
  });

  it('deletes no session when elevation keeps the same session', async () => {
    let deleteRequests = 0;
    server.use(
      ...passkeyElevation(mockSession.refreshTokenId),
      nhostGraphQLLink.mutation('DeleteUserSession', () => {
        deleteRequests += 1;
        return HttpResponse.json({ data: { deleteAuthRefreshToken: null } });
      }),
    );
    render(<RequestElevation />);

    const user = new TestUserEvent();
    await user.click(screen.getByRole('button', { name: 'idle' }));

    expect(
      await screen.findByRole('button', { name: 'true' }),
    ).toBeInTheDocument();
    expect(deleteRequests).toBe(0);
  });
});
