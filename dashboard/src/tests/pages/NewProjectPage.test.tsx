import { HttpResponse } from 'msw';
import { setupServer } from 'msw/node';
import { toast } from 'react-hot-toast';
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
  isInaccessible,
  queryClient,
  render,
  screen,
  TestUserEvent,
  waitFor,
  within,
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
  vi.mocked(mockRouter.push).mockResolvedValue(true);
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

it('requires a nonblank name and an available region', async () => {
  const user = new TestUserEvent();
  renderPage();
  const name = await screen.findByRole('textbox', { name: 'Project name' });
  const submit = screen.getByRole('button', { name: 'Create project' });
  const regions = within(screen.getByRole('radiogroup', { name: 'Region' }));

  await user.type(name, 'My project');
  expect(submit).toBeDisabled();
  expect(regions.getByRole('radio', { name: /London/ })).toBeDisabled();
  await user.click(regions.getByRole('radio', { name: /Frankfurt/ }));
  expect(submit).toBeEnabled();
  await user.clear(name);
  await user.type(name, '   ');
  expect(submit).toBeDisabled();
});

it('keeps focus off rotating pins while allowing a pointer to select a region', async () => {
  // The globe only renders pins after it receives a nonzero layout size.
  vi.spyOn(window, 'ResizeObserver').mockImplementation(
    class {
      disconnect = vi.fn();
      unobserve = vi.fn();
      observe: ResizeObserver['observe'];

      constructor(callback: ResizeObserverCallback) {
        this.observe = (target) => {
          Object.defineProperties(target, {
            clientWidth: { value: 500 },
            clientHeight: { value: 500 },
          });
          callback([], this);
        };
      }
    },
  );

  const user = new TestUserEvent();
  renderPage();
  const pin = await screen.findByLabelText('Frankfurt, Germany');
  expect(isInaccessible(pin)).toBe(true);
  expect(pin.tabIndex).toBe(-1);
  expect(screen.getAllByRole('radiogroup')).toHaveLength(1);
  const locate = screen.getByRole('button', { name: 'Closest to me' });
  expect(locate.tabIndex).toBe(0);

  const card = screen.getByRole('radio', { name: /Frankfurt/ });
  card.focus();
  await user.click(pin);
  expect(card).toBeChecked();
  expect(card).toHaveFocus();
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
  const loadingToast = vi.spyOn(toast, 'loading');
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
  expect(loadingToast).not.toHaveBeenCalled();
  expect(
    screen.getByRole('button', { name: 'Create project' }),
  ).toHaveAttribute('data-loading', 'true');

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

it('blocks duplicate names regardless of case and surrounding spaces until corrected', async () => {
  const user = new TestUserEvent();
  renderPage();
  const name = await screen.findByRole('textbox', { name: 'Project name' });
  const submit = screen.getByRole('button', { name: 'Create project' });
  await user.click(screen.getByRole('radio', { name: /Frankfurt/ }));
  await user.type(name, `  ${mockApplication.name.toUpperCase()}  `);

  expect(name).toBeInvalid();
  expect(name).toHaveAccessibleDescription(/already a project called/i);
  expect(submit).toBeDisabled();

  await user.clear(name);
  await user.type(name, 'Another project');
  expect(name).toBeValid();
  expect(submit).toBeEnabled();
});

it('replaces the form with project and upgrade links for a free org with a live project', async () => {
  renderPage({ isFree: true });
  expect(
    await screen.findByRole('heading', { name: /project limit is reached/i }),
  ).toBeVisible();
  expect(
    screen.queryByRole('textbox', { name: 'Project name' }),
  ).not.toBeInTheDocument();
  expect(
    screen.getByRole('link', { name: mockApplication.name }),
  ).toHaveAttribute(
    'href',
    `/orgs/${mockOrganization.slug}/projects/${mockApplication.subdomain}`,
  );
  expect(
    screen.getByRole('link', { name: 'Upgrade organization' }),
  ).toHaveAttribute(
    'href',
    `/orgs/${mockOrganization.slug}/billing?openUpgradeModal=true`,
  );
});

it('allows a free org with only a paused project to create another project', async () => {
  renderPage({ isFree: true, desiredState: ApplicationStatus.Paused });
  expect(
    await screen.findByRole('textbox', { name: 'Project name' }),
  ).toBeEnabled();
});

async function submitProject() {
  const user = new TestUserEvent();
  renderPage();
  await user.type(
    await screen.findByRole('textbox', { name: 'Project name' }),
    'New project',
  );
  await user.click(screen.getByRole('radio', { name: /Frankfurt/ }));
  await user.click(screen.getByRole('button', { name: 'Create project' }));
}

it('shows region errors inline and lets the user correct the selection', async () => {
  server.use(
    nhostGraphQLLink.mutation('insertOrgApplication', () =>
      HttpResponse.json({
        errors: [
          { message: 'Selected region is not permitted in this organization' },
        ],
      }),
    ),
  );

  await submitProject();

  expect(await screen.findByRole('alert')).toHaveTextContent(
    'The selected region is not available for this organization. Choose a different region.',
  );
  expect(screen.getByRole('button', { name: 'Create project' })).toBeEnabled();
  expect(screen.getByRole('button', { name: 'Cancel' })).toBeEnabled();
  expect(mockRouter.push).not.toHaveBeenCalled();

  const user = new TestUserEvent();
  await user.click(screen.getByRole('radio', { name: /N. Virginia/ }));
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
});

it('stops loading when the insert returns no project', async () => {
  server.use(
    nhostGraphQLLink.mutation('insertOrgApplication', () =>
      HttpResponse.json({ data: { insertApp: null } }),
    ),
  );

  await submitProject();

  expect(await screen.findByRole('alert')).toHaveTextContent(
    'An error occurred while creating the project. Please try again.',
  );
  expect(screen.getByRole('button', { name: 'Create project' })).toBeEnabled();
  expect(mockRouter.push).not.toHaveBeenCalled();
});

function mockSuccessfulInsert() {
  const insert = vi.fn();
  server.use(
    nhostGraphQLLink.mutation('insertOrgApplication', ({ variables }) => {
      insert(variables.app);
      return HttpResponse.json({
        data: {
          insertApp: {
            id: 'new-id',
            name: 'New project',
            slug: 'new-project',
            subdomain: 'new-subdomain',
            __typename: 'apps',
          },
        },
      });
    }),
  );
  return insert;
}

it('offers a link instead of another insert when navigation is cancelled', async () => {
  vi.mocked(mockRouter.push).mockResolvedValueOnce(false);
  const insert = mockSuccessfulInsert();

  await submitProject();

  expect(
    await screen.findByRole('link', { name: 'Open project' }),
  ).toHaveAttribute(
    'href',
    `/orgs/${mockOrganization.slug}/projects/new-subdomain`,
  );
  expect(
    screen.queryByRole('button', { name: 'Create project' }),
  ).not.toBeInTheDocument();
  expect(insert).toHaveBeenCalledOnce();
});

it('creates a project in the current paid org and opens it with the provisioning marker', async () => {
  const successToast = vi.spyOn(toast, 'success');
  const insert = mockSuccessfulInsert();

  await submitProject();

  await waitFor(() => {
    expect(mockRouter.push).toHaveBeenCalledWith(
      `/orgs/${mockOrganization.slug}/projects/new-subdomain`,
    );
  });
  expect(insert).toHaveBeenCalledWith({
    name: 'New project',
    slug: 'new-project',
    organizationID: mockOrganization.id,
    regionId: 'dd6f8e01-35a9-4ba6-8dc6-ed972f2db93c',
  });
  expect(successToast).not.toHaveBeenCalled();
  expect(sessionStorage.getItem('newProjectSubdomain')).toBe('new-subdomain');
});
