import { HttpResponse } from 'msw';
import { setupServer } from 'msw/node';
import { vi } from 'vitest';
import { mockOrganization, mockRouter } from '@/tests/mocks';
import { getOrganizations } from '@/tests/msw/mocks/graphql/getOrganizationQuery';
import {
  getProjectQuery,
  getProjectStateQuery,
} from '@/tests/msw/mocks/graphql/getProjectQuery';
import nhostGraphQLLink from '@/tests/msw/mocks/graphql/nhostGraphQLLink';
import tokenQuery from '@/tests/msw/mocks/rest/tokenQuery';
import { queryClient, render, screen } from '@/tests/testUtils';
import DatabaseStorageCapacity from './DatabaseStorageCapacity';

const server = setupServer(
  tokenQuery,
  getOrganizations,
  getProjectQuery,
  getProjectStateQuery(),
  nhostGraphQLLink.query('GetPostgresSettings', () =>
    HttpResponse.json({
      data: {
        systemConfig: null,
        config: {
          id: 'ConfigConfig',
          postgres: {
            version: '14',
            resources: {
              storage: { capacity: 1 },
              enablePublicAccess: null,
              allowedCIDRs: null,
            },
            pitr: null,
          },
        },
      },
    }),
  ),
  nhostGraphQLLink.query('GetPersistentVolumesEncrypted', () =>
    HttpResponse.json({
      data: { systemConfig: { persistentVolumesEncrypted: false } },
    }),
  ),
);

function renderCapacity(isFree: boolean) {
  server.use(
    nhostGraphQLLink.query('getOrganization', () =>
      HttpResponse.json({
        data: {
          organizations: [
            {
              ...mockOrganization,
              plan: { ...mockOrganization.plan, isFree },
            },
          ],
        },
      }),
    ),
  );
  render(<DatabaseStorageCapacity />);
}

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));

beforeEach(() => {
  vi.stubEnv('NEXT_PUBLIC_NHOST_PLATFORM', 'true');
  vi.mocked(mockRouter.prefetch).mockResolvedValue(undefined);
});

afterEach(() => {
  server.resetHandlers();
  queryClient.clear();
  vi.unstubAllEnvs();
});

afterAll(() => server.close());

it('offers a free org an upgrade while showing the current capacity as text and keeping the encryption notice', async () => {
  renderCapacity(true);

  const upgradeLink = await screen.findByRole('link', {
    name: 'Upgrade to Pro',
  });
  expect(upgradeLink).toHaveAttribute(
    'href',
    '/orgs/xyz/billing?openUpgradeModal=true',
  );
  expect(upgradeLink.closest('form')).toBeNull();
  expect(await screen.findByText('1 GB')).toBeInTheDocument();
  expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
  expect(
    screen.queryByRole('button', { name: 'Save' }),
  ).not.toBeInTheDocument();
  expect(
    await screen.findByText('Disk encryption is now available!'),
  ).toBeInTheDocument();
});

it('keeps capacity editable without an upgrade prompt for a paid org', async () => {
  renderCapacity(false);

  expect(await screen.findByDisplayValue('1')).toBeEnabled();
  expect(
    screen.queryByRole('link', { name: 'Upgrade to Pro' }),
  ).not.toBeInTheDocument();
});
