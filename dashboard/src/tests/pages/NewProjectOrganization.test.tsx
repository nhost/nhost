import { ApolloClient, ApolloProvider, InMemoryCache } from '@apollo/client';
import { setupServer } from 'msw/node';
import { vi } from 'vitest';
import {
  GetOrganizationsDocument,
  PrefetchNewAppDocument,
  Sla_Level_Enum,
} from '@/generated/graphql';
import NewProjectPage from '@/pages/orgs/[orgSlug]/projects/new';
import {
  mockMatchMediaValue,
  mockOrganization,
  mockRouter,
  mockSession,
} from '@/tests/mocks';
import tokenQuery from '@/tests/msw/mocks/rest/tokenQuery';
import {
  createGraphqlMockResolver,
  render,
  screen,
  TestUserEvent,
  waitFor,
} from '@/tests/testUtils';

vi.mock('next/router', () => ({ useRouter: () => mockRouter }));

const server = setupServer(tokenQuery);
const routeOrg = {
  ...mockOrganization,
  plan: { ...mockOrganization.plan, slaLevel: Sla_Level_Enum.None },
  apps: [],
};
const otherOrg = { ...routeOrg, id: 'other', slug: 'other', name: 'Other' };

beforeAll(() => {
  vi.stubEnv('NEXT_PUBLIC_NHOST_PLATFORM', 'true');
  vi.stubGlobal('matchMedia', mockMatchMediaValue);
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(null);
  server.listen({ onUnhandledRequest: 'error' });
});

afterEach(() => {
  server.resetHandlers();
  vi.clearAllMocks();
});

afterAll(() => {
  server.close();
  vi.restoreAllMocks();
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
});

function renderWithStaleOrganizations() {
  const refresh = createGraphqlMockResolver('getOrganizations', 'query');
  server.use(refresh.handler);

  const cache = new InMemoryCache();
  cache.writeQuery({
    query: GetOrganizationsDocument,
    variables: { userId: mockSession.user?.id },
    data: { organizations: [otherOrg] },
  });
  // Regions are ready so only the membership refresh can block the form.
  cache.writeQuery({
    query: PrefetchNewAppDocument,
    data: { regions: [], plans: [] },
  });
  const client = new ApolloClient({
    cache,
    uri: 'https://local.graphql.local.nhost.run/v1',
  });
  render(
    <ApolloProvider client={client}>
      <NewProjectPage />
    </ApolloProvider>,
  );
  return refresh;
}

it('waits for the route organization instead of using the first cached organization', async () => {
  const refresh = renderWithStaleOrganizations();
  await waitFor(() => expect(refresh.handler.isUsed).toBe(true));
  expect(screen.getByText('Loading organization...')).toBeVisible();
  expect(screen.queryByLabelText('Project name')).not.toBeInTheDocument();

  refresh.resolve({ organizations: [otherOrg, routeOrg] });
  const user = new TestUserEvent();
  await user.click(await screen.findByRole('button', { name: 'Cancel' }));
  expect(mockRouter.push).toHaveBeenCalledWith(
    `/orgs/${routeOrg.slug}/projects`,
  );
});

it('keeps the form unavailable if the refreshed list still lacks the route organization', async () => {
  const refresh = renderWithStaleOrganizations();
  refresh.resolve({ organizations: [otherOrg] });
  expect(await screen.findByText('Organization error')).toBeVisible();
  expect(screen.queryByLabelText('Project name')).not.toBeInTheDocument();
});
