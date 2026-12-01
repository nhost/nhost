import { render, screen, TestUserEvent } from '@/tests/testUtils';
import RunButton from './RunButton';

const run = vi.fn();
const stop = vi.fn();
const state: {
  isFetching: boolean;
  subscription: { unsubscribe: VoidFunction } | null;
  executingOperation: { operation: 'query' | 'subscription' } | undefined;
} = { isFetching: false, subscription: null, executingOperation: undefined };

vi.mock('@graphiql/react', () => ({
  formatShortcutForOS: (shortcut: string) => shortcut,
  pick:
    (...keys: string[]) =>
    (source: Record<string, unknown>) =>
      Object.fromEntries(keys.map((key) => [key, source[key]])),
  useGraphiQL: (selector: (source: typeof state) => unknown) => selector(state),
  useGraphiQLActions: () => ({ run, stop }),
  useOperationsEditorState: () => ['query { users { id } }'],
}));

beforeEach(() => {
  vi.clearAllMocks();
  state.isFetching = false;
  state.subscription = null;
  state.executingOperation = undefined;
});

it('runs the query', async () => {
  const onRun = vi.fn();
  const user = new TestUserEvent();
  render(<RunButton onRun={onRun} />);

  await user.click(
    screen.getByRole('button', { name: 'Execute GraphQL query' }),
  );

  expect(onRun).toHaveBeenCalledTimes(1);
  expect(stop).not.toHaveBeenCalled();
  expect(run).toHaveBeenCalledTimes(1);
});

it('stops a query in progress before running it again', async () => {
  // GraphiQL streams queries through its transport too.
  state.isFetching = true;
  state.subscription = { unsubscribe: vi.fn() };
  state.executingOperation = { operation: 'query' };
  const user = new TestUserEvent();
  render(<RunButton onRun={vi.fn()} />);

  await user.click(
    screen.getByRole('button', { name: 'Execute GraphQL query' }),
  );

  expect(stop).toHaveBeenCalledTimes(1);
  expect(run).toHaveBeenCalledTimes(1);
});

it('stops an open subscription without running it again', async () => {
  state.isFetching = true;
  state.subscription = { unsubscribe: vi.fn() };
  state.executingOperation = { operation: 'subscription' };
  const onRun = vi.fn();
  const user = new TestUserEvent();
  render(<RunButton onRun={onRun} />);

  expect(
    screen.queryByRole('button', { name: 'Execute GraphQL query' }),
  ).not.toBeInTheDocument();

  await user.click(screen.getByRole('button', { name: 'Stop subscription' }));

  expect(stop).toHaveBeenCalledTimes(1);
  expect(run).not.toHaveBeenCalled();
  expect(onRun).not.toHaveBeenCalled();
});
