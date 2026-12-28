import { vi } from 'vitest';
import { mockApplication } from '@/tests/mocks';
import { act, isInaccessible, render, screen, within } from '@/tests/testUtils';
import ApplicationProvisioning from './ApplicationProvisioning';

vi.mock('@/features/orgs/projects/hooks/useProject', () => ({
  useProject: () => ({ project: mockApplication }),
}));

vi.mock('@/features/orgs/projects/common/hooks/useCheckProvisioning', () => ({
  useCheckProvisioning: vi.fn(),
}));

afterEach(() => {
  vi.useRealTimers();
});

it('shows the project details and provisioning log while the project starts', () => {
  render(<ApplicationProvisioning />);

  expect(
    screen.getByRole('heading', { name: mockApplication.name }),
  ).toBeVisible();
  expect(screen.getByText(mockApplication.subdomain)).toBeVisible();
  expect(screen.getByText(mockApplication.region.city)).toHaveTextContent(
    mockApplication.region.name,
  );
  expect(
    screen.getByRole('log', { name: 'Provisioning progress' }),
  ).toBeVisible();
});

it('exposes each complete log line without announcing the typing animation', () => {
  vi.useFakeTimers();
  vi.setSystemTime(new Date(mockApplication.createdAt));
  render(<ApplicationProvisioning />);

  const log = screen.getByRole('log', { name: 'Provisioning progress' });
  const list = within(log).getByRole('list');
  const line = within(list).getByRole('listitem');
  const phrase = "Waking up your Postgres database (it's not a morning person)";
  const message = within(line).getByText(phrase);
  expect(isInaccessible(message)).toBe(false);

  act(() => {
    vi.advanceTimersByTime(200);
  });
  const partial = within(line).getByText(
    (text) => text.length > 0 && text !== phrase && phrase.startsWith(text),
  );
  expect(isInaccessible(partial)).toBe(true);

  act(() => {
    vi.advanceTimersByTime(5_000);
  });
  expect(within(list).getAllByRole('listitem')).toHaveLength(2);
  const accessibleMessages = within(line)
    .getAllByText(phrase)
    .filter((node) => !isInaccessible(node));
  expect(accessibleMessages).toHaveLength(1);
  expect(accessibleMessages[0]).toBe(message);
});

it('shows the ready line before handing control back to the project gate', () => {
  vi.useFakeTimers();
  const onFinished = vi.fn();
  const { rerender } = render(
    <ApplicationProvisioning onFinished={onFinished} />,
  );
  const log = screen.getByRole('log', { name: 'Provisioning progress' });

  act(() => {
    vi.advanceTimersByTime(120_000);
  });
  expect(log).not.toHaveTextContent(/your project is ready/i);
  expect(onFinished).not.toHaveBeenCalled();

  rerender(<ApplicationProvisioning ready onFinished={onFinished} />);
  act(() => {
    vi.advanceTimersByTime(1_200);
  });
  expect(log).toHaveTextContent(/your project is ready/i);
  expect(onFinished).not.toHaveBeenCalled();

  act(() => {
    vi.advanceTimersByTime(1_500);
  });
  expect(onFinished).toHaveBeenCalledOnce();
});
