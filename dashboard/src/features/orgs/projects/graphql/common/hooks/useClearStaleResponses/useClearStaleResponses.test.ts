import type { GraphQLPlaygroundSelection } from '@/features/orgs/projects/graphql/common/utils/composeRequestHeaders';
import { renderHook } from '@/tests/testUtils';
import useClearStaleResponses from './useClearStaleResponses';

const stop = vi.fn();
const updateActiveTabValues = vi.fn();
const responseEditor = { setValue: vi.fn() };
const state = {
  tabs: [{ id: 'first' }, { id: 'second' }],
  activeTabIndex: 0,
  responseEditor,
};

vi.mock('@graphiql/react', () => ({
  pick:
    (...keys: string[]) =>
    (source: Record<string, unknown>) =>
      Object.fromEntries(keys.map((key) => [key, source[key]])),
  useGraphiQL: (selector: (source: typeof state) => unknown) => selector(state),
  useGraphiQLActions: () => ({ stop, updateActiveTabValues }),
}));

const admin: GraphQLPlaygroundSelection = { userId: '', role: 'admin' };

beforeEach(() => {
  vi.clearAllMocks();
});

it('keeps a run going while the selection stays the same', () => {
  const { rerender } = renderHook(
    ({ selection }) => useClearStaleResponses(selection),
    { initialProps: { selection: admin } },
  );

  rerender({ selection: admin });

  expect(stop).not.toHaveBeenCalled();
  expect(updateActiveTabValues).not.toHaveBeenCalled();
});

it('stops the run and clears the open tab on another user or role', () => {
  const { rerender } = renderHook(
    ({ selection }) => useClearStaleResponses(selection),
    { initialProps: { selection: admin } },
  );

  rerender({ selection: { userId: '', role: 'public' } });

  expect(stop).toHaveBeenCalledTimes(1);
  expect(responseEditor.setValue).toHaveBeenCalledWith('');
  expect(updateActiveTabValues).toHaveBeenCalledWith({ response: '' });
});

it('stops the run when the playground goes away', () => {
  const { unmount } = renderHook(() => useClearStaleResponses(admin));

  expect(stop).not.toHaveBeenCalled();

  unmount();

  expect(stop).toHaveBeenCalledTimes(1);
});
