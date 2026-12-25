import { HttpResponse } from 'msw';
import { setupServer } from 'msw/node';
import { useRouter } from 'next/router';
import { vi } from 'vitest';
import LogsPage from '@/pages/orgs/[orgSlug]/projects/[appSubdomain]/logs';
import { mockApplication, mockRouter } from '@/tests/mocks';
import nhostGraphQLLink from '@/tests/msw/mocks/graphql/nhostGraphQLLink';
import tokenQuery from '@/tests/msw/mocks/rest/tokenQuery';
import {
  mockScrollIntoViewAndPointerCapture,
  render,
  screen,
  TestUserEvent,
  waitFor,
} from '@/tests/testUtils';

vi.mock('next/router', () => ({ useRouter: vi.fn() }));
vi.mock('@/features/orgs/projects/hooks/useProject', () => ({
  useProject: () => ({ project: mockApplication }),
}));

const queriedServices: string[] = [];
const server = setupServer(
  tokenQuery,
  nhostGraphQLLink.query('getServiceLabelValues', () =>
    HttpResponse.json({
      data: { getServiceLabelValues: ['postgres', 'run-api'] },
    }),
  ),
  nhostGraphQLLink.query('getProjectLogs', ({ variables }) => {
    queriedServices.push(variables.service);
    return HttpResponse.json({ data: { logs: [] } });
  }),
);

function setRoute(service?: string, isReady = true) {
  vi.mocked(useRouter).mockReturnValue({
    ...mockRouter,
    isReady,
    pathname: '/orgs/[orgSlug]/projects/[appSubdomain]/logs',
    query: { ...mockRouter.query, ...(service && { service }) },
  });
}

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
beforeEach(() => {
  mockScrollIntoViewAndPointerCapture();
  vi.stubEnv('NEXT_PUBLIC_NHOST_PLATFORM', 'true');
});
afterEach(() => {
  queriedServices.length = 0;
  vi.unstubAllEnvs();
  vi.clearAllMocks();
});
afterAll(() => server.close());

describe('Logs service links', () => {
  it('only requests the linked service, even before it has appeared in recent labels', async () => {
    setRoute(undefined, false);
    const { rerender } = render(<LogsPage />);
    expect(queriedServices).toEqual([]);
    setRoute('run-valkey');
    rerender(<LogsPage />);
    expect(
      await screen.findByText('There are no logs for the selected period.'),
    ).toBeInTheDocument();
    expect(screen.getByTestId('ServicePicker')).toHaveTextContent('run-valkey');
    expect(queriedServices).toEqual(['run-valkey']);

    setRoute('run-api');
    rerender(<LogsPage />);
    await waitFor(() => {
      expect(screen.getByTestId('ServicePicker')).toHaveTextContent('run-api');
      expect(queriedServices).toEqual(['run-valkey', 'run-api']);
    });
  });

  it('keeps the URL in sync with the picker and restores the unfiltered route', async () => {
    setRoute();
    const user = new TestUserEvent();
    const { rerender } = render(<LogsPage />);
    await screen.findByText('There are no logs for the selected period.');
    const picker = screen.getByTestId('ServicePicker');
    expect(picker).toHaveTextContent('All Services');
    expect(queriedServices).toEqual(['']);
    await user.click(picker);
    await user.click(await screen.findByRole('option', { name: 'run-api' }));
    expect(mockRouter.replace).toHaveBeenCalledWith(
      expect.objectContaining({
        query: { ...mockRouter.query, service: 'run-api' },
      }),
      undefined,
      { scroll: false, shallow: true },
    );
    setRoute('run-api');
    rerender(<LogsPage />);
    await waitFor(() => expect(queriedServices).toEqual(['', 'run-api']));
    await user.click(picker);
    await user.click(
      await screen.findByRole('option', { name: 'All Services' }),
    );
    expect(mockRouter.replace).toHaveBeenLastCalledWith(
      expect.objectContaining({ query: mockRouter.query }),
      undefined,
      { scroll: false, shallow: true },
    );
  });
});
