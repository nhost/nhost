import type { QueryStoreItem } from '@graphiql/toolkit';

/** One row in the History panel: the newest run and every copy of it. */
export interface HistoryEntry {
  item: QueryStoreItem;
  copies: QueryStoreItem[];
}

/** The actions of GraphiQL's history store that a History row uses. */
export interface HistoryActions {
  toggleFavorite: (item: QueryStoreItem) => void;
  deleteFromHistory: (item: QueryStoreItem) => void;
}

// Two runs are the same entry when the query and variables match. Whitespace
// around them doesn't count, headers never do (they aren't kept).
export function getHistoryKey(
  item: Pick<QueryStoreItem, 'query' | 'variables'>,
) {
  return `${(item.query ?? '').trim()}\u0000${(item.variables ?? '').trim()}`;
}

function groupByKey(items: QueryStoreItem[]) {
  const entries = new Map<string, HistoryEntry>();

  for (const item of items) {
    const key = getHistoryKey(item);
    const entry = entries.get(key);

    if (entry) {
      entry.copies.push(item);
    } else {
      entries.set(key, { item, copies: [item] });
    }
  }

  return entries;
}

/**
 * Splits GraphiQL's history (oldest first) into starred and recent rows,
 * newest first. Running the same query again doesn't add a row, and a
 * starred query isn't repeated under recent: GraphiQL saves its runs since it
 * was starred unstarred, so they join its row after the starred copies, and
 * deleting the row deletes them too.
 */
export function groupHistory(items: readonly QueryStoreItem[]) {
  const newestFirst = [...items].reverse();
  const starred = groupByKey(newestFirst.filter((item) => item.favorite));
  const recent = groupByKey(newestFirst.filter((item) => !item.favorite));

  for (const [key, entry] of starred) {
    const runs = recent.get(key);

    if (runs) {
      entry.copies.push(...runs.copies);
      recent.delete(key);
    }
  }

  return {
    starred: [...starred.values()],
    recent: [...recent.values()],
  };
}

/**
 * Stars or unstars a History row. Older runs of the same query go, so it
 * isn't left behind. They go before the toggle: unstarring adds the query
 * back to the history, which drops its oldest run when full, and deleting
 * that run by value afterwards would delete the query instead.
 */
export function toggleHistoryEntryStar(
  { item, copies }: HistoryEntry,
  { toggleFavorite, deleteFromHistory }: HistoryActions,
) {
  for (const copy of copies.slice(1)) {
    deleteFromHistory(copy);
  }
  toggleFavorite(item);
}

/** Deletes a History row: every run of its query, starred or not. */
export function deleteHistoryEntry(
  { copies }: HistoryEntry,
  { deleteFromHistory }: Pick<HistoryActions, 'deleteFromHistory'>,
) {
  for (const copy of copies) {
    deleteFromHistory(copy);
  }
}

/**
 * Keeps one copy of each query in a saved history list (oldest first), the
 * newest one, in the newest position.
 */
export function withoutDuplicateRuns<T extends QueryStoreItem>(items: T[]) {
  const seen = new Set<string>();
  const kept: T[] = [];

  for (const item of [...items].reverse()) {
    const key = getHistoryKey(item);

    if (!seen.has(key)) {
      seen.add(key);
      kept.unshift(item);
    }
  }

  return kept;
}
