import { HttpResponse, http } from 'msw';
import { setupServer } from 'msw/node';
import { useRouter } from 'next/router';
import { vi } from 'vitest';
import { mockRouter } from '@/tests/mocks';
import tokenQuery from '@/tests/msw/mocks/rest/tokenQuery';
import { act, fireEvent, queryClient, render, screen } from '@/tests/testUtils';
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
  ['an HTML response', () => HttpResponse.html('<html>Proxy page</html>')],
  ['a missing version', () => HttpResponse.json({})],
  ['a non-string version', () => HttpResponse.json({ version: 2 })],
] as const)(
  'shows a connection error on %s and recovers on retry',
  async (_, fail) => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const checkConnectivity = vi
      .fn()
      .mockImplementationOnce(fail)
      .mockImplementation(() => HttpResponse.json({ version: 'v2' }));
    server.use(http.get(endpoint, checkConnectivity));

    render(<LocalDashboardGuard>Local page</LocalDashboardGuard>);
    expect(
      await screen.findByRole('heading', { name: 'Error Connecting' }),
    ).toBeVisible();
    expect(screen.queryByText('Local page')).not.toBeInTheDocument();
    expect(checkConnectivity).toHaveBeenCalledTimes(1);

    await act(() => vi.advanceTimersByTimeAsync(5000));
    expect(await screen.findByText('Local page')).toBeVisible();
    expect(checkConnectivity).toHaveBeenCalledTimes(2);
    expect(mockRouter.push).not.toHaveBeenCalled();
  },
);

it('detects an outage on window focus and restores the page on retry', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  const checkConnectivity = vi
    .fn()
    .mockImplementationOnce(() => HttpResponse.json({ version: 'v2' }))
    .mockImplementationOnce(() => HttpResponse.error())
    .mockImplementation(() => HttpResponse.json({ version: 'v2' }));
  server.use(http.get(endpoint, checkConnectivity));

  render(<LocalDashboardGuard>Local page</LocalDashboardGuard>);
  expect(await screen.findByText('Local page')).toBeVisible();
  await act(() => vi.advanceTimersByTimeAsync(5000));
  expect(checkConnectivity).toHaveBeenCalledTimes(1);

  fireEvent.focus(window);
  expect(
    await screen.findByRole('heading', { name: 'Error Connecting' }),
  ).toBeVisible();
  expect(screen.queryByText('Local page')).not.toBeInTheDocument();

  await act(() => vi.advanceTimersByTimeAsync(5000));
  expect(await screen.findByText('Local page')).toBeVisible();
  expect(checkConnectivity).toHaveBeenCalledTimes(3);
});
