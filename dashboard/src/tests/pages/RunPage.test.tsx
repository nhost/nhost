import * as TOML from '@iarna/toml';
import { HttpResponse } from 'msw';
import { setupServer } from 'msw/node';
import { useRouter } from 'next/router';
import { vi } from 'vitest';
import { useProject } from '@/features/orgs/projects/hooks/useProject';
import RunPage from '@/pages/orgs/[orgSlug]/projects/[appSubdomain]/run';
import {
  mockApplication,
  mockMatchMediaValue,
  mockOrganization,
  mockRouter,
} from '@/tests/mocks';
import '@/tests/supportEditor';
import { getOrganization } from '@/tests/msw/mocks/graphql/getOrganizationQuery';
import { getProjectStateQuery } from '@/tests/msw/mocks/graphql/getProjectQuery';
import nhostGraphQLLink from '@/tests/msw/mocks/graphql/nhostGraphQLLink';
import tokenQuery from '@/tests/msw/mocks/rest/tokenQuery';
import {
  mockScrollIntoViewAndPointerCapture,
  queryClient,
  render,
  screen,
  TestUserEvent,
  within,
} from '@/tests/testUtils';

vi.mock('next/router', () => ({ useRouter: vi.fn() }));
vi.mock('@/features/orgs/projects/hooks/useProject', () => ({
  useProject: vi.fn(),
}));
vi.mock('@/features/orgs/projects/hooks/useOrgs', () => ({
  useOrgs: () => ({
    orgs: [mockOrganization],
    currentOrg: mockOrganization,
    loading: false,
  }),
}));
vi.mock('@/hooks/useTrackEvent', () => ({ useTrackEvent: () => vi.fn() }));

const serviceConfig = {
  __typename: 'ConfigRunServiceConfig',
  name: 'my-api',
  image: { image: 'ghcr.io/acme/api:v1', pullCredentials: null },
  command: null,
  environment: null,
  healthCheck: null,
  resources: {
    compute: { cpu: 250, memory: 512 },
    replicas: 2,
    autoscaler: { maxReplicas: 6 },
    storage: null,
  },
  ports: [
    {
      type: 'http',
      port: 3000,
      publish: true,
      ingresses: null,
      rateLimit: null,
    },
    {
      type: 'tcp',
      port: 9000,
      publish: false,
      ingresses: null,
      rateLimit: null,
    },
  ],
};

function getRunServices(names: string[], count = names.length) {
  return nhostGraphQLLink.query('getRunServices', () =>
    HttpResponse.json({
      data: {
        app: {
          id: mockApplication.id,
          runServices: names.map((name) => ({
            id: `id-${name}`,
            subdomain: 'abc',
            config: { ...serviceConfig, name },
          })),
          runServices_aggregate: { aggregate: { count } },
        },
      },
    }),
  );
}

const server = setupServer(
  tokenQuery,
  getOrganization,
  getProjectStateQuery(),
  getRunServices([]),
);

function setInstallLink(config: string) {
  vi.mocked(useRouter).mockReturnValue({
    ...mockRouter,
    query: { ...mockRouter.query, config },
  });
}

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));

beforeEach(() => {
  mockScrollIntoViewAndPointerCapture();
  window.matchMedia = vi.fn().mockImplementation(mockMatchMediaValue);
  vi.stubEnv('NEXT_PUBLIC_NHOST_PLATFORM', 'true');
  vi.mocked(useRouter).mockReturnValue(mockRouter);
  vi.mocked(useProject).mockReturnValue({
    project: mockApplication,
    projectNotFound: false,
    refetch: vi.fn(),
  });
});

afterEach(() => {
  queryClient.clear();
  server.resetHandlers();
  vi.unstubAllEnvs();
  vi.clearAllMocks();
});
afterAll(() => server.close());

describe('Run services', () => {
  it('lets Starter projects try templates locally below the upgrade banner without opening the install drawer', async () => {
    server.use(
      nhostGraphQLLink.query('getOrganization', () =>
        HttpResponse.json({
          data: {
            organizations: [
              {
                ...mockOrganization,
                plan: { ...mockOrganization.plan, isFree: true },
              },
            ],
          },
        }),
      ),
    );
    setInstallLink(btoa(JSON.stringify({ name: 'demo' })));
    const user = new TestUserEvent();
    render(<RunPage />);
    const upgrade = await screen.findByRole('link', { name: 'Upgrade to Pro' });
    expect(upgrade).toHaveAttribute(
      'href',
      '/orgs/xyz/billing?openUpgradeModal=true',
    );
    expect(screen.getByText('Transfer project')).toBeInTheDocument();
    expect(
      screen.getByRole('heading', { name: 'Explore Nhost Run' }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: 'Add service' }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: 'Use template' }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByPlaceholderText('Service name'),
    ).not.toBeInTheDocument();

    const runtimes = within(
      screen.getByRole('figure', { name: 'Languages and runtimes' }),
    );
    for (const name of ['Docker', 'Python', 'Node.js', 'Go', 'Rust']) {
      expect(runtimes.getByRole('img', { name })).toBeInTheDocument();
    }
    await user.click(screen.getByRole('button', { name: /Memcached/ }));
    expect(
      screen.queryByRole('button', { name: 'Use template' }),
    ).not.toBeInTheDocument();
    await user.click(screen.getByText('TOML'));
    await user.click(screen.getByRole('button', { name: 'Copy TOML' }));
    const code = await navigator.clipboard.readText();
    expect(TOML.parse(code)).toMatchObject({
      name: 'cache',
      image: { image: 'memcached:1.6-alpine' },
      ports: [{ port: 11211, type: 'tcp', publish: false }],
    });
    expect(
      screen.getByRole('link', { name: 'Download cache.toml' }),
    ).toHaveAttribute(
      'href',
      `data:text/plain;charset=utf-8,${encodeURIComponent(code)}`,
    );
    await user.click(
      screen.getByRole('button', { name: 'Copy local command' }),
    );
    expect(await navigator.clipboard.readText()).toBe(
      'nhost up --run-service cache.toml',
    );
    expect(screen.getByText(/run-cache:11211/)).toBeInTheDocument();
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: 'Close' }),
    );
    await user.click(await screen.findByRole('button', { name: /PgHero/ }));
    const preview = within(
      await screen.findByRole('dialog', { name: 'PgHero' }),
    );
    expect(
      preview.getByText(/@postgres-service:5432\/local/),
    ).toBeInTheDocument();
    expect(preview.getByRole('link', { name: '.secrets' })).toBeInTheDocument();
    expect(
      preview.queryByRole('button', { name: 'Use template' }),
    ).not.toBeInTheDocument();
    expect(
      preview.queryByRole('link', { name: 'Settings → Secrets' }),
    ).not.toBeInTheDocument();
  });

  it('prepares PgHero with the same secret references and resources in the form and TOML', async () => {
    const user = new TestUserEvent();
    render(<RunPage />);
    await user.click(await screen.findByRole('button', { name: /PgHero/ }));
    const preview = within(
      await screen.findByRole('dialog', { name: 'PgHero' }),
    );
    const steps = within(
      preview.getByRole('list', { name: 'PgHero setup' }),
    ).getAllByRole('listitem');
    expect(steps).toHaveLength(2);
    expect(steps[0]).toHaveTextContent('Preload and enable pg_stat_statements');
    expect(steps[1]).toHaveTextContent('Add these two secrets');
    expect(steps[1]).toHaveTextContent('PGHERO_DATABASE_URL');
    expect(steps[1]).toHaveTextContent('PGHERO_PASSWORD');
    expect(
      within(steps[1]).getByRole('link', { name: 'Settings → Secrets' }),
    ).toHaveAttribute(
      'href',
      '/orgs/xyz/projects/test-project/settings?tab=secrets',
    );
    expect(
      within(steps[0]).getByRole('link', { name: 'pg_stat_statements' }),
    ).toHaveAttribute(
      'href',
      '/orgs/xyz/projects/test-project/database/extensions/default',
    );
    expect(preview.getByText(/0.125 vCPU · 256 MiB/)).toBeInTheDocument();
    await user.click(
      preview.getByRole('button', { name: 'Copy example database URL' }),
    );
    expect(await navigator.clipboard.readText()).toBe(
      'postgres://pghero:<password>@postgres-service:5432/test-project?sslmode=disable',
    );
    await user.click(preview.getByRole('button', { name: 'Copy TOML' }));
    const environment = [
      { name: 'DATABASE_URL', value: '{{ secrets.PGHERO_DATABASE_URL }}' },
      { name: 'PGHERO_USERNAME', value: 'pghero' },
      { name: 'PGHERO_PASSWORD', value: '{{ secrets.PGHERO_PASSWORD }}' },
    ];
    expect(TOML.parse(await navigator.clipboard.readText())).toMatchObject({
      name: 'pghero',
      image: { image: 'ankane/pghero:v4.1.1' },
      ports: [{ port: 8080, type: 'http', publish: true }],
      resources: { compute: { cpu: 125, memory: 256 }, replicas: 1 },
      environment,
    });
    await user.click(preview.getByRole('button', { name: 'Use template' }));
    const form = within(
      await screen.findByRole('dialog', { name: /Create a new service/ }),
    );
    expect(form.getByPlaceholderText('Service name')).toHaveValue('pghero');
    expect(form.getByDisplayValue('ankane/pghero:v4.1.1')).toBeInTheDocument();
    expect(form.getByPlaceholderText('Port')).toHaveValue(8080);
    expect(form.getByRole('switch', { name: 'Publish' })).toBeChecked();
    const compute = form.getByLabelText('Compute resources');
    expect(compute).toHaveValue('256');
    expect(compute).toHaveAttribute('step', '128');
    await user.click(form.getByRole('button', { name: 'Decrease compute' }));
    expect(compute).toHaveValue('128');
    await user.click(form.getByRole('button', { name: 'Increase compute' }));
    expect(compute).toHaveValue('256');
    for (const [index, entry] of environment.entries()) {
      expect(form.getByPlaceholderText(`Key ${index}`)).toHaveValue(entry.name);
      expect(form.getByPlaceholderText(`Value ${index}`)).toHaveValue(
        entry.value,
      );
    }
  });

  it.each([
    {
      name: 'Valkey',
      image: 'valkey/valkey:9.2.2-alpine',
      port: 6379,
      type: 'tcp',
      cpu: 250,
      memory: 512,
      storage: { name: 'data', path: '/data', capacity: 1 },
      secrets: ['VALKEY_PASSWORD'],
      example: 'valkey://default:<password>@run-valkey:6379',
    },
    {
      name: 'Meilisearch',
      image: 'getmeili/meilisearch:v1.60.2',
      port: 7700,
      type: 'http',
      cpu: 500,
      memory: 1024,
      storage: { name: 'indexes', path: '/meili_data', capacity: 1 },
      secrets: ['MEILI_MASTER_KEY'],
      example: 'http://run-meilisearch:7700',
    },
    {
      name: 'Metabase',
      image: 'metabase/metabase:v0.66.3.3',
      port: 3000,
      type: 'http',
      cpu: 1000,
      memory: 2048,
      storage: null,
      secrets: ['MB_DB_CONNECTION_URI', 'MB_ENCRYPTION_SECRET_KEY'],
      example:
        'jdbc:postgresql://<host>:5432/metabase?user=<user>&password=<password>',
    },
  ])(
    'keeps $name private and carries its setup into both TOML and the service form',
    async ({
      name,
      image,
      port,
      type,
      cpu,
      memory,
      storage,
      secrets,
      example,
    }) => {
      const user = new TestUserEvent();
      render(<RunPage />);
      await user.click(
        await screen.findByRole('button', { name: new RegExp(name) }),
      );
      const preview = within(await screen.findByRole('dialog', { name }));
      const steps = within(
        preview.getByRole('list', { name: `${name} setup` }),
      );
      expect(
        steps.getByRole('link', { name: 'Settings → Secrets' }),
      ).toHaveAttribute(
        'href',
        '/orgs/xyz/projects/test-project/settings?tab=secrets',
      );
      expect(steps.getByText(example)).toBeInTheDocument();
      for (const secret of secrets) {
        expect(steps.getByText(secret)).toBeInTheDocument();
      }
      if (storage) {
        expect(preview.getByText(storage.path)).toBeInTheDocument();
      } else {
        expect(steps.getByText(/Create the first admin/)).toBeInTheDocument();
        expect(
          preview.queryByText('Persistent storage'),
        ).not.toBeInTheDocument();
      }
      await user.click(preview.getByRole('button', { name: 'Copy TOML' }));
      const config = TOML.parse(await navigator.clipboard.readText());
      expect(config).toMatchObject({
        name: name.toLowerCase(),
        image: { image },
        ports: [{ port, type, publish: false }],
        resources: {
          compute: { cpu, memory },
          replicas: 1,
          ...(storage && { storage: [storage] }),
        },
      });
      if (name === 'Valkey') {
        expect(config.command).toEqual([
          'valkey-server',
          '--requirepass',
          '{{ secrets.VALKEY_PASSWORD }}',
          '--appendonly',
          'yes',
          '--maxmemory',
          '256mb',
        ]);
      } else {
        const mode =
          name === 'Metabase'
            ? { name: 'MB_DB_TYPE', value: 'postgres' }
            : { name: 'MEILI_ENV', value: 'production' };
        expect(config.environment).toEqual(
          expect.arrayContaining([
            mode,
            ...secrets.map((key) => ({
              name: key,
              value: `{{ secrets.${key} }}`,
            })),
          ]),
        );
      }
      await user.click(preview.getByRole('button', { name: 'Use template' }));
      const form = within(
        await screen.findByRole('dialog', { name: /Create a new service/ }),
      );
      expect(form.getByDisplayValue(image)).toBeInTheDocument();
      expect(form.getByPlaceholderText('Port')).toHaveValue(port);
      const publish = form.getByRole('switch', { name: 'Publish' });
      expect(publish).not.toBeChecked();
      if (type === 'tcp') {
        expect(publish).toBeDisabled();
        expect(form.getByDisplayValue('valkey-server')).toBeInTheDocument();
      } else {
        expect(publish).toBeEnabled();
      }
      expect(form.getByLabelText('Compute resources')).toHaveValue(
        String(memory),
      );
      if (storage) {
        expect(form.getByPlaceholderText('Path')).toHaveValue(storage.path);
        expect(form.getByPlaceholderText('Capacity')).toHaveValue(
          storage.capacity,
        );
      }
      for (const secret of secrets) {
        expect(
          form.getByDisplayValue(`{{ secrets.${secret} }}`),
        ).toBeInTheDocument();
      }
    },
  );

  it.each([
    {
      name: 'NGINX web server',
      slug: 'web',
      image: 'nginxinc/nginx-unprivileged:stable-alpine',
      port: 8080,
      publish: true,
    },
    {
      name: 'Memcached',
      slug: 'cache',
      image: 'memcached:1.6-alpine',
      port: 11211,
      publish: false,
    },
    {
      name: 'Node.js worker',
      slug: 'worker',
      image: 'node:24-alpine',
      port: null,
      publish: false,
    },
  ])(
    'prefills the paid service form from the $name template',
    async ({ name, slug, image, port, publish }) => {
      const user = new TestUserEvent();
      render(<RunPage />);
      await user.click(
        await screen.findByRole('button', { name: new RegExp(name) }),
      );
      expect(screen.queryByText('Upgrade to Pro')).not.toBeInTheDocument();
      expect(screen.getByText(image)).toBeInTheDocument();
      await user.click(screen.getByRole('button', { name: 'Use template' }));
      const form = within(
        await screen.findByRole('dialog', { name: /Create a new service/ }),
      );
      expect(form.getByPlaceholderText('Service name')).toHaveValue(slug);
      expect(form.getByDisplayValue(image)).toBeInTheDocument();
      if (port) {
        expect(form.getByPlaceholderText('Port')).toHaveValue(port);
        expect(form.getByRole('switch', { name: 'Publish' })).toHaveAttribute(
          'aria-checked',
          String(publish),
        );
      } else {
        expect(form.queryByPlaceholderText('Port')).not.toBeInTheDocument();
        expect(form.getByDisplayValue(/heartbeat/)).toBeInTheDocument();
      }
      expect(form.getByRole('button', { name: 'Create' })).toBeEnabled();
    },
  );

  it('keeps Add service available for an empty form', async () => {
    const user = new TestUserEvent();
    render(<RunPage />);
    await user.click(
      await screen.findByRole('button', { name: 'Add service' }),
    );
    expect(await screen.findByPlaceholderText('Service name')).toHaveValue('');
  });

  it('opens paid one-click install links with the supplied config', async () => {
    setInstallLink(
      btoa(
        JSON.stringify({
          name: 'demo',
          image: { image: 'demo:latest' },
          resources: { replicas: 1 },
        }),
      ),
    );
    render(<RunPage />);
    expect(await screen.findByPlaceholderText('Service name')).toHaveValue(
      'demo',
    );
    expect(screen.getByDisplayValue('demo:latest')).toBeInTheDocument();
  });

  it('reports an invalid install link and leaves the templates available', async () => {
    setInstallLink('bad-config!');
    render(<RunPage />);
    expect(
      await screen.findByText('Configuration not set properly'),
    ).toBeInTheDocument();
    expect(await screen.findByLabelText('Run templates')).toBeInTheDocument();
    expect(
      screen.queryByPlaceholderText('Service name'),
    ).not.toBeInTheDocument();
  });

  it('shows local commands without cloud actions in the local dashboard', async () => {
    vi.stubEnv('NEXT_PUBLIC_NHOST_PLATFORM', 'false');
    vi.stubEnv(
      'NEXT_PUBLIC_NHOST_CONFIGSERVER_URL',
      'https://local.graphql.local.nhost.run/v1',
    );
    server.use(
      nhostGraphQLLink.query('getLocalRunServiceConfigs', () =>
        HttpResponse.json({ data: { runServiceConfigs: [] } }),
      ),
    );
    const user = new TestUserEvent();
    render(<RunPage />);
    await user.click(
      await screen.findByRole('button', { name: /NGINX web server/ }),
    );
    expect(
      await screen.findByText('nhost up --run-service web.toml'),
    ).toBeInTheDocument();
    expect(screen.queryByText('Upgrade to Pro')).not.toBeInTheDocument();
    expect(screen.queryByText('Use template')).not.toBeInTheDocument();
    expect(screen.queryByText('Add service')).not.toBeInTheDocument();
  });

  it('opens a prefilled form from the gallery on a populated project', async () => {
    server.use(getRunServices(['my-api']));
    const user = new TestUserEvent();
    render(<RunPage />);
    expect(
      await screen.findByRole('button', { name: 'Add service' }),
    ).toBeEnabled();
    expect(screen.queryByLabelText('Run templates')).not.toBeInTheDocument();
    expect(screen.queryByLabelText('Next page')).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Templates' }));
    const gallery = within(
      await screen.findByRole('dialog', { name: 'Service templates' }),
    );
    await user.click(gallery.getByRole('button', { name: /Valkey/ }));
    const preview = within(
      await screen.findByRole('dialog', { name: 'Valkey' }),
    );
    await user.click(preview.getByRole('button', { name: 'Use template' }));
    expect(await screen.findByPlaceholderText('Service name')).toHaveValue(
      'valkey',
    );
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
    expect(screen.queryByLabelText('Run templates')).not.toBeInTheDocument();
  });

  it('shows service configuration and lets users copy additional ports and edit by name', async () => {
    server.use(getRunServices(['my-api']));
    const user = new TestUserEvent();
    render(<RunPage />);
    const table = await screen.findByRole('table', { name: 'Services' });
    expect(table).toHaveTextContent('ghcr.io/acme/api:v1');
    expect(table).toHaveTextContent('0.25 vCPU·512 MiB');
    expect(table).toHaveTextContent('2–6');
    expect(
      within(table).getByRole('link', {
        name: 'abc-3000.svc.us-east-1.nhost.run',
      }),
    ).toHaveAttribute('href', 'https://abc-3000.svc.us-east-1.nhost.run');
    await user.click(
      within(table).getByRole('button', { name: 'All endpoints for my-api' }),
    );
    await user.click(
      await screen.findByRole('button', {
        name: 'Copy endpoint run-my-api:9000',
      }),
    );
    expect(await navigator.clipboard.readText()).toBe('run-my-api:9000');
    await user.keyboard('{Escape}');
    await user.click(
      within(table).getByRole('button', { name: 'Edit my-api' }),
    );
    expect(await screen.findByPlaceholderText('Service name')).toHaveValue(
      'my-api',
    );
  });

  it('links each row to its own logs and per-replica Grafana metrics', async () => {
    const names = ['my-api', 'my-api-worker'];
    server.use(getRunServices(names));
    render(<RunPage />);
    const table = within(
      await screen.findByRole('table', { name: 'Services' }),
    );
    for (const name of names) {
      const row = table
        .getByRole('button', { name: `Edit ${name}` })
        .closest('tr');
      expect(row).toBeInTheDocument();
      const links = within(row!);
      expect(
        links.getByRole('link', { name: `View logs for ${name}` }),
      ).toHaveAttribute(
        'href',
        `/orgs/xyz/projects/test-project/logs?service=run-${name}`,
      );
      const metrics = links.getByRole('link', { name: /View metrics/ });
      expect(metrics).toHaveAttribute('target', '_blank');
      const url = new URL(metrics.getAttribute('href')!);
      expect(url.origin).toBe(
        'https://test-project.grafana.us-east-1.nhost.run',
      );
      expect(url.pathname).toBe('/explore');
      const panes = JSON.parse(url.searchParams.get('panes')!);
      expect(Object.keys(panes)).toHaveLength(1);
      expect(panes.run.queries).toHaveLength(2);
      for (const { expr } of panes.run.queries) {
        expect(expr).toContain(`{container="run-${name}"}`);
      }
    }
  });

  it('keeps copying the ID and navigating across multiple pages available', async () => {
    server.use(getRunServices(['my-api'], 26));
    const user = new TestUserEvent();
    render(<RunPage />);
    await user.click(
      await screen.findByRole('button', { name: 'More options for my-api' }),
    );
    await user.click(
      await screen.findByRole('menuitem', { name: 'Copy service ID' }),
    );
    expect(await navigator.clipboard.readText()).toBe('id-my-api');
    await user.click(await screen.findByLabelText('Next page'));
    expect(mockRouter.push).toHaveBeenCalledWith({
      pathname: mockRouter.pathname,
      query: { ...mockRouter.query, page: '2' },
    });
  });

  it('keeps templates available alongside local services without enabling cloud actions', async () => {
    vi.stubEnv('NEXT_PUBLIC_NHOST_PLATFORM', 'false');
    vi.stubEnv(
      'NEXT_PUBLIC_NHOST_CONFIGSERVER_URL',
      'https://local.graphql.local.nhost.run/v1',
    );
    server.use(
      nhostGraphQLLink.query('getLocalRunServiceConfigs', () =>
        HttpResponse.json({
          data: {
            runServiceConfigs: [
              { serviceID: 'local-id', config: serviceConfig },
            ],
          },
        }),
      ),
    );
    const user = new TestUserEvent();
    render(<RunPage />);
    expect(
      await screen.findByRole('link', { name: 'localhost:3000' }),
    ).toHaveAttribute('href', 'http://localhost:3000');
    expect(
      screen.getByRole('link', { name: 'View logs for my-api' }),
    ).toHaveAttribute(
      'href',
      '/orgs/xyz/projects/test-project/logs?service=run-my-api',
    );
    expect(
      screen.queryByRole('link', { name: /View metrics/ }),
    ).not.toBeInTheDocument();
    expect(screen.queryByText('Add service')).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Templates' }));
    await user.click(await screen.findByRole('button', { name: /Valkey/ }));
    expect(
      await screen.findByText('nhost up --run-service valkey.toml'),
    ).toBeInTheDocument();
    expect(screen.queryByText('Use template')).not.toBeInTheDocument();
  });

  it('allows retrying a failed request before showing the quickstart', async () => {
    server.use(
      nhostGraphQLLink.query(
        'getRunServices',
        () => HttpResponse.json({ errors: [{ message: 'Unavailable' }] }),
        { once: true },
      ),
    );
    const user = new TestUserEvent();
    render(<RunPage />);
    const retry = await screen.findByRole('button', { name: 'Try again' });
    expect(screen.queryByLabelText('Run templates')).not.toBeInTheDocument();
    await user.click(retry);
    expect(await screen.findByLabelText('Run templates')).toBeInTheDocument();
  });
});
