import { vi } from 'vitest';
import { render, screen } from '@/tests/testUtils';
import ProLabel from './ProLabel';

const mocks = vi.hoisted(() => ({
  useIsPlatform: vi.fn(),
  useCurrentOrg: vi.fn(),
}));

vi.mock('@/features/orgs/projects/common/hooks/useIsPlatform', () => ({
  useIsPlatform: mocks.useIsPlatform,
}));

vi.mock('@/features/orgs/projects/hooks/useCurrentOrg', () => ({
  useCurrentOrg: mocks.useCurrentOrg,
}));

function renderLink() {
  render(
    <a href="/custom-domain">
      <ProLabel>Custom Domain</ProLabel>
    </a>,
  );
}

function mockOrg({
  isPlatform,
  isFree,
}: {
  isPlatform: boolean;
  isFree: boolean;
}) {
  mocks.useIsPlatform.mockReturnValue(isPlatform);
  mocks.useCurrentOrg.mockReturnValue({ org: { plan: { isFree } } });
}

describe('ProLabel', () => {
  it('tags the label for a free organization on the platform', () => {
    mockOrg({ isPlatform: true, isFree: true });
    renderLink();

    expect(
      screen.getByRole('link', { name: 'Custom Domain (Pro feature)' }),
    ).toBeInTheDocument();
    expect(screen.getByText('Pro')).toHaveAttribute('aria-hidden', 'true');
  });

  it('shows only the label for a paid organization', () => {
    mockOrg({ isPlatform: true, isFree: false });
    renderLink();

    expect(
      screen.getByRole('link', { name: 'Custom Domain' }),
    ).toBeInTheDocument();
    expect(screen.queryByText('Pro')).not.toBeInTheDocument();
  });

  it('shows only the label outside the platform', () => {
    mockOrg({ isPlatform: false, isFree: true });
    renderLink();

    expect(
      screen.getByRole('link', { name: 'Custom Domain' }),
    ).toBeInTheDocument();
    expect(screen.queryByText('Pro')).not.toBeInTheDocument();
  });
});
