import { HistoryStore, StorageAPI } from '@graphiql/toolkit';
import { groupHistory, withoutDuplicateRuns } from './groupHistory';

const users = { query: 'query Users { users { id } }', variables: '' };
const files = { query: '{ files { id } }', variables: '{"limit":3}' };

// GraphiQL's own history, in memory: run users, run files, star users, run
// users again. GraphiQL saves that last run unstarred.
function createHistoryWithStarredRerun() {
  const history = new HistoryStore(new StorageAPI(null), 20);

  history.updateHistory(users);
  history.updateHistory(files);

  const [run] = groupHistory(history.queries).recent.filter(
    (entry) => entry.item.query === users.query,
  );
  history.toggleFavorite(run.item);
  history.updateHistory(users);

  return history;
}

describe('groupHistory', () => {
  it('shows a query run twice once, newest first', () => {
    const { recent } = groupHistory([
      users,
      files,
      { ...users, query: `${users.query}\n` },
    ]);

    expect(recent.map((entry) => entry.item.query?.trim())).toEqual([
      users.query,
      files.query,
    ]);
    expect(recent[0].copies).toHaveLength(2);
  });

  it('treats different variables as different runs', () => {
    const { recent } = groupHistory([files, { ...files, variables: '{}' }]);

    expect(recent).toHaveLength(2);
  });

  it("doesn't repeat a starred query under recent", () => {
    const { starred, recent } = groupHistory([
      { ...users, favorite: true },
      users,
      files,
    ]);

    expect(starred).toHaveLength(1);
    expect(recent.map((entry) => entry.item.query)).toEqual([files.query]);
  });

  it("keeps a starred query's runs in its row, after the starred copy", () => {
    const starredCopy = { ...users, favorite: true };
    const { starred } = groupHistory([users, files, starredCopy]);

    expect(starred[0].item).toBe(starredCopy);
    expect(starred[0].copies).toEqual([starredCopy, users]);
  });

  it('deletes a starred query with its runs since it was starred', () => {
    const history = createHistoryWithStarredRerun();

    for (const copy of groupHistory(history.queries).starred[0].copies) {
      history.deleteHistory(copy);
    }

    const { starred, recent } = groupHistory(history.queries);

    expect(starred).toEqual([]);
    expect(recent.map((entry) => entry.item.query)).toEqual([files.query]);
  });

  it('unstars a query into a single recent row', () => {
    const history = createHistoryWithStarredRerun();
    const [{ item, copies }] = groupHistory(history.queries).starred;

    // What the History row's star button does.
    history.toggleFavorite(item);
    for (const copy of copies.slice(1)) {
      history.deleteHistory(copy);
    }

    const { starred, recent } = groupHistory(history.queries);

    expect(starred).toEqual([]);
    expect(recent.map((entry) => entry.item.query)).toEqual([
      users.query,
      files.query,
    ]);
    expect(recent[0].copies).toHaveLength(1);
  });
});

describe('withoutDuplicateRuns', () => {
  it('keeps the newest copy in the newest position', () => {
    expect(withoutDuplicateRuns([users, files, users])).toEqual([files, users]);
  });
});
