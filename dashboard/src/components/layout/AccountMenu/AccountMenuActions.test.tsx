import { render, screen } from '@/tests/testUtils';
import AccountMenuActions from './AccountMenuActions';

const router = vi.hoisted(() => ({
  pathname: '/account',
  query: {} as Record<string, string | string[]>,
}));

vi.mock('next/router', () => ({
  useRouter: () => router,
}));

describe('AccountMenuActions', () => {
  it('links to the account settings and security tabs', () => {
    router.pathname = '/orgs/[orgSlug]/projects';
    router.query = { orgSlug: 'org-a' };

    render(<AccountMenuActions />);

    expect(
      screen.getByRole('link', { name: 'Account settings' }),
    ).toHaveAttribute('href', '/account?tab=general');
    expect(screen.getByRole('link', { name: 'Security' })).toHaveAttribute(
      'href',
      '/account?tab=authentication',
    );
    expect(
      screen.getByRole('link', { name: 'Account settings' }),
    ).not.toHaveAttribute('aria-current');
    expect(screen.getByRole('link', { name: 'Security' })).not.toHaveAttribute(
      'aria-current',
    );
  });

  it.each([
    [{}, 'Account settings', 'Security'],
    [{ tab: 'general' }, 'Account settings', 'Security'],
    [{ tab: 'authentication' }, 'Security', 'Account settings'],
    [{ tab: 'sessions' }, 'Security', 'Account settings'],
    [{ tab: 'personal-access-tokens' }, 'Security', 'Account settings'],
    [{ tab: ['sessions', 'general'] }, 'Security', 'Account settings'],
  ])(
    'marks the link for %o as the current page',
    (query, currentLink, otherLink) => {
      router.pathname = '/account';
      router.query = query;

      render(<AccountMenuActions />);

      expect(screen.getByRole('link', { name: currentLink })).toHaveAttribute(
        'aria-current',
        'page',
      );
      expect(screen.getByRole('link', { name: otherLink })).not.toHaveAttribute(
        'aria-current',
      );
    },
  );
});
