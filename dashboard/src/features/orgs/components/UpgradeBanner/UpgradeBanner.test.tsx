import { vi } from 'vitest';
import { mockRouter } from '@/tests/mocks';
import { render, screen, TestUserEvent } from '@/tests/testUtils';
import UpgradeBanner from './UpgradeBanner';

const mocks = vi.hoisted(() => ({
  track: vi.fn(),
  useTrackEvent: vi.fn(),
  useCurrentOrg: vi.fn(),
  useProject: vi.fn(),
  useOrgs: vi.fn(),
  useAppState: vi.fn(),
}));

vi.mock('@/hooks/useTrackEvent', () => ({
  useTrackEvent: mocks.useTrackEvent,
}));

vi.mock('@/features/orgs/projects/hooks/useCurrentOrg', () => ({
  useCurrentOrg: mocks.useCurrentOrg,
}));

vi.mock('@/features/orgs/projects/hooks/useProject', () => ({
  useProject: mocks.useProject,
}));

vi.mock('@/features/orgs/projects/hooks/useOrgs', () => ({
  useOrgs: mocks.useOrgs,
}));

vi.mock('@/features/orgs/projects/common/hooks/useAppState', () => ({
  useAppState: mocks.useAppState,
}));

function mockOrg(slug?: string) {
  mocks.useCurrentOrg.mockReturnValue({
    org: { slug, plan: { isFree: true }, members: [] },
    loading: false,
  });
}

describe('UpgradeBanner', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(mockRouter.prefetch).mockResolvedValue(undefined);
    mocks.useTrackEvent.mockReturnValue(mocks.track);
    mocks.useProject.mockReturnValue({ project: null, loading: false });
    mocks.useOrgs.mockReturnValue({ orgs: [], loading: false });
    mocks.useAppState.mockReturnValue({ state: undefined });
  });

  it('tracks one impression for its section', () => {
    mockOrg('acme');
    const { rerender } = render(<UpgradeBanner section="metrics" />);
    rerender(<UpgradeBanner section="metrics" />);

    expect(mocks.track).toHaveBeenCalledTimes(1);
    expect(mocks.track).toHaveBeenCalledWith('Upgrade Prompt Viewed', {
      section: 'metrics',
    });
  });

  it('links to the upgrade modal of the organization and tracks the click', async () => {
    mockOrg('acme');
    render(<UpgradeBanner section="metrics" />);
    const user = new TestUserEvent();

    const upgradeLink = screen.getByRole('link', { name: 'Upgrade to Pro' });
    expect(upgradeLink).toHaveAttribute(
      'href',
      '/orgs/acme/billing?openUpgradeModal=true',
    );

    await user.click(upgradeLink);

    expect(mocks.track).toHaveBeenCalledWith('Upgrade Prompt Clicked', {
      section: 'metrics',
      cta: 'upgrade',
    });
  });

  it('hides the upgrade link until the organization is known', () => {
    mockOrg(undefined);
    render(<UpgradeBanner section="metrics" />);

    expect(
      screen.queryByRole('link', { name: 'Upgrade to Pro' }),
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: 'Transfer project' }),
    ).toBeInTheDocument();
  });
});
