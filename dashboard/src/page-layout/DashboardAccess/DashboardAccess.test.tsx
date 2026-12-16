import { HttpResponse, http } from 'msw';
import { setupServer } from 'msw/node';
import { vi } from 'vitest';
import { mockRouter } from '@/tests/mocks';
import { getOrganizations } from '@/tests/msw/mocks/graphql/getOrganizationQuery';
import tokenQuery from '@/tests/msw/mocks/rest/tokenQuery';
import { queryClient, render, screen } from '@/tests/testUtils';
import DashboardAccess from './DashboardAccess';

const checkConnectivity = vi.fn(() => HttpResponse.json({ version: 'v2' }));
const server = setupServer(
  tokenQuery,
  getOrganizations,
  http.get('*/v1/version', checkConnectivity),
);

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
afterEach(() => {
  vi.unstubAllEnvs();
  vi.clearAllMocks();
  queryClient.clear();
});
afterAll(() => server.close());

it('renders a signed-in platform page without probing the local backend', async () => {
  vi.stubEnv('NEXT_PUBLIC_NHOST_PLATFORM', 'true');
  render(<DashboardAccess>Hosted page</DashboardAccess>);
  expect(await screen.findByText('Hosted page')).toBeVisible();
  expect(checkConnectivity).not.toHaveBeenCalled();
  expect(mockRouter.push).not.toHaveBeenCalled();
});

it('redirects a local dashboard entry to the local project instead of sign-in', async () => {
  vi.stubEnv('NEXT_PUBLIC_NHOST_PLATFORM', 'false');
  render(<DashboardAccess>Hosted page</DashboardAccess>);
  expect(mockRouter.push).toHaveBeenCalledWith('/orgs/local/projects/local');
  expect(mockRouter.push).not.toHaveBeenCalledWith('/signin');
  expect(screen.queryByText('Hosted page')).not.toBeInTheDocument();
});
