import { useRouter } from 'next/router';
import { vi } from 'vitest';
import { useMediaQuery } from '@/components/common/useMediaQuery';
import { DatabaseSettingsNavigation } from '@/features/orgs/projects/database/settings/components/DatabaseSettingsNavigation';
import { useCurrentOrg } from '@/features/orgs/projects/hooks/useCurrentOrg';
import { mockRouter } from '@/tests/mocks';
import { render, screen } from '@/tests/testUtils';

vi.mock('next/router', () => ({ useRouter: vi.fn() }));
vi.mock('@/components/common/useMediaQuery', () => ({
  useMediaQuery: vi.fn(),
}));
vi.mock('@/features/orgs/projects/hooks/useCurrentOrg', () => ({
  useCurrentOrg: vi.fn(),
}));

function mockOrgPlan({ isFree }: { isFree: boolean }) {
  vi.mocked(useCurrentOrg).mockReturnValue({
    org: { plan: { isFree } },
  } as ReturnType<typeof useCurrentOrg>);
}

const SETTINGS_PATH = '/orgs/nhost/projects/dashboard/database/settings';

beforeEach(() => {
  vi.stubEnv('NEXT_PUBLIC_NHOST_PLATFORM', 'true');
  vi.mocked(useMediaQuery).mockReturnValue(true);
  mockOrgPlan({ isFree: false });
  vi.mocked(mockRouter.prefetch).mockResolvedValue(undefined);
  vi.mocked(useRouter).mockReturnValue({
    ...mockRouter,
    asPath: SETTINGS_PATH,
    query: { orgSlug: 'nhost', appSubdomain: 'dashboard' },
  });
});

afterEach(() => {
  vi.unstubAllEnvs();
  vi.clearAllMocks();
});

describe('DatabaseSettingsNavigation', () => {
  it('links to each database settings section', () => {
    render(<DatabaseSettingsNavigation />);

    expect(
      screen
        .getAllByRole('link')
        .map((link) => [link.textContent, link.getAttribute('href')]),
    ).toEqual([
      ['Postgres version', `${SETTINGS_PATH}?tab=version`],
      ['Capacity', `${SETTINGS_PATH}?tab=capacity`],
      ['Point-in-Time Recovery', `${SETTINGS_PATH}?tab=point-in-time`],
      ['Access', `${SETTINGS_PATH}?tab=access`],
      ['Custom Domain', `${SETTINGS_PATH}?tab=custom-domain`],
      ['Reset password', `${SETTINGS_PATH}?tab=reset-password`],
    ]);
  });

  it('marks the Pro features for a free organization', () => {
    mockOrgPlan({ isFree: true });
    render(<DatabaseSettingsNavigation />);

    expect(screen.getAllByRole('link')).toHaveLength(6);
    for (const name of [
      'Capacity',
      'Point-in-Time Recovery',
      'Custom Domain',
    ]) {
      expect(
        screen.getByRole('link', { name: `${name} (Pro feature)` }),
      ).toBeInTheDocument();
    }
    for (const name of ['Postgres version', 'Access', 'Reset password']) {
      expect(screen.getByRole('link', { name })).toBeInTheDocument();
    }
  });

  it('hides platform-only links and groups when self-hosted', () => {
    vi.stubEnv('NEXT_PUBLIC_NHOST_PLATFORM', 'false');
    render(<DatabaseSettingsNavigation />);

    expect(screen.getAllByRole('link').map((link) => link.textContent)).toEqual(
      ['Postgres version', 'Capacity'],
    );
    expect(
      screen.getAllByRole('heading').map((heading) => heading.textContent),
    ).toEqual(['Engine', 'Storage']);
  });
});
