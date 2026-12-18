import { HttpResponse } from 'msw';
import { setupServer } from 'msw/node';
import { vi } from 'vitest';
import { Organization_Status_Enum } from '@/generated/graphql';
import {
  mockMatchMediaValue,
  mockOrganization,
  mockRouter,
} from '@/tests/mocks';
import nhostGraphQLLink from '@/tests/msw/mocks/graphql/nhostGraphQLLink';
import {
  queryClient,
  render,
  screen,
  TestUserEvent,
  waitFor,
} from '@/tests/testUtils';
import SubscriptionPlan from './SubscriptionPlan';

const mocks = vi.hoisted(() => ({ useRouter: vi.fn(), track: vi.fn() }));

vi.mock('next/router', () => ({ useRouter: mocks.useRouter }));
vi.mock('@/lib/segment', () => ({ analytics: { track: mocks.track } }));

const server = setupServer();

function setOrganization(status: Organization_Status_Enum) {
  server.use(
    nhostGraphQLLink.query('getOrganization', () =>
      HttpResponse.json({
        data: { organizations: [{ ...mockOrganization, status }] },
      }),
    ),
  );
}

beforeAll(() => server.listen());

beforeEach(() => {
  vi.stubEnv('NEXT_PUBLIC_NHOST_PLATFORM', 'true');
  window.matchMedia = vi.fn().mockImplementation(mockMatchMediaValue);
  mocks.useRouter.mockReturnValue({
    ...mockRouter,
    pathname: '/orgs/[orgSlug]/billing',
    route: '/orgs/[orgSlug]/billing',
    asPath: `/orgs/${mockOrganization.slug}/billing`,
    query: { orgSlug: mockOrganization.slug },
    isReady: true,
  });
  server.use(
    nhostGraphQLLink.query('getOrganizationPlans', () =>
      HttpResponse.json({
        data: {
          plans: [
            mockOrganization.plan,
            { ...mockOrganization.plan, id: 'team', name: 'Team', price: 599 },
          ],
        },
      }),
    ),
  );
});

afterEach(() => {
  server.resetHandlers();
  queryClient.clear();
  vi.unstubAllEnvs();
  vi.clearAllMocks();
});

afterAll(() => server.close());

describe('SubscriptionPlan', () => {
  it('shows Cancelled in place of the plan and hides Upgrade', async () => {
    setOrganization(Organization_Status_Enum.Cancelled);

    render(<SubscriptionPlan />);

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'This subscription is cancelled',
    );
    expect(
      screen.queryByText(mockOrganization.plan.name),
    ).not.toBeInTheDocument();
    expect(screen.queryByText('month')).not.toBeInTheDocument();
    expect(screen.getByRole('alert')).toHaveTextContent(
      'This subscription is cancelled',
    );
    expect(
      screen.getByRole('link', { name: /open a support ticket/ }),
    ).toHaveAttribute('href', 'https://app.nhost.io/support');
    expect(
      screen.queryByRole('button', { name: 'Upgrade' }),
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: 'Stripe Customer Portal' }),
    ).toBeInTheDocument();
  });

  it('offers Upgrade for an active plan', async () => {
    setOrganization(Organization_Status_Enum.Ok);

    render(<SubscriptionPlan />);

    expect(
      await screen.findByRole('button', { name: 'Upgrade' }),
    ).toBeInTheDocument();
    expect(screen.queryByText('Cancelled')).not.toBeInTheDocument();
  });

  it('requires a fresh plan selection after cancelling and reopening the billing dialog', async () => {
    setOrganization(Organization_Status_Enum.Ok);
    const user = new TestUserEvent();
    render(<SubscriptionPlan />);

    await user.click(await screen.findByRole('button', { name: 'Upgrade' }));
    expect(await screen.findByRole('radio', { name: 'Pro' })).toBeDisabled();
    expect(screen.queryByRole('radio', { checked: true })).toBeNull();
    expect(screen.getByTestId('upgradeOrgSubmitButton')).toBeDisabled();

    await user.click(screen.getByRole('radio', { name: 'Team' }));
    expect(
      screen.getByRole('button', { name: 'Upgrade to Team, $599/mo' }),
    ).toBeEnabled();
    await user.click(screen.getByRole('button', { name: 'Cancel' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());

    await user.click(screen.getByRole('button', { name: 'Upgrade' }));
    expect(
      await screen.findByRole('radio', { name: 'Team' }),
    ).not.toBeChecked();
    expect(screen.queryByRole('radio', { checked: true })).toBeNull();
    expect(screen.getByTestId('upgradeOrgSubmitButton')).toBeDisabled();
  });

  it('renders Enterprise as a contact-only card', async () => {
    setOrganization(Organization_Status_Enum.Ok);
    const user = new TestUserEvent();

    render(
      <SubscriptionPlan
        dialogOnly={{ orgSlug: mockOrganization.slug, onClose: vi.fn() }}
      />,
    );

    const team = await screen.findByRole('radio', { name: 'Team' });
    const submit = screen.getByTestId('upgradeOrgSubmitButton');
    expect(screen.queryByRole('radio', { name: /enterprise/i })).toBeNull();
    expect(screen.getByRole('link', { name: 'Contact us' })).toHaveAttribute(
      'href',
      'mailto:hello@nhost.io',
    );
    expect(screen.queryByRole('radio', { checked: true })).toBeNull();
    expect(submit).toBeDisabled();

    await user.click(screen.getByText('Enterprise'));
    expect(submit).toBeDisabled();

    await user.click(team);
    await user.click(screen.getByText('Enterprise'));
    expect(team).toBeChecked();
    expect(submit).toBeEnabled();
  });

  it('tracks a dialog-only upgrade against the given organization', async () => {
    mocks.useRouter.mockReturnValue({
      ...mockRouter,
      pathname: '/support/ticket',
      route: '/support/ticket',
      asPath: '/support/ticket',
      query: {},
      isReady: true,
    });
    setOrganization(Organization_Status_Enum.Ok);
    server.use(
      nhostGraphQLLink.mutation('billingChangeOrganizationPlan', () =>
        HttpResponse.json({ data: { billingChangeOrganizationPlan: true } }),
      ),
    );
    const user = new TestUserEvent();

    render(
      <SubscriptionPlan
        dialogOnly={{ orgSlug: mockOrganization.slug, onClose: vi.fn() }}
      />,
    );
    await user.click(await screen.findByRole('radio', { name: /Team/ }));
    await user.click(screen.getByTestId('upgradeOrgSubmitButton'));

    await waitFor(() =>
      expect(mocks.track).toHaveBeenCalledWith(
        'Plan Changed',
        expect.objectContaining({ org_id: mockOrganization.id }),
      ),
    );
  });
});
