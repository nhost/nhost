import { HttpResponse, http } from 'msw';
import { setupServer } from 'msw/node';
import { useRouter } from 'next/router';
import { vi } from 'vitest';
import { mockRouter } from '@/tests/mocks';
import tokenQuery from '@/tests/msw/mocks/rest/tokenQuery';
import { act, queryClient, render, screen } from '@/tests/testUtils';
import LocalDashboardGuard from './LocalDashboardGuard';

vi.mock('next/router', () => ({ useRouter: vi.fn() }));

const endpoint = 'https://hasura.example.test/v1/version';
const server = setupServer(tokenQuery);

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
beforeEach(() => {
  vi.stubEnv('NEXT_PUBLIC_NHOST_HASURA_API_URL', 'https://hasura.example.test');
  vi.mocked(useRouter).mockReturnValue({
    ...mockRouter,
    query: { orgSlug: 'local', appSubdomain: 'local' },
    asPath: '/orgs/local/projects/local/database',
  });
});
afterEach(() => {
  queryClient.clear();
  server.resetHandlers();
  vi.useRealTimers();
  vi.unstubAllEnvs();
  vi.clearAllMocks();
});
afterAll(() => server.close());

it.each([
  ['HTTP failure', () => new HttpResponse(null, { status: 503 })],
  ['network failure', () => HttpResponse.error()],
] as const)(
  'shows a connection error on %s and recovers on retry',
  async (_, fail) => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const checkHealth = vi
      .fn()
      .mockImplementationOnce(fail)
      .mockImplementation(() => HttpResponse.json({ version: 'v2' }));
    server.use(http.get(endpoint, checkHealth));

    render(<LocalDashboardGuard>Local page</LocalDashboardGuard>);
    expect(
      await screen.findByRole('heading', { name: 'Error Connecting' }),
    ).toBeVisible();
    expect(screen.queryByText('Local page')).not.toBeInTheDocument();
    expect(checkHealth).toHaveBeenCalledTimes(1);

    await act(() => vi.advanceTimersByTimeAsync(5000));
    expect(await screen.findByText('Local page')).toBeVisible();
    expect(checkHealth).toHaveBeenCalledTimes(2);
    expect(mockRouter.push).not.toHaveBeenCalled();
  },
);
