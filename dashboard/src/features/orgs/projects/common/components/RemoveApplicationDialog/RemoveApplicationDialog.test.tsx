import { vi } from 'vitest';
import {
  mockApplication,
  mockMatchMediaValue,
  mockOrganization,
} from '@/tests/mocks';
import {
  fireEvent,
  render,
  screen,
  TestUserEvent,
  waitFor,
} from '@/tests/testUtils';
import RemoveApplicationDialog from './RemoveApplicationDialog';

const mocks = vi.hoisted(() => ({
  deleteApplication: vi.fn(),
  discordAnnounce: vi.fn(),
  push: vi.fn(),
  track: vi.fn(),
  useBillingDeleteAppMutation: vi.fn(),
  useOrgs: vi.fn(),
  useProject: vi.fn(),
  useTrackEvent: vi.fn(),
  useUserData: vi.fn(),
}));

vi.mock('next/router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('next/router')>();

  return {
    ...actual,
    default: {
      ...actual.default,
      push: mocks.push,
    },
  };
});

vi.mock('@/features/orgs/projects/hooks/useOrgs', () => ({
  useOrgs: mocks.useOrgs,
}));

vi.mock('@/features/orgs/projects/hooks/useProject', () => ({
  useProject: mocks.useProject,
}));

vi.mock('@/generated/graphql', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/generated/graphql')>();

  return {
    ...actual,
    useBillingDeleteAppMutation: mocks.useBillingDeleteAppMutation,
  };
});

vi.mock('@/hooks/useTrackEvent', () => ({
  useTrackEvent: mocks.useTrackEvent,
}));

vi.mock('@/hooks/useUserData', () => ({
  useUserData: mocks.useUserData,
}));

vi.mock('@/utils/discordAnnounce', () => ({
  discordAnnounce: mocks.discordAnnounce,
}));

// The deletion toasts read `prefers-reduced-motion`.
Object.defineProperty(window, 'matchMedia', {
  writable: true,
  value: vi.fn().mockImplementation(mockMatchMediaValue),
});

interface RenderDialogOptions {
  handler?: () => unknown;
  isPaidPlan?: boolean;
  organizationName?: string | null;
  projectName?: string | null;
}

async function renderDialog({
  handler,
  isPaidPlan = false,
  organizationName = 'Example Org',
  projectName = 'Example Project',
}: RenderDialogOptions = {}) {
  mocks.useProject.mockReturnValue({
    project:
      projectName === null
        ? null
        : { ...mockApplication, id: 'project-id', name: projectName },
  });
  mocks.useOrgs.mockReturnValue({
    currentOrg:
      organizationName === null
        ? undefined
        : {
            ...mockOrganization,
            name: organizationName,
            slug: 'example-org',
            plan: {
              ...mockOrganization.plan,
              isFree: !isPaidPlan,
            },
          },
  });

  const result = render(
    <RemoveApplicationDialog
      handler={handler}
      trigger={<button type="button">Open project deletion</button>}
    />,
  );

  await new TestUserEvent().click(
    screen.getByRole('button', { name: 'Open project deletion' }),
  );

  return result;
}

function getConfirmationInput() {
  return screen.getByRole('textbox');
}

function getDeleteButton() {
  return screen.getByRole('button', { name: 'Delete Project' });
}

function getCancelButton() {
  return screen.getByRole('button', { name: 'Cancel' });
}

async function typeConfirmation(user: TestUserEvent, value: string) {
  await user.clear(getConfirmationInput());
  await user.type(getConfirmationInput(), value);
}

async function acknowledgeIrreversibleAction(user: TestUserEvent) {
  await user.click(
    screen.getByRole('checkbox', {
      name: 'I understand this action cannot be undone',
    }),
  );
}

describe('RemoveApplicationDialog', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.deleteApplication.mockResolvedValue({});
    mocks.discordAnnounce.mockResolvedValue(undefined);
    mocks.push.mockResolvedValue(true);
    mocks.useBillingDeleteAppMutation.mockReturnValue([
      mocks.deleteApplication,
    ]);
    mocks.useTrackEvent.mockReturnValue(mocks.track);
    mocks.useUserData.mockReturnValue({ id: 'user-id' });
  });

  it('requires the exact token and irreversible acknowledgment on a free plan', async () => {
    await renderDialog();
    const user = new TestUserEvent();

    expect(getDeleteButton()).toBeDisabled();

    await typeConfirmation(user, 'Example Org/Example project');
    await acknowledgeIrreversibleAction(user);
    expect(getDeleteButton()).toBeDisabled();

    await typeConfirmation(user, 'Example Org/Example Project');
    expect(getDeleteButton()).toBeEnabled();

    await acknowledgeIrreversibleAction(user);
    expect(getDeleteButton()).toBeDisabled();
  });

  it('also retains the paid-subscription acknowledgment on a paid plan', async () => {
    await renderDialog({ isPaidPlan: true });
    const user = new TestUserEvent();

    await typeConfirmation(user, 'Example Org/Example Project');
    await acknowledgeIrreversibleAction(user);
    expect(getDeleteButton()).toBeDisabled();

    const paidAcknowledgment = screen.getByRole('checkbox', {
      name: 'I understand I need to delete the organization if I want to cancel the subscription',
    });
    await user.click(paidAcknowledgment);
    expect(getDeleteButton()).toBeEnabled();

    await user.click(paidAcknowledgment);
    expect(getDeleteButton()).toBeDisabled();
  });

  it.each([
    { organizationName: null, projectName: 'Example Project' },
    { organizationName: '', projectName: 'Example Project' },
    { organizationName: 'Example Org', projectName: null },
    { organizationName: 'Example Org', projectName: '' },
  ])(
    'fails closed when a required name is missing or empty: %j',
    async ({ organizationName, projectName }) => {
      await renderDialog({ organizationName, projectName });

      expect(
        screen.getByText('Project confirmation is unavailable.'),
      ).toBeInTheDocument();
      expect(getConfirmationInput()).toBeDisabled();
      expect(getDeleteButton()).toBeDisabled();

      fireEvent.submit(
        getConfirmationInput().closest('form') as HTMLFormElement,
      );

      expect(
        await screen.findByText(
          'Typing the organization and project name is required',
        ),
      ).toBeInTheDocument();
      expect(mocks.deleteApplication).not.toHaveBeenCalled();
    },
  );

  it('preserves the default mutation success side effects', async () => {
    await renderDialog();
    const user = new TestUserEvent();

    await typeConfirmation(user, 'Example Org/Example Project');
    await acknowledgeIrreversibleAction(user);
    await user.click(getDeleteButton());

    await waitFor(() => {
      expect(mocks.deleteApplication).toHaveBeenCalledWith({
        variables: { appID: 'project-id' },
      });
    });
    expect(mocks.track).toHaveBeenCalledWith('Project Deleted');
    await waitFor(() => {
      expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
    });
    expect(mocks.push).toHaveBeenCalledWith('/orgs/example-org/projects');
    expect(
      await screen.findByText('Example Project deleted'),
    ).toBeInTheDocument();
  });

  it('releases the pending state when the deletion and the webhook both fail', async () => {
    mocks.deleteApplication.mockRejectedValue(new Error('network error'));
    mocks.discordAnnounce.mockRejectedValue(new Error('webhook unreachable'));

    await renderDialog();
    const user = new TestUserEvent();

    await typeConfirmation(user, 'Example Org/Example Project');
    await acknowledgeIrreversibleAction(user);
    await user.click(getDeleteButton());

    // The error toast shows the API's message.
    expect(await screen.findByText('network error')).toBeInTheDocument();
    await waitFor(() => {
      expect(getCancelButton()).toBeEnabled();
    });
    expect(screen.getByRole('alertdialog')).toBeInTheDocument();
  });

  it('releases the pending state when a custom handler fails', async () => {
    const error = new Error('handler failed');
    const handler = vi.fn().mockRejectedValue(error);
    await renderDialog({ handler });
    const user = new TestUserEvent();

    await typeConfirmation(user, 'Example Org/Example Project');
    await acknowledgeIrreversibleAction(user);
    await user.click(getDeleteButton());

    await waitFor(() => {
      expect(handler).toHaveBeenCalledTimes(1);
    });
    await waitFor(() => {
      expect(getCancelButton()).toBeEnabled();
    });
    expect(screen.getByRole('alertdialog')).toBeInTheDocument();
  });
});
