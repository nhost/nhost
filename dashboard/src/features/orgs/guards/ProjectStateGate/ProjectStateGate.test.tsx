import { setupServer } from 'msw/node';
import { useEffect, useState } from 'react';
import { vi } from 'vitest';
import type { ApplicationProvisioningProps } from '@/features/orgs/projects/common/components/ApplicationProvisioning/ApplicationProvisioning';
import {
  getProjectQuery,
  getProjectStateQuery,
} from '@/tests/msw/mocks/graphql/getProjectQuery';
import tokenQuery from '@/tests/msw/mocks/rest/tokenQuery';
import {
  queryClient,
  render,
  screen,
  TestUserEvent,
  waitFor,
} from '@/tests/testUtils';
import { ApplicationStatus } from '@/types/application';
import ProjectStateGate from './ProjectStateGate';

const mocks = vi.hoisted(() => ({
  useRouter: vi.fn(),
  push: vi.fn(),
  useAppPausedReason: vi.fn(),
}));

vi.mock('next/router', () => ({
  useRouter: mocks.useRouter,
}));

vi.mock('@/features/orgs/projects/common/hooks/useAppPausedReason', () => ({
  useAppPausedReason: mocks.useAppPausedReason,
}));

vi.mock(
  '@/features/orgs/projects/common/components/ApplicationProvisioning',
  () => ({
    ApplicationProvisioning: ({
      ready,
      onFinished,
    }: ApplicationProvisioningProps) =>
      ready ? (
        <button type="button" onClick={onFinished}>
          Finish provisioning
        </button>
      ) : (
        <div>Application Provisioning</div>
      ),
  }),
);

vi.mock(
  '@/features/orgs/projects/common/components/ApplicationUnknown',
  () => ({
    ApplicationUnknown: () => (
      <div data-testid="appUnknown">Application Unknown</div>
    ),
  }),
);

const getUseRouterObject = (
  route: string = '/orgs/[orgSlug]/projects/[appSubdomain]',
) => ({
  basePath: '',
  pathname: '/orgs/xyz/projects/test-project',
  route,
  asPath: '/orgs/xyz/projects/test-project',
  isLocaleDomain: false,
  isReady: true,
  isPreview: false,
  query: {
    orgSlug: 'xyz',
    appSubdomain: 'test-project',
  },
  push: mocks.push,
  replace: vi.fn(),
  reload: vi.fn(),
  back: vi.fn(),
  prefetch: vi.fn(),
  beforePopState: vi.fn(),
  events: {
    on: vi.fn(),
    off: vi.fn(),
    emit: vi.fn(),
  },
  isFallback: false,
});

function TestComponent() {
  return (
    <ProjectStateGate>
      <h1>Application content</h1>
    </ProjectStateGate>
  );
}

let statefulChildMountCount = 0;

function StatefulChild() {
  const [count, setCount] = useState(0);

  useEffect(() => {
    statefulChildMountCount += 1;
  }, []);

  return (
    <button type="button" onClick={() => setCount((value) => value + 1)}>
      {count}
    </button>
  );
}

const server = setupServer(tokenQuery);

describe('ProjectStateGate', () => {
  beforeAll(() => {
    process.env.NEXT_PUBLIC_NHOST_PLATFORM = 'true';
    process.env.NEXT_PUBLIC_ENV = 'production';
    server.listen();
  });

  beforeEach(() => {
    server.resetHandlers();
    statefulChildMountCount = 0;
    mocks.useAppPausedReason.mockReturnValue({
      isLocked: false,
      lockedReason: '',
      freeAndLiveProjectsNumberExceeded: false,
      loading: false,
    });
  });

  afterEach(() => {
    sessionStorage.removeItem('newProjectSubdomain');
    queryClient.clear();
    mocks.useRouter.mockRestore();
    mocks.push.mockRestore();
    vi.restoreAllMocks();
  });

  it('should render the nothing when the state is empty', async () => {
    mocks.useRouter.mockImplementation(() => getUseRouterObject());
    server.use(getProjectQuery);
    server.use(getProjectStateQuery([{ stateId: ApplicationStatus.Empty }]));
    render(<TestComponent />);
    expect(screen.queryByText('Application content')).not.toBeInTheDocument();
  });

  it('waits for provisioning to finish before revealing a newly live project', async () => {
    mocks.useRouter.mockImplementation(() => getUseRouterObject());
    server.use(getProjectQuery);
    server.use(
      getProjectStateQuery([{ stateId: ApplicationStatus.Provisioning }]),
    );
    render(<TestComponent />);
    expect(
      await screen.findByText('Application Provisioning'),
    ).toBeInTheDocument();
    expect(screen.queryByText('Application content')).not.toBeInTheDocument();

    server.use(getProjectStateQuery([{ stateId: ApplicationStatus.Live }]));
    await queryClient.refetchQueries({ queryKey: ['projectWithState'] });

    const finish = await screen.findByRole('button', {
      name: 'Finish provisioning',
    });
    expect(screen.queryByText('Application content')).not.toBeInTheDocument();

    const user = new TestUserEvent();
    await user.click(finish);
    expect(screen.getByText('Application content')).toBeVisible();
    expect(finish).not.toBeInTheDocument();
  });

  it('clears the creation marker when the first status response is already live', async () => {
    mocks.useRouter.mockImplementation(() => getUseRouterObject());
    sessionStorage.setItem('newProjectSubdomain', 'test-project');
    server.use(
      getProjectQuery,
      getProjectStateQuery([{ stateId: ApplicationStatus.Live }]),
    );

    render(<TestComponent />);

    expect(
      await screen.findByRole('button', { name: 'Finish provisioning' }),
    ).toBeVisible();
    expect(sessionStorage.getItem('newProjectSubdomain')).toBeNull();
  });

  it('should render the application in pausing state with overlay', async () => {
    mocks.useRouter.mockImplementation(() =>
      getUseRouterObject(
        '/orgs/[orgSlug]/projects/[appSubdomain]/graphql/console',
      ),
    );
    server.use(getProjectQuery);
    server.use(getProjectStateQuery([{ stateId: ApplicationStatus.Pausing }]));
    render(<TestComponent />);
    expect(screen.queryByText('Application content')).not.toBeInTheDocument();
    expect(
      await screen.findByText('Project is pausing...'),
    ).toBeInTheDocument();
  });

  it('should render the application in unpausing state with overlay', async () => {
    mocks.useRouter.mockImplementation(() =>
      getUseRouterObject(
        '/orgs/[orgSlug]/projects/[appSubdomain]/graphql/console',
      ),
    );
    server.use(getProjectQuery);
    server.use(
      getProjectStateQuery([{ stateId: ApplicationStatus.Unpausing }]),
    );
    render(<TestComponent />);
    expect(screen.queryByText('Application content')).not.toBeInTheDocument();
    expect(
      await screen.findByText('Project is waking up...'),
    ).toBeInTheDocument();
  });

  it('should render the application in paused state with overlay', async () => {
    mocks.useRouter.mockImplementation(() =>
      getUseRouterObject(
        '/orgs/[orgSlug]/projects/[appSubdomain]/graphql/console',
      ),
    );
    server.use(getProjectQuery);
    server.use(
      getProjectStateQuery([{ stateId: ApplicationStatus.Paused }], {
        desiredState: ApplicationStatus.Paused,
      }),
    );
    render(<TestComponent />);
    expect(screen.queryByText('Application content')).not.toBeInTheDocument();
    expect(
      await screen.findByText(
        'This project is paused. Unpause to make this available.',
      ),
    ).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Wake up' })).toBeEnabled();
    expect(
      screen.queryByText(/Only 1 free project can be active at a time/),
    ).not.toBeInTheDocument();
  });

  it('should show the free project limit message when the limit is exceeded', async () => {
    mocks.useRouter.mockImplementation(() =>
      getUseRouterObject(
        '/orgs/[orgSlug]/projects/[appSubdomain]/graphql/console',
      ),
    );
    mocks.useAppPausedReason.mockReturnValue({
      isLocked: false,
      lockedReason: '',
      freeAndLiveProjectsNumberExceeded: true,
      loading: false,
    });
    server.use(getProjectQuery);
    server.use(
      getProjectStateQuery([{ stateId: ApplicationStatus.Paused }], {
        desiredState: ApplicationStatus.Paused,
      }),
    );

    render(<TestComponent />);

    expect(
      await screen.findByText(/Only 1 free project can be active at a time/),
    ).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Wake up' })).toBeEnabled();
  });

  it('should render the application when the state is updating', async () => {
    mocks.useRouter.mockImplementation(() => getUseRouterObject());
    server.use(getProjectQuery);
    server.use(getProjectStateQuery([{ stateId: ApplicationStatus.Updating }]));
    render(<TestComponent />);

    expect(await screen.findByText('Application content')).toBeInTheDocument();

    expect(screen.queryByText('Application Unknown')).not.toBeInTheDocument();
  });

  it('renders a live project without clearing the marker for another project', async () => {
    sessionStorage.setItem('newProjectSubdomain', 'another-project');
    mocks.useRouter.mockImplementation(() => getUseRouterObject());
    server.use(getProjectQuery);
    server.use(getProjectStateQuery([{ stateId: ApplicationStatus.Live }]));
    render(<TestComponent />);

    expect(await screen.findByText('Application content')).toBeInTheDocument();

    expect(screen.queryByText('Application Unknown')).not.toBeInTheDocument();
    expect(sessionStorage.getItem('newProjectSubdomain')).toBe(
      'another-project',
    );
  });

  it('should render the application when the state is migrating', async () => {
    mocks.useRouter.mockImplementation(() => getUseRouterObject());
    server.use(getProjectQuery);
    server.use(
      getProjectStateQuery([{ stateId: ApplicationStatus.Migrating }]),
    );
    render(<TestComponent />);

    expect(await screen.findByText('Application content')).toBeInTheDocument();

    expect(screen.queryByText('Application Unknown')).not.toBeInTheDocument();
  });

  it('should render the application in an error state', async () => {
    mocks.useRouter.mockImplementation(() => getUseRouterObject());
    server.use(getProjectQuery);
    server.use(getProjectStateQuery([{ stateId: ApplicationStatus.Errored }]));
    render(<TestComponent />);

    expect(await screen.findByText('Application content')).toBeInTheDocument();

    expect(await screen.findByText(/Error deploying/)).toBeInTheDocument();

    expect(screen.queryByText('Application Unknown')).not.toBeInTheDocument();
  });

  it('should render the application in restoring state with overlay', async () => {
    mocks.useRouter.mockImplementation(() =>
      getUseRouterObject(
        '/orgs/[orgSlug]/projects/[appSubdomain]/graphql/console',
      ),
    );
    server.use(getProjectQuery);
    server.use(
      getProjectStateQuery([{ stateId: ApplicationStatus.Restoring }]),
    );
    render(<TestComponent />);

    expect(screen.queryByText('Application content')).not.toBeInTheDocument();
    expect(
      await screen.findByText('Project is restoring...'),
    ).toBeInTheDocument();
    expect(
      screen.getByText('This may take a couple of minutes.'),
    ).toBeInTheDocument();
  });

  it('preserves child identity across live, restoring, and live on a non-overlay route', async () => {
    mocks.useRouter.mockImplementation(() =>
      getUseRouterObject(
        '/orgs/[orgSlug]/projects/[appSubdomain]/database/settings',
      ),
    );
    server.use(getProjectQuery);
    server.use(getProjectStateQuery([{ stateId: ApplicationStatus.Live }]));

    render(
      <ProjectStateGate>
        <StatefulChild />
      </ProjectStateGate>,
    );

    const user = new TestUserEvent();
    await user.click(await screen.findByRole('button', { name: '0' }));
    expect(screen.getByRole('button', { name: '1' })).toBeInTheDocument();
    expect(statefulChildMountCount).toBe(1);

    server.use(
      getProjectStateQuery([{ stateId: ApplicationStatus.Restoring }]),
    );
    await queryClient.refetchQueries({ queryKey: ['projectWithState'] });

    await waitFor(() => {
      expect(statefulChildMountCount).toBe(1);
      expect(screen.getByRole('button', { name: '1' })).toBeInTheDocument();
    });

    server.use(getProjectStateQuery([{ stateId: ApplicationStatus.Live }]));
    await queryClient.refetchQueries({ queryKey: ['projectWithState'] });

    await waitFor(() => {
      expect(statefulChildMountCount).toBe(1);
      expect(screen.getByRole('button', { name: '1' })).toBeInTheDocument();
    });
  });

  it('blocks overlay-page children while restoring', async () => {
    mocks.useRouter.mockImplementation(() =>
      getUseRouterObject(
        '/orgs/[orgSlug]/projects/[appSubdomain]/database/browser/[dataSourceSlug]',
      ),
    );
    server.use(getProjectQuery);
    server.use(
      getProjectStateQuery([{ stateId: ApplicationStatus.Restoring }]),
    );

    render(
      <ProjectStateGate>
        <StatefulChild />
      </ProjectStateGate>,
    );

    expect(
      await screen.findByText('Project is restoring...'),
    ).toBeInTheDocument();
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
    expect(statefulChildMountCount).toBe(0);
  });

  it('blocks child mounting on a native-query route while the project is paused', async () => {
    mocks.useRouter.mockImplementation(() =>
      getUseRouterObject(
        '/orgs/[orgSlug]/projects/[appSubdomain]/database/native-queries/[dataSourceSlug]/models/[modelSlug]',
      ),
    );
    server.use(
      getProjectQuery,
      getProjectStateQuery([{ stateId: ApplicationStatus.Paused }], {
        desiredState: ApplicationStatus.Paused,
      }),
    );

    render(
      <ProjectStateGate>
        <StatefulChild />
      </ProjectStateGate>,
    );

    expect(
      await screen.findByText(
        'This project is paused. Unpause to make this available.',
      ),
    ).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: '0' })).not.toBeInTheDocument();
    expect(statefulChildMountCount).toBe(0);
  });

  it('leaves the query cache alone on unmount', async () => {
    const clearSpy = vi.spyOn(queryClient, 'clear');
    mocks.useRouter.mockImplementation(() => getUseRouterObject());
    server.use(getProjectQuery);
    server.use(getProjectStateQuery([{ stateId: ApplicationStatus.Live }]));

    const { unmount } = render(<TestComponent />);
    await screen.findByText('Application content');

    unmount();

    expect(clearSpy).not.toHaveBeenCalled();
  });
});
