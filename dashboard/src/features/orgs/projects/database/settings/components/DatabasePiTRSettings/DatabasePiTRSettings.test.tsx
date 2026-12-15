import { setupServer } from 'msw/node';
import { vi } from 'vitest';
import { DatabasePiTRSettings } from '@/features/orgs/projects/database/settings/components/DatabasePiTRSettings';
import { mockMatchMediaValue, mockRouter } from '@/tests/mocks';
import { getOrganizations } from '@/tests/msw/mocks/graphql/getOrganizationQuery';
import { getProjectQuery } from '@/tests/msw/mocks/graphql/getProjectQuery';
import { prefetchNewAppQuery } from '@/tests/msw/mocks/graphql/prefetchNewAppQuery';
import tokenQuery from '@/tests/msw/mocks/rest/tokenQuery';
import { render, screen, TestUserEvent } from '@/tests/testUtils';

Object.defineProperty(window, 'matchMedia', {
  writable: true,
  value: vi.fn().mockImplementation(mockMatchMediaValue),
});

function getCurrentOrg({ isFree }: { isFree: boolean }) {
  return {
    org: {
      slug: 'xyz',
      plan: {
        isFree,
      },
    },
  };
}

function mockUseGetPostgresSettingsQueryResponse({
  retention,
}: {
  retention: number | null;
}) {
  const pitr = retention === null ? null : { retention };
  return {
    data: {
      config: {
        postgres: {
          pitr,
        },
      },
    },
  };
}

const mocks = vi.hoisted(() => ({
  useCurrentOrg: vi.fn(),
  useUpdateConfigMutation: vi.fn(),
  useGetPostgresSettingsQuery: vi.fn(),
  updateConfigMock: vi.fn(),
}));

vi.mock('@/features/orgs/projects/hooks/useCurrentOrg', async () => {
  // biome-ignore lint/suspicious/noExplicitAny: test file
  const actualCurrentOrg = await vi.importActual<any>(
    '@/features/orgs/projects/hooks/useCurrentOrg',
  );
  return {
    ...actualCurrentOrg,
    useCurrentOrg: mocks.useCurrentOrg,
  };
});

vi.mock('@/generated/graphql', async () => {
  // biome-ignore lint/suspicious/noExplicitAny: test file
  const actual = await vi.importActual<any>('@/generated/graphql');
  return {
    ...actual,
    useUpdateConfigMutation: mocks.useUpdateConfigMutation,
    useGetPostgresSettingsQuery: mocks.useGetPostgresSettingsQuery,
  };
});

vi.mock('@/features/orgs/components/common/TransferProjectDialog', async () => {
  // biome-ignore lint/suspicious/noExplicitAny: test file
  const actual = await vi.importActual<any>(
    '@/features/orgs/components/common/TransferProjectDialog',
  );
  return {
    ...actual,
    TransferOrUpgradeProjectDialog: () => null,
  };
});

const server = setupServer(tokenQuery, getOrganizations);

describe('DatabasePiTRSettings', () => {
  beforeAll(() => {
    process.env.NEXT_PUBLIC_NHOST_PLATFORM = 'true';
    process.env.NEXT_PUBLIC_ENV = 'production';
    server.listen();
  });

  afterEach(() => {
    mocks.useCurrentOrg.mockRestore();
    mocks.updateConfigMock.mockRestore();
    mocks.useUpdateConfigMutation.mockRestore();
    mocks.useGetPostgresSettingsQuery.mockRestore();
  });

  it('shows the upgrade link and add-on price instead of controls for a free org', async () => {
    vi.mocked(mockRouter.prefetch).mockResolvedValue(undefined);
    server.use(getProjectQuery);
    server.use(prefetchNewAppQuery);
    mocks.useCurrentOrg.mockImplementation(() =>
      getCurrentOrg({ isFree: true }),
    );
    mocks.useUpdateConfigMutation.mockImplementation(() => [
      mocks.updateConfigMock,
    ]);
    mocks.useGetPostgresSettingsQuery.mockImplementation(() =>
      mockUseGetPostgresSettingsQueryResponse({ retention: null }),
    );
    render(<DatabasePiTRSettings />);

    expect(
      await screen.findByRole('link', { name: 'Upgrade to Pro' }),
    ).toHaveAttribute('href', '/orgs/xyz/billing?openUpgradeModal=true');
    expect(screen.getByText('$100 per month.')).toBeInTheDocument();
    expect(screen.queryByRole('switch')).not.toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: 'Save' }),
    ).not.toBeInTheDocument();
  });

  it('the Save button is disabled until the switch in the header is not touched', async () => {
    server.use(getProjectQuery);
    mocks.useCurrentOrg.mockImplementation(() =>
      getCurrentOrg({ isFree: false }),
    );
    mocks.useUpdateConfigMutation.mockImplementation(() => [
      mocks.updateConfigMock,
    ]);
    mocks.useGetPostgresSettingsQuery.mockImplementation(() =>
      mockUseGetPostgresSettingsQueryResponse({ retention: null }),
    );
    const user = new TestUserEvent();
    render(<DatabasePiTRSettings />);
    const saveButton = await screen.findByRole('button', {
      name: 'Save',
    });

    expect(saveButton).toBeDisabled();

    const PiTR = screen.getByRole('switch');
    await user.click(PiTR);
    expect(PiTR).toBeChecked();

    expect(
      await screen.findByRole('button', {
        name: 'Save',
      }),
    ).not.toBeDisabled();
  });

  it('should disable the savebutton after toggling back to original state', async () => {
    server.use(getProjectQuery);
    mocks.useCurrentOrg.mockImplementation(() =>
      getCurrentOrg({ isFree: false }),
    );
    mocks.useUpdateConfigMutation.mockImplementation(() => [
      mocks.updateConfigMock,
    ]);
    mocks.useGetPostgresSettingsQuery.mockImplementation(() =>
      mockUseGetPostgresSettingsQueryResponse({ retention: 7 }),
    );
    const user = new TestUserEvent();
    render(<DatabasePiTRSettings />);

    await user.click(screen.getByRole('switch'));
    expect(screen.getByRole('switch')).not.toBeChecked();
    await user.click(screen.getByRole('switch'));

    expect(
      await screen.findByRole('button', {
        name: 'Save',
      }),
    ).toBeDisabled();
  });

  it('should send { retention: 7 } when enabling PiTR', async () => {
    server.use(getProjectQuery);
    mocks.useCurrentOrg.mockImplementation(() =>
      getCurrentOrg({ isFree: false }),
    );
    mocks.useUpdateConfigMutation.mockImplementation(() => [
      mocks.updateConfigMock,
    ]);
    mocks.useGetPostgresSettingsQuery.mockImplementation(() =>
      mockUseGetPostgresSettingsQueryResponse({ retention: null }),
    );
    const user = new TestUserEvent();
    render(<DatabasePiTRSettings />);
    await user.click(screen.getByRole('switch'));
    expect(screen.getByRole('switch')).toBeChecked();
    await user.click(
      screen.getByRole('button', {
        name: 'Save',
      }),
    );
    expect(
      mocks.updateConfigMock.mock.calls[0][0].variables.config.postgres.pitr,
    ).toStrictEqual({ retention: 7 });
  });

  it('should send { pitr: null } when disabling PiTR', async () => {
    server.use(getProjectQuery);
    mocks.useCurrentOrg.mockImplementation(() =>
      getCurrentOrg({ isFree: false }),
    );
    mocks.useUpdateConfigMutation.mockImplementation(() => [
      mocks.updateConfigMock,
    ]);
    mocks.useGetPostgresSettingsQuery.mockImplementation(() =>
      mockUseGetPostgresSettingsQueryResponse({ retention: 7 }),
    );
    const user = new TestUserEvent();
    render(<DatabasePiTRSettings />);
    await user.click(screen.getByRole('switch'));
    expect(screen.getByRole('switch')).not.toBeChecked();
    await user.click(
      screen.getByRole('button', {
        name: 'Save',
      }),
    );
    expect(
      mocks.updateConfigMock.mock.calls[0][0].variables.config.postgres,
    ).toStrictEqual({ pitr: null });
  });
});
