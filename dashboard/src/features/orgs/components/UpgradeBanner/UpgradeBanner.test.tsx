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
  useIsCurrentUserOwner: vi.fn(),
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

vi.mock('@/features/orgs/projects/common/hooks/useIsCurrentUserOwner', () => ({
  useIsCurrentUserOwner: mocks.useIsCurrentUserOwner,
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
    mocks.useIsCurrentUserOwner.mockReturnValue(false);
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

  it('tells a non-owner to ask an owner and tracks the transfer click', async () => {
    mockOrg('acme');
    render(<UpgradeBanner section="metrics" />);
    const user = new TestUserEvent();

    await user.click(screen.getByRole('button', { name: 'Transfer project' }));

    expect(
      await screen.findByRole('alertdialog', {
        name: "You can't migrate this project",
      }),
    ).toBeInTheDocument();
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(mocks.track).toHaveBeenCalledWith('Upgrade Prompt Clicked', {
      section: 'metrics',
      cta: 'transfer',
      is_owner: false,
    });
  });

  it('opens the transfer dialog for an owner and tracks the transfer click', async () => {
    mockOrg('acme');
    mocks.useIsCurrentUserOwner.mockReturnValue(true);
    render(<UpgradeBanner section="metrics" />);
    const user = new TestUserEvent();

    await user.click(screen.getByRole('button', { name: 'Transfer project' }));

    expect(
      await screen.findByRole('dialog', {
        name: 'Move the current project to a different organization.',
      }),
    ).toBeInTheDocument();
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
    expect(mocks.track).toHaveBeenCalledWith('Upgrade Prompt Clicked', {
      section: 'metrics',
      cta: 'transfer',
      is_owner: true,
    });
  });

  it('links to the pricing page in a new tab and tracks the click', async () => {
    mockOrg('acme');
    render(<UpgradeBanner section="metrics" />);
    const user = new TestUserEvent();

    const pricingLink = screen.getByRole('link', { name: 'See all features' });
    expect(pricingLink).toHaveAttribute('href', 'https://nhost.io/pricing');
    expect(pricingLink).toHaveAttribute('target', '_blank');

    await user.click(pricingLink);

    expect(mocks.track).toHaveBeenCalledWith('Upgrade Prompt Clicked', {
      section: 'metrics',
      cta: 'see_all_features',
    });
  });
});
