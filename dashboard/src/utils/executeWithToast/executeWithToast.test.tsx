import { ApolloError } from '@apollo/client';
import { GraphQLError } from 'graphql';
import { toast } from 'react-hot-toast';
import { mockMatchMediaValue } from '@/tests/mocks';
import { render, screen, TestUserEvent } from '@/tests/testUtils';
import executeWithToast from './executeWithToast';

Object.defineProperty(window, 'matchMedia', {
  writable: true,
  value: vi.fn().mockImplementation(mockMatchMediaValue),
});

const portError = new ApolloError({
  graphQLErrors: [new GraphQLError('The port value "302300" is out of range')],
});

const failWith = (error: Error) => () => Promise.reject(error);

afterEach(() => {
  toast.remove();
  vi.restoreAllMocks();
});

it('shows the server-provided error message over the generic message', async () => {
  render(<div />);

  await executeWithToast(failWith(portError), {
    loadingMessage: 'Updating the service...',
    successMessage: 'The service has been updated.',
    errorMessage:
      'An error occurred while updating the service. Please try again.',
  });

  expect(
    await screen.findByText(/The port value "302300" is out of range/i),
  ).toBeInTheDocument();
  expect(
    screen.queryByText(/An error occurred while updating the service/i),
  ).not.toBeInTheDocument();
});

it('shows the generic message for a network-only Apollo error', async () => {
  render(<div />);

  await executeWithToast(
    failWith(
      new ApolloError({ networkError: new TypeError('Failed to fetch') }),
    ),
    {
      loadingMessage: 'Updating the service...',
      successMessage: 'The service has been updated.',
      errorMessage:
        'An error occurred while updating the service. Please try again.',
    },
  );

  expect(
    await screen.findByText(/An error occurred while updating the service/i),
  ).toBeInTheDocument();
});

it('shows the resolved message when errorMessage is a function', async () => {
  render(<div />);

  await executeWithToast(failWith(portError), {
    loadingMessage: 'Starting the project...',
    successMessage: 'The project has been started.',
    errorMessage: () =>
      'Only one free project can be live at a time. Pause or delete your other free project first.',
  });

  expect(
    await screen.findByText(/Only one free project can be live at a time/i),
  ).toBeInTheDocument();
});

it('never shows the server message when errorMessage is a function', async () => {
  render(<div />);

  await executeWithToast(failWith(portError), {
    loadingMessage: 'Starting the project...',
    successMessage: 'The project has been started.',
    errorMessage: () =>
      'An error occurred while waking up the project. Please try again.',
  });

  expect(
    await screen.findByText(/An error occurred while waking up the project/i),
  ).toBeInTheDocument();
  expect(
    screen.queryByText(/The port value "302300" is out of range/i),
  ).not.toBeInTheDocument();
});

it('returns the result and dismisses the loading toast on success', async () => {
  render(<div />);
  const loading = vi.spyOn(toast, 'loading');
  const dismiss = vi.spyOn(toast, 'dismiss');
  const value = { id: 'saved' };
  const result = await executeWithToast(async () => value, {
    loadingMessage: 'Saving...',
    successMessage: 'Saved',
    errorMessage: 'Save failed',
  });

  expect(result).toBe(value);
  expect(loading).toHaveBeenCalledWith('Saving...');
  expect(dismiss).toHaveBeenCalledWith(loading.mock.results[0].value);
  expect(await screen.findByText('Saved')).toBeInTheDocument();
});

it('dismisses the loading toast and shows generic details even for a metadata conflict', async () => {
  const user = new TestUserEvent();
  render(<div />);
  const loading = vi.spyOn(toast, 'loading');
  const dismiss = vi.spyOn(toast, 'dismiss');
  const error = new Error(
    'metadata resource version referenced (70) did not match current version',
  );
  const onError = vi.fn();
  const result = await executeWithToast(failWith(error), {
    loadingMessage: 'Saving...',
    successMessage: 'Saved',
    errorMessage: 'Save failed',
    onError,
  });

  expect(result).toBeNull();
  expect(onError).toHaveBeenCalledWith(error);
  expect(dismiss).toHaveBeenCalledWith(loading.mock.results[0].value);
  expect(await screen.findByText(error.message)).toBeInTheDocument();
  expect(
    screen.queryByRole('button', { name: 'Fetch metadata' }),
  ).not.toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Show error details' }));
  expect(screen.getByText(/"userId":/)).not.toHaveTextContent('"projectId"');
});
