import { HttpResponse, http } from 'msw';
import { setupServer } from 'msw/node';
import { useRouter } from 'next/router';
import { vi } from 'vitest';
import { useProject } from '@/features/orgs/projects/hooks/useProject';
import FunctionsPage from '@/pages/orgs/[orgSlug]/projects/[appSubdomain]/functions/browser';
import {
  mockApplication,
  mockMatchMediaValue,
  mockRouter,
} from '@/tests/mocks';
import nhostGraphQLLink from '@/tests/msw/mocks/graphql/nhostGraphQLLink';
import {
  createGraphqlMockResolver,
  queryClient,
  render,
  screen,
  TestUserEvent,
} from '@/tests/testUtils';

vi.mock('next/router', () => ({ useRouter: vi.fn() }));
vi.mock('@/features/orgs/projects/hooks/useProject', () => ({
  useProject: vi.fn(),
}));

const server = setupServer(
  nhostGraphQLLink.query('getAppFunctionsMetadata', () =>
    HttpResponse.json({
      data: { app: { id: mockApplication.id, metadataFunctions: [] } },
    }),
  ),
);

function loadProject(overrides: Partial<typeof mockApplication>) {
  vi.mocked(useProject).mockReturnValue({
    project: { ...mockApplication, ...overrides },
    projectNotFound: false,
    refetch: vi.fn(),
  });
}

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
beforeEach(() => {
  window.matchMedia = vi.fn().mockImplementation(mockMatchMediaValue);
  vi.stubEnv('NEXT_PUBLIC_NHOST_PLATFORM', 'true');
  vi.mocked(useRouter).mockReturnValue(mockRouter);
  loadProject({ githubRepository: null });
});

afterEach(() => {
  queryClient.clear();
  server.resetHandlers();
  vi.unstubAllEnvs();
  vi.clearAllMocks();
});
afterAll(() => server.close());

describe('Functions browser', () => {
  it('keeps the language, source, download and local request in sync when switching examples', async () => {
    const user = new TestUserEvent();
    render(<FunctionsPage />);

    const download = await screen.findByRole('link', {
      name: 'Download hello.ts',
    });
    expect(download).toHaveAttribute('download', 'hello.ts');
    expect(screen.getByText('/v1/hello?name=Ada')).toBeInTheDocument();
    expect(
      screen.getByRole('link', { name: 'Connect a GitHub repository' }),
    ).toHaveAttribute(
      'href',
      '/orgs/xyz/projects/test-project/deployments/settings',
    );
    await user.click(screen.getByRole('button', { name: 'Copy code' }));
    expect(await navigator.clipboard.readText()).toContain('req: Request');

    await user.click(screen.getByLabelText('JavaScript'));
    await user.click(screen.getByRole('radio', { name: /Validate input/ }));
    expect(screen.getByText('functions/username.js')).toBeInTheDocument();
    expect(screen.queryByText('@types/express')).not.toBeInTheDocument();
    expect(screen.getByText('POST')).toBeInTheDocument();
    expect(screen.getByText('/v1/username')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Copy code' }));
    const source = await navigator.clipboard.readText();
    expect(source).toContain('export default (req, res)');
    expect(source).toContain('req.body?.username');
    expect(source).not.toContain('import type');
    expect(
      screen.getByRole('link', { name: 'Download username.js' }),
    ).toHaveAttribute(
      'href',
      `data:text/plain;charset=utf-8,${encodeURIComponent(source)}`,
    );
    await user.click(
      screen.getByRole('button', { name: 'Copy local cURL command' }),
    );
    expect(await navigator.clipboard.readText()).toBe(
      `curl 'https://local.functions.local.nhost.run/v1/username' --json '{"username":"ada"}'`,
    );
  });

  it('uses the connected repository and deployment branch when automatic deploys are on', async () => {
    loadProject({ repositoryProductionBranch: 'release' });
    const user = new TestUserEvent();
    render(<FunctionsPage />);
    expect(await screen.findByText('release')).toBeInTheDocument();
    expect(screen.getByText('test/git-project')).toBeInTheDocument();
    await user.click(screen.getByRole('radio', { name: /Call an API/ }));
    await user.click(screen.getByRole('button', { name: 'Copy code' }));
    expect(await navigator.clipboard.readText()).toContain(
      'export default async',
    );
    expect(screen.getByText('/v1/repo')).toBeInTheDocument();
  });

  it('explains manual deployment when automatic deploys are off', async () => {
    loadProject({ automaticDeploys: false });
    render(<FunctionsPage />);
    expect(
      await screen.findByRole('link', { name: 'enable automatic deploys' }),
    ).toHaveAttribute(
      'href',
      '/orgs/xyz/projects/test-project/deployments/settings',
    );
  });

  it('uses the local Functions URL without sending local users to GitHub settings', async () => {
    vi.stubEnv('NEXT_PUBLIC_NHOST_PLATFORM', 'false');
    vi.stubEnv('NEXT_PUBLIC_NHOST_FUNCTIONS_URL', 'http://localhost:9000/v1');
    server.use(
      http.get('http://localhost:9000/v1/_nhost_functions_metadata', () =>
        HttpResponse.json({ functions: [] }),
      ),
    );
    const user = new TestUserEvent();
    render(<FunctionsPage />);
    await user.click(
      await screen.findByRole('button', { name: 'Copy local cURL command' }),
    );
    expect(await navigator.clipboard.readText()).toBe(
      "curl 'http://localhost:9000/v1/hello?name=Ada'",
    );
    expect(screen.getByText('Inspect your function')).toBeInTheDocument();
    expect(screen.queryByText('Deploy to Nhost')).not.toBeInTheDocument();
  });

  it('prompts for a selection when a function is available', async () => {
    const request = createGraphqlMockResolver(
      'getAppFunctionsMetadata',
      'query',
    );
    server.use(request.handler);
    render(<FunctionsPage />);
    expect(screen.getByRole('progressbar')).toBeInTheDocument();
    request.resolve({
      app: {
        id: mockApplication.id,
        metadataFunctions: [{ route: '/hello', path: 'functions/hello.ts' }],
      },
    });
    expect(
      await screen.findByText(
        'Select a function from the sidebar to get started.',
      ),
    ).toBeInTheDocument();
    expect(
      screen.queryByText('Create your first function'),
    ).not.toBeInTheDocument();
  });

  it('does not present a metadata error as an empty project', async () => {
    server.use(
      nhostGraphQLLink.query('getAppFunctionsMetadata', () =>
        HttpResponse.json({ data: { app: null } }),
      ),
    );
    render(<FunctionsPage />);
    expect(
      await screen.findByText('An error occurred while fetching functions.'),
    ).toBeInTheDocument();
    expect(
      screen.queryByText('Create your first function'),
    ).not.toBeInTheDocument();
  });
});
