import { toast } from 'react-hot-toast';
import { vi } from 'vitest';
import { mockMatchMediaValue } from '@/tests/mocks';
import { queryClient, render, screen, TestUserEvent } from '@/tests/testUtils';
import executeWithProjectToast from './executeWithProjectToast';

vi.mock('@/features/orgs/projects/hooks/useProject', () => ({
  useProject: () => ({ project: { id: 'my-project-id' }, loading: false }),
}));

const originalMatchMedia = window.matchMedia;
const messages = {
  loadingMessage: 'Saving...',
  successMessage: 'Saved',
  errorMessage: 'Could not save changes',
};

beforeEach(() => {
  window.matchMedia = vi.fn().mockImplementation(mockMatchMediaValue);
});
afterEach(() => {
  toast.remove();
  queryClient.clear();
  window.matchMedia = originalMatchMedia;
});

it('adds the project ID to ordinary error details', async () => {
  const user = new TestUserEvent();
  render(<div />);
  const error = new Error('Save failed');
  const onError = vi.fn();
  const result = await executeWithProjectToast(() => Promise.reject(error), {
    ...messages,
    onError,
  });

  expect(result).toBeNull();
  expect(onError).toHaveBeenCalledWith(error);
  expect(await screen.findByText('Save failed')).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Show error details' }));
  expect(screen.getByText(/"projectId": "my-project-id"/)).toBeInTheDocument();
});

it('shows metadata recovery instead of the ordinary error message for a conflict', async () => {
  render(<div />);
  const error = new Error(
    'metadata resource version referenced (70) did not match current version',
  );
  await executeWithProjectToast(() => Promise.reject(error), messages);

  expect(
    await screen.findByRole('heading', { name: 'Metadata is out of date' }),
  ).toBeInTheDocument();
  expect(screen.queryByText(error.message)).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Fetch metadata' })).toBeDisabled();
});
