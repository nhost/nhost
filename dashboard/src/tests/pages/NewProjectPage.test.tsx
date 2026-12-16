import { HttpResponse } from 'msw';
import { setupServer } from 'msw/node';
import { vi } from 'vitest';
import NewProjectPage from '@/pages/orgs/[orgSlug]/projects/new';
import {
  mockApplication,
  mockMatchMediaValue,
  mockOrganization,
  mockOrganizations,
  mockRouter,
} from '@/tests/mocks';
import nhostGraphQLLink from '@/tests/msw/mocks/graphql/nhostGraphQLLink';
import { prefetchNewAppQuery } from '@/tests/msw/mocks/graphql/prefetchNewAppQuery';
import tokenQuery from '@/tests/msw/mocks/rest/tokenQuery';
import {
  act,
  createGraphqlMockResolver,
  queryClient,
  render,
  screen,
  TestUserEvent,
  waitFor,
} from '@/tests/testUtils';
import { ApplicationStatus } from '@/types/application';

vi.mock('next/router', () => ({
  useRouter: () => mockRouter,
}));

const server = setupServer(tokenQuery, prefetchNewAppQuery);
const getCurrentPosition = vi.fn<Geolocation['getCurrentPosition']>();

function resolveVirginiaLocation(index = 0) {
  const [success] = getCurrentPosition.mock.calls[index];
  act(() => {
    success({
      coords: { latitude: 38.9, longitude: -77.4 },
    } as GeolocationPosition);
  });
}

function renderPage({
  isFree = false,
  desiredState = ApplicationStatus.Live,
} = {}) {
  const org = {
    ...mockOrganization,
    plan: {
      ...mockOrganization.plan,
      isFree,
      name: isFree ? 'Free' : 'Pro',
      slaLevel: null,
    },
    apps: [{ ...mockApplication, __typename: 'apps', desiredState }],
  };
  server.use(
    nhostGraphQLLink.query('getOrganizations', () =>
      HttpResponse.json({
        data: { organizations: [mockOrganizations[0], org] },
      }),
    ),
  );
  render(<NewProjectPage />);
}

beforeAll(() => {
  vi.stubEnv('NEXT_PUBLIC_NHOST_PLATFORM', 'true');
  vi.stubGlobal('matchMedia', mockMatchMediaValue);
  vi.stubGlobal(
    'navigator',
    Object.create(navigator, {
      geolocation: { value: { getCurrentPosition } },
    }),
  );
  server.listen({ onUnhandledRequest: 'error' });
});

beforeEach(() => {
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(null);
});

afterEach(() => {
  vi.restoreAllMocks();
  server.resetHandlers();
  queryClient.clear();
  vi.clearAllMocks();
  sessionStorage.removeItem('newProjectSubdomain');
});

afterAll(() => {
  server.close();
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
});

it('ignores a stale location after a manual pick but accepts a new request', async () => {
  const user = new TestUserEvent();
  renderPage();
  const locate = await screen.findByRole('button', { name: 'Closest to me' });
  const frankfurt = screen.getByRole('radio', { name: /Frankfurt/ });

  await user.click(locate);
  await user.click(frankfurt);
  expect(locate).toBeEnabled();

  await user.click(locate);
  resolveVirginiaLocation();
  expect(frankfurt).toBeChecked();
  expect(locate).toBeDisabled();

  resolveVirginiaLocation(1);
  expect(screen.getByRole('radio', { name: /N. Virginia/ })).toBeChecked();
  expect(locate).toBeEnabled();
});

it('disables Cancel and ignores pending location results during creation', async () => {
  const user = new TestUserEvent();
  const insert = createGraphqlMockResolver('insertOrgApplication', 'mutation');
  server.use(insert.handler);
  renderPage();
  await user.type(
    await screen.findByRole('textbox', { name: 'Project name' }),
    'New project',
  );
  const frankfurt = screen.getByRole('radio', { name: /Frankfurt/ });
  await user.click(frankfurt);
  await user.click(screen.getByRole('button', { name: 'Closest to me' }));
  await user.click(screen.getByRole('button', { name: 'Create project' }));
  await waitFor(() => expect(insert.handler.isUsed).toBe(true));

  resolveVirginiaLocation();
  expect(frankfurt).toBeChecked();
  expect(screen.getByRole('button', { name: 'Cancel' })).toBeDisabled();

  insert.resolve({
    insertApp: {
      id: 'new-id',
      name: 'New project',
      slug: 'new-project',
      subdomain: 'new-subdomain',
    },
  });
  await waitFor(() => expect(mockRouter.push).toHaveBeenCalledOnce());
});
