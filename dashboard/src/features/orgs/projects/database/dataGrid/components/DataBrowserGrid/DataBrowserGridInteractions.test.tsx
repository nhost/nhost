import { HttpResponse, http } from 'msw';
import { setupServer } from 'msw/node';
import { ErrorBoundary } from 'react-error-boundary';
import toast from 'react-hot-toast';
import type { NormalizedQueryDataRow } from '@/features/orgs/projects/database/dataGrid/types/dataBrowser';
import { DATA_GRID_FILTER_STORAGE_KEY } from '@/features/orgs/projects/database/dataGrid/utils/PersistentDataGridFilterStorage';
import { COLUMN_CONFIGURATION_STORAGE_KEY } from '@/features/orgs/projects/storage/dataGrid/utils/PersistentDataTableConfigurationStorage';
import { mockMatchMediaValue, mockRouter } from '@/tests/mocks';
import hasuraMetadataQuery from '@/tests/msw/mocks/rest/hasuraMetadataQuery';
import tokenQuery from '@/tests/msw/mocks/rest/tokenQuery';
import {
  cleanup,
  mockScrollIntoViewAndPointerCapture,
  queryClient,
  render,
  screen,
  TestUserEvent,
  waitFor,
  within,
} from '@/tests/testUtils';
import DataBrowserGridContainer from './DataBrowserGridContainer';

// Characterization tests: they record how the data browser grid behaves today,
// so refactoring the grid underneath it can't change that behavior unnoticed.

const router = vi.hoisted(() => ({
  page: undefined as string | undefined,
  push: vi.fn(),
}));

vi.mock('next/router', () => ({
  useRouter: () => ({
    ...mockRouter,
    push: router.push,
    query: {
      ...mockRouter.query,
      dataSourceSlug: 'default',
      schemaSlug: 'public',
      tableSlug: 'records',
      ...(router.page ? { page: router.page } : {}),
    },
  }),
}));

const HASURA_QUERY_URL = 'https://local.hasura.local.nhost.run/v2/query';

function makeColumn(
  overrides: Partial<NormalizedQueryDataRow> = {},
): NormalizedQueryDataRow {
  return {
    column_name: 'col',
    data_type: 'text',
    udt_name: 'text',
    full_data_type: 'text',
    is_primary: false,
    is_nullable: 'YES',
    column_default: null,
    ...overrides,
  };
}

const idColumn = makeColumn({
  column_name: 'id',
  data_type: 'integer',
  udt_name: 'int4',
  full_data_type: 'integer',
  is_primary: true,
  is_nullable: 'NO',
  ordinal_position: 1,
});

const nameColumn = makeColumn({ column_name: 'name', ordinal_position: 2 });

const requiredNameColumn = makeColumn({
  column_name: 'name',
  is_nullable: 'NO',
  ordinal_position: 2,
});

const emailColumn = makeColumn({ column_name: 'email', ordinal_position: 3 });

function tuples(header: string, rows: unknown[]) {
  return {
    result_type: 'TuplesOk',
    result: [[header], ...rows.map((row) => [JSON.stringify(row)])],
  };
}

interface DatabaseState {
  columns: NormalizedQueryDataRow[];
  rows: Record<string, unknown>[];
  tableType?: string;
  /**
   * Row the database returns after an UPDATE. Defaults to the first row as it
   * was before the update.
   */
  rowAfterUpdate?: Record<string, unknown>;
  /**
   * Error message every UPDATE fails with.
   */
  updateError?: string;
  /**
   * Error message the column query fails with.
   */
  columnsError?: string;
  /**
   * Total number of rows reported by the count query. Defaults to the number
   * of rows.
   */
  count?: number;
  /**
   * Row queries wait for this promise before responding.
   */
  rowsGate?: Promise<void>;
  /**
   * UPDATE queries wait for this promise before responding.
   */
  updateGate?: Promise<void>;
}

/**
 * A promise to hold a response back until the test opens it.
 */
function createGate() {
  let open = () => {};
  const promise = new Promise<void>((resolve) => {
    open = resolve;
  });

  return { promise, open };
}

function queryError(sql: string, message: string, statusCode: string) {
  return HttpResponse.json(
    {
      code: 'postgres-error',
      error: 'query execution failed',
      path: '$.args[0].args',
      internal: {
        arguments: [],
        prepared: false,
        statement: sql,
        error: {
          exec_status: 'FatalError',
          message,
          status_code: statusCode,
        },
      },
    },
    { status: 400 },
  );
}

const server = setupServer(tokenQuery, hasuraMetadataQuery);

let updateStatements: string[] = [];
let deleteStatements: string[] = [];
let rowQueries: string[] = [];

function mockDatabase(state: DatabaseState) {
  let currentRows = state.rows;

  server.use(
    http.post(HASURA_QUERY_URL, async ({ request }) => {
      const { args } = (await request.json()) as {
        args: { args: { sql: string } }[];
      };
      const { sql } = args[0].args;

      if (sql.includes('information_schema.schemata')) {
        return HttpResponse.json([
          tuples('row_to_json', []),
          tuples('row_to_json', [
            {
              table_schema: 'public',
              table_name: 'records',
              table_type: state.tableType ?? 'ORDINARY TABLE',
            },
          ]),
          tuples('row_to_json', []),
        ]);
      }

      if (sql.includes('INFORMATION_SCHEMA.COLUMNS')) {
        if (state.columnsError) {
          return queryError(sql, state.columnsError, '42501');
        }

        return HttpResponse.json([
          tuples('row_to_json', state.columns),
          tuples('row_to_json', []),
        ]);
      }

      if (sql.startsWith('UPDATE')) {
        updateStatements.push(sql);

        if (state.updateGate) {
          await state.updateGate;
        }

        if (state.updateError) {
          return queryError(sql, state.updateError, '22P02');
        }

        currentRows = [state.rowAfterUpdate ?? currentRows[0]];

        return HttpResponse.json([
          { result_type: 'CommandOk', result: null },
          tuples('data', currentRows),
        ]);
      }

      if (sql.startsWith('DELETE')) {
        deleteStatements.push(sql);

        return HttpResponse.json([{ result_type: 'CommandOk', result: null }]);
      }

      rowQueries.push(sql);

      if (state.rowsGate) {
        await state.rowsGate;
      }

      return HttpResponse.json([
        tuples('row_to_json', currentRows),
        {
          result_type: 'TuplesOk',
          result: [['count'], [String(state.count ?? currentRows.length)]],
        },
      ]);
    }),
  );
}

function renderGrid(state: DatabaseState) {
  mockDatabase(state);

  return render(<DataBrowserGridContainer />);
}

function escapeRegExp(value: string) {
  return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

/**
 * Finds a body cell by the value it shows. A cell's accessible name also
 * includes its copy button, so the value is matched at the start.
 */
function findCell(value: string) {
  return screen.findByRole('cell', {
    name: new RegExp(`^${escapeRegExp(value)}(\\s|$)`),
  });
}

async function doubleClick(user: TestUserEvent, element: Element) {
  await user.pointer({ keys: '[MouseLeft][MouseLeft]', target: element });
}

/**
 * Opens the editor of the cell showing `value`. The editor takes focus one
 * animation frame after it opens, so this waits for it before returning.
 */
async function openEditor(
  user: TestUserEvent,
  value: string,
  role: 'textbox' | 'spinbutton' = 'textbox',
) {
  await doubleClick(user, await findCell(value));
  const editor = await screen.findByRole(role);
  await waitFor(() => {
    expect(editor).toHaveFocus();
  });

  return editor;
}

/**
 * Opens the menu of the boolean cell showing `value` by clicking its trigger,
 * which fills the cell.
 */
async function openBooleanMenu(user: TestUserEvent, value: string) {
  await user.click(
    within(await findCell(value)).getByRole('button', { name: value }),
  );

  return screen.findByRole('menu');
}

beforeAll(() => {
  Object.defineProperty(window, 'matchMedia', {
    writable: true,
    value: vi.fn(mockMatchMediaValue),
  });
  HTMLElement.prototype.scrollTo = vi.fn();
  mockScrollIntoViewAndPointerCapture();
  server.listen({ onUnhandledRequest: 'error' });
});

afterEach(() => {
  // Unmount before clearing the shared query cache, so a request still in
  // flight can't fill the cache for the next test.
  cleanup();
  server.resetHandlers();
  queryClient.clear();
  toast.remove();
  localStorage.clear();
  updateStatements = [];
  deleteStatements = [];
  rowQueries = [];
  router.page = undefined;
  router.push.mockReset();
});

afterAll(() => server.close());

describe('opening the editor', () => {
  it('opens a textarea for text columns on double-click', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [{ id: 1, name: 'Alice' }],
    });

    const editor = await openEditor(user, 'Alice');

    expect(editor.tagName).toBe('TEXTAREA');
    expect(editor).toHaveValue('Alice');
  });

  it('opens a single-line input for uuid columns on double-click', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [
        idColumn,
        makeColumn({
          column_name: 'code',
          data_type: 'uuid',
          udt_name: 'uuid',
          full_data_type: 'uuid',
          ordinal_position: 2,
        }),
      ],
      rows: [{ id: 1, code: '3f2a9c1e-0000-4000-8000-000000000000' }],
    });

    const editor = await openEditor(
      user,
      '3f2a9c1e-0000-4000-8000-000000000000',
    );

    expect(editor.tagName).toBe('INPUT');
  });

  it('opens the editor with Enter on a focused cell', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [{ id: 1, name: 'Alice' }],
    });

    await user.click(await findCell('Alice'));
    await user.keyboard('{Enter}');

    expect(await screen.findByRole('textbox')).toHaveValue('Alice');
  });

  it('never opens an editor for generated columns', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [
        idColumn,
        makeColumn({
          column_name: 'doubled',
          data_type: 'integer',
          udt_name: 'int4',
          full_data_type: 'integer',
          is_generated: 'ALWAYS',
          generation_expression: '(id * 2)',
          ordinal_position: 2,
        }),
      ],
      rows: [{ id: 1, doubled: 2 }],
    });

    const cell = await findCell('2');
    await doubleClick(user, cell);

    expect(cell).not.toHaveAttribute('tabindex');
    expect(screen.queryByRole('spinbutton')).not.toBeInTheDocument();
  });

  // Read-only objects hide the actions column and Insert, but their cells can
  // still be edited inline.
  it('opens an editor for cells of read-only objects', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [{ id: 1, name: 'Alice' }],
      tableType: 'VIEW',
    });

    const editor = await openEditor(user, 'Alice');

    expect(editor).toHaveValue('Alice');
    expect(
      screen.queryByRole('button', { name: 'Edit row' }),
    ).not.toBeInTheDocument();
  });
});

describe('saving text', () => {
  it('saves a new value with Enter and closes the editor', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [{ id: 1, name: 'Alice' }],
      rowAfterUpdate: { id: 1, name: 'Bob' },
    });

    const editor = await openEditor(user, 'Alice');
    await user.clear(editor);
    await user.type(editor, 'Bob');
    await user.keyboard('{Enter}');

    await waitFor(() => {
      expect(updateStatements).toEqual([
        `UPDATE public.records SET name = 'Bob' WHERE id=1;`,
      ]);
    });
    expect(await findCell('Bob')).toBeInTheDocument();
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
  });

  it('saves when focus moves to another cell', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, nameColumn, emailColumn],
      rows: [{ id: 1, name: 'Alice', email: 'alice@example.com' }],
      rowAfterUpdate: { id: 1, name: 'Bob', email: 'alice@example.com' },
    });

    const editor = await openEditor(user, 'Alice');
    await user.clear(editor);
    await user.type(editor, 'Bob');
    await user.click(await findCell('alice@example.com'));

    await waitFor(() => {
      expect(updateStatements).toEqual([
        `UPDATE public.records SET name = 'Bob' WHERE id=1;`,
      ]);
    });
  });

  it('sends nothing when the value is unchanged', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [{ id: 1, name: 'Alice' }],
    });

    await openEditor(user, 'Alice');
    await user.keyboard('{Enter}');

    await waitFor(() => {
      expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
    });
    expect(updateStatements).toEqual([]);
  });

  it('adds a newline with Shift+Enter and saves it as \\n', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [{ id: 1, name: 'Alice' }],
    });

    const editor = await openEditor(user, 'Alice');
    await user.keyboard('{Shift>}{Enter}{/Shift}Smith');

    expect(editor).toHaveValue('Alice\nSmith');

    await user.keyboard('{Enter}');

    await waitFor(() => {
      expect(updateStatements).toEqual([
        `UPDATE public.records SET name = E'Alice\\\\nSmith' WHERE id=1;`,
      ]);
    });
  });

  it('shows the value returned by the database after saving', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [{ id: 1, name: 'Alice' }],
      rowAfterUpdate: { id: 1, name: 'BOB' },
    });

    const editor = await openEditor(user, 'Alice');
    await user.clear(editor);
    await user.type(editor, 'Bob');
    await user.keyboard('{Enter}');

    expect(await findCell('BOB')).toBeInTheDocument();
  });

  it('shows an error and restores the previous value when saving fails', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [{ id: 1, name: 'Alice' }],
      updateError: 'value too long for type character varying(3)',
    });

    const editor = await openEditor(user, 'Alice');
    await user.clear(editor);
    await user.type(editor, 'Bob');
    await user.keyboard('{Enter}');

    expect(
      await screen.findByText(
        'Error: value too long for type character varying(3)',
      ),
    ).toBeInTheDocument();
    expect(await findCell('Alice')).toBeInTheDocument();
  });

  it('keeps the editor open and shows a saving toast until the save finishes', async () => {
    const user = new TestUserEvent();
    const gate = createGate();
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [{ id: 1, name: 'Alice' }],
      rowAfterUpdate: { id: 1, name: 'Bob' },
      updateGate: gate.promise,
    });

    const editor = await openEditor(user, 'Alice');
    await user.clear(editor);
    await user.type(editor, 'Bob');
    await user.keyboard('{Enter}');

    expect(await screen.findByText('Saving data...')).toBeInTheDocument();
    expect(screen.getByRole('textbox')).toHaveValue('Bob');

    gate.open();

    expect(await findCell('Bob')).toBeInTheDocument();
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
    expect(
      await screen.findByText('Your changes were successfully saved.'),
    ).toBeInTheDocument();
  });

  it('closes the editor with Escape and restores the previous value', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [{ id: 1, name: 'Alice' }],
    });

    const editor = await openEditor(user, 'Alice');
    await user.clear(editor);
    await user.type(editor, 'Bob');
    await user.keyboard('{Escape}');

    await waitFor(() => {
      expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
    });
    expect(await findCell('Alice')).toBeInTheDocument();
    expect(updateStatements).toEqual([]);
  });
});

describe('Tab', () => {
  // Tab moves focus to the neighboring cell, but a successful save then
  // focuses the edited cell again, so focus ends where editing started.
  it('saves with Tab, then focuses the edited cell again', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, requiredNameColumn, emailColumn],
      rows: [{ id: 1, name: 'Alice', email: 'alice@example.com' }],
      rowAfterUpdate: { id: 1, name: 'Bob', email: 'alice@example.com' },
    });

    const editor = await openEditor(user, 'Alice');
    await user.clear(editor);
    await user.type(editor, 'Bob');
    await user.keyboard('{Tab}');

    await waitFor(() => {
      expect(updateStatements).toEqual([
        `UPDATE public.records SET name = 'Bob' WHERE id=1;`,
      ]);
    });
    await waitFor(async () => {
      expect(await findCell('Bob')).toHaveFocus();
    });
  });

  it('saves with Shift+Tab, then focuses the edited cell again', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, requiredNameColumn],
      rows: [{ id: 1, name: 'Alice' }],
      rowAfterUpdate: { id: 1, name: 'Bob' },
    });

    const editor = await openEditor(user, 'Alice');
    await user.clear(editor);
    await user.type(editor, 'Bob');
    await user.keyboard('{Shift>}{Tab}{/Shift}');

    await waitFor(() => {
      expect(updateStatements).toEqual([
        `UPDATE public.records SET name = 'Bob' WHERE id=1;`,
      ]);
    });
    await waitFor(async () => {
      expect(await findCell('Bob')).toHaveFocus();
    });
  });

  it('moves to the NULL button first on nullable columns', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [{ id: 1, name: 'Alice' }],
    });

    await openEditor(user, 'Alice');
    await user.keyboard('{Tab}');

    expect(screen.getByRole('button', { name: 'NULL' })).toHaveFocus();
    expect(updateStatements).toEqual([]);
  });
});

describe('NULL and DEFAULT', () => {
  it('sets the value to NULL with the NULL button', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [{ id: 1, name: 'Alice' }],
      rowAfterUpdate: { id: 1, name: null },
    });

    await openEditor(user, 'Alice');
    await user.click(screen.getByRole('button', { name: 'NULL' }));

    await waitFor(() => {
      expect(updateStatements).toEqual([
        'UPDATE public.records SET name = NULL WHERE id=1;',
      ]);
    });
    expect(await findCell('null')).toBeInTheDocument();
  });

  it('resets the value with the DEFAULT button', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [
        idColumn,
        makeColumn({
          column_name: 'status',
          column_default: "'draft'::text",
          ordinal_position: 2,
        }),
      ],
      rows: [{ id: 1, status: 'published' }],
      rowAfterUpdate: { id: 1, status: 'draft' },
    });

    await openEditor(user, 'published');
    await user.click(screen.getByRole('button', { name: 'DEFAULT' }));

    await waitFor(() => {
      expect(updateStatements).toEqual([
        'UPDATE public.records SET status = DEFAULT WHERE id=1;',
      ]);
    });
    expect(await findCell('draft')).toBeInTheDocument();
  });

  it('asks before setting a focused cell to NULL with Backspace', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [{ id: 1, name: 'Alice' }],
      rowAfterUpdate: { id: 1, name: null },
    });

    await user.click(await findCell('Alice'));
    await user.keyboard('{Backspace}');

    const dialog = await screen.findByRole('alertdialog');
    expect(within(dialog).getByText('Set value to null')).toBeInTheDocument();
    expect(updateStatements).toEqual([]);

    await user.click(
      within(dialog).getByRole('button', { name: 'Set to null' }),
    );

    await waitFor(() => {
      expect(updateStatements).toEqual([
        'UPDATE public.records SET name = NULL WHERE id=1;',
      ]);
    });
  });

  it('ignores Backspace on cells of non-nullable columns', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, requiredNameColumn],
      rows: [{ id: 1, name: 'Alice' }],
    });

    await user.click(await findCell('Alice'));
    await user.keyboard('{Backspace}');

    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
    expect(updateStatements).toEqual([]);
  });
});

describe('numeric cells', () => {
  const ageColumn = makeColumn({
    column_name: 'age',
    data_type: 'integer',
    udt_name: 'int4',
    full_data_type: 'integer',
    ordinal_position: 2,
  });

  it('saves a number with Enter', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, ageColumn],
      rows: [{ id: 1, age: 30 }],
      rowAfterUpdate: { id: 1, age: 42 },
    });

    const editor = await openEditor(user, '30', 'spinbutton');
    await user.clear(editor);
    await user.type(editor, '42');
    await user.keyboard('{Enter}');

    await waitFor(() => {
      expect(updateStatements).toEqual([
        'UPDATE public.records SET age = 42 WHERE id=1;',
      ]);
    });
    expect(await findCell('42')).toBeInTheDocument();
  });

  it('saves NULL when the number is cleared', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, ageColumn],
      rows: [{ id: 1, age: 30 }],
      rowAfterUpdate: { id: 1, age: null },
    });

    const editor = await openEditor(user, '30', 'spinbutton');
    await user.clear(editor);
    await user.keyboard('{Enter}');

    await waitFor(() => {
      expect(updateStatements).toEqual([
        'UPDATE public.records SET age = NULL WHERE id=1;',
      ]);
    });
  });
});

describe('boolean cells', () => {
  const isActiveColumn = makeColumn({
    column_name: 'is_active',
    data_type: 'boolean',
    udt_name: 'bool',
    full_data_type: 'boolean',
    ordinal_position: 2,
  });

  it('saves the value picked from the menu', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, isActiveColumn],
      rows: [{ id: 1, is_active: true }],
      rowAfterUpdate: { id: 1, is_active: false },
    });

    await openBooleanMenu(user, 'true');
    await user.click(
      await screen.findByRole('menuitemcheckbox', { name: 'false' }),
    );

    await waitFor(() => {
      expect(updateStatements).toEqual([
        "UPDATE public.records SET is_active = 'f' WHERE id=1;",
      ]);
    });
    expect(await findCell('false')).toBeInTheDocument();
  });

  it('offers null only for nullable columns', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [
        idColumn,
        isActiveColumn,
        makeColumn({
          column_name: 'is_admin',
          data_type: 'boolean',
          udt_name: 'bool',
          full_data_type: 'boolean',
          is_nullable: 'NO',
          ordinal_position: 3,
        }),
      ],
      rows: [{ id: 1, is_active: true, is_admin: false }],
    });

    await openBooleanMenu(user, 'true');
    expect(
      (await screen.findAllByRole('menuitemcheckbox')).map(
        (item) => item.textContent,
      ),
    ).toEqual(['true', 'false', 'null']);

    await user.keyboard('{Escape}');
    await waitFor(() => {
      expect(screen.queryByRole('menu')).not.toBeInTheDocument();
    });

    await openBooleanMenu(user, 'false');
    expect(
      (await screen.findAllByRole('menuitemcheckbox')).map(
        (item) => item.textContent,
      ),
    ).toEqual(['true', 'false']);
  });

  it('opens the menu with Enter on a focused cell', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, isActiveColumn],
      rows: [{ id: 1, is_active: true }],
    });

    await user.click(await findCell('1'));
    await user.keyboard('{Tab}');
    await waitFor(async () => {
      expect(await findCell('true')).toHaveFocus();
    });
    await user.keyboard('{Enter}');

    expect(await screen.findByRole('menu')).toBeInTheDocument();
  });

  it('closes the menu with Escape without saving', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, isActiveColumn],
      rows: [{ id: 1, is_active: true }],
    });

    await openBooleanMenu(user, 'true');
    await user.keyboard('{Escape}');

    await waitFor(() => {
      expect(screen.queryByRole('menu')).not.toBeInTheDocument();
    });
    expect(updateStatements).toEqual([]);
  });
});

describe('keyboard navigation', () => {
  it('moves between cells and rows with the arrow keys', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [
        { id: 1, name: 'Alice' },
        { id: 2, name: 'Bob' },
      ],
    });

    await user.click(await findCell('Alice'));

    await user.keyboard('{ArrowDown}');
    expect(await findCell('Bob')).toHaveFocus();

    await user.keyboard('{ArrowLeft}');
    expect(await findCell('2')).toHaveFocus();

    await user.keyboard('{ArrowUp}');
    expect(await findCell('1')).toHaveFocus();

    await user.keyboard('{ArrowRight}');
    expect(await findCell('Alice')).toHaveFocus();
  });
});

describe('read-only behavior', () => {
  it('copies a cell value with its copy button', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [{ id: 1, name: 'Alice' }],
    });

    await user.click(
      within(await findCell('Alice')).getByRole('button', {
        name: 'Copy value',
      }),
    );

    expect(
      await screen.findByText('Value copied to clipboard'),
    ).toBeInTheDocument();
    expect(await navigator.clipboard.readText()).toBe('Alice');
  });

  it('selects rows with their checkboxes', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [
        { id: 1, name: 'Alice' },
        { id: 2, name: 'Bob' },
      ],
    });

    await findCell('Alice');
    const [selectAll, firstRow] = screen.getAllByRole('checkbox');

    await user.click(firstRow);
    expect(await screen.findByText('1 selected')).toBeInTheDocument();

    await user.click(selectAll);
    expect(await screen.findByText('2 selected')).toBeInTheDocument();
  });

  it('sorts by a column when its header is clicked', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [{ id: 1, name: 'Alice' }],
    });

    await findCell('Alice');
    const header = screen.getByRole('columnheader', { name: /^name/ });

    await user.click(header);
    await waitFor(() => {
      expect(rowQueries.at(-1)).toContain('ORDER BY name ASC');
    });

    await user.click(header);
    await waitFor(() => {
      expect(rowQueries.at(-1)).toContain('ORDER BY name DESC');
    });
  });
});

describe('grid states', () => {
  function hideAllColumns() {
    localStorage.setItem(
      COLUMN_CONFIGURATION_STORAGE_KEY,
      JSON.stringify({
        'default.public.records': {
          columnVisibility: { id: false, name: false },
        },
      }),
    );
  }

  it('shows the full value of a cell in a tooltip', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [{ id: 1, name: 'Alice' }],
    });

    await user.pointer({ target: await findCell('Alice') });

    expect(
      await screen.findByRole('tooltip', {}, { timeout: 3000 }),
    ).toHaveTextContent('Alice');
  });

  it('shows "No matches found" with a link that resets the filters', async () => {
    const user = new TestUserEvent();
    localStorage.setItem(
      DATA_GRID_FILTER_STORAGE_KEY,
      JSON.stringify({
        'default.public.records': [
          { id: 'f1', column: 'name', op: '=', value: 'Nobody' },
        ],
      }),
    );
    renderGrid({ columns: [idColumn, nameColumn], rows: [] });

    expect(await screen.findByText(/No matches found/)).toBeInTheDocument();
    expect(rowQueries.at(-1)).toContain(`WHERE name = 'Nobody'`);

    await user.click(
      screen.getByRole('button', { name: 'Click here to reset your filters' }),
    );

    await waitFor(() => {
      expect(rowQueries.at(-1)).not.toContain('WHERE');
    });
  });

  // Known bug, to be fixed by the data grid refactor: the message only
  // appears when the checkbox column is the only visible one. Tables also have
  // the actions column, so hiding every data column of a table leaves the
  // checkbox and actions columns instead of the message.
  it('keeps the checkbox and actions columns when every column of a table is hidden', async () => {
    hideAllColumns();
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [{ id: 1, name: 'Alice' }],
    });

    expect(
      await screen.findByRole('button', { name: 'Edit row' }),
    ).toBeInTheDocument();
    expect(
      screen.queryByText('All columns are hidden'),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole('columnheader', { name: /^name/ }),
    ).not.toBeInTheDocument();
  });

  it('shows a message with a reset when every column of a read-only object is hidden', async () => {
    const user = new TestUserEvent();
    hideAllColumns();
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [{ id: 1, name: 'Alice' }],
      tableType: 'VIEW',
    });

    expect(
      await screen.findByText('All columns are hidden'),
    ).toBeInTheDocument();

    await user.click(
      screen.getByRole('button', { name: 'Reset column settings' }),
    );

    expect(await findCell('Alice')).toBeInTheDocument();
  });
});

describe('actions column', () => {
  it('opens the Edit Row drawer with the values of the row', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [{ id: 1, name: 'Alice' }],
    });

    await user.click(await screen.findByRole('button', { name: 'Edit row' }));

    expect(await screen.findByText('Edit Row')).toBeInTheDocument();
    expect(
      await screen.findByLabelText(/^name/, {}, { timeout: 5000 }),
    ).toHaveValue('Alice');
  });

  it('deletes a row after confirmation', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [{ id: 1, name: 'Alice' }],
    });

    await user.click(await screen.findByRole('button', { name: 'Delete row' }));
    const dialog = await screen.findByRole('alertdialog');
    expect(deleteStatements).toEqual([]);

    await user.click(within(dialog).getByRole('button', { name: 'Delete' }));

    expect(
      await screen.findByText('The row has been deleted successfully.'),
    ).toBeInTheDocument();
    expect(deleteStatements).toEqual([
      'DELETE FROM public.records WHERE (id=1);',
    ]);
  });
});

describe('loading and errors', () => {
  it('shows a spinner while the rows load', async () => {
    const gate = createGate();
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [{ id: 1, name: 'Alice' }],
      rowsGate: gate.promise,
    });

    expect(await screen.findByRole('progressbar')).toBeInTheDocument();

    gate.open();

    expect(await findCell('Alice')).toBeInTheDocument();
    expect(screen.queryByRole('progressbar')).not.toBeInTheDocument();
  });

  it('passes query errors to the error boundary', async () => {
    const consoleError = vi
      .spyOn(console, 'error')
      .mockImplementation(() => {});
    mockDatabase({
      columns: [idColumn, nameColumn],
      rows: [],
      columnsError: 'permission denied for table records',
    });

    render(
      <ErrorBoundary
        fallbackRender={({ error }) => <p>Caught: {error.message}</p>}
      >
        <DataBrowserGridContainer />
      </ErrorBoundary>,
    );

    expect(
      await screen.findByText('Caught: permission denied for table records'),
    ).toBeInTheDocument();
    consoleError.mockRestore();
  });
});

describe('pagination', () => {
  it('requests the page from the URL', async () => {
    router.page = '2';
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [{ id: 26, name: 'Zed' }],
      count: 60,
    });

    await findCell('Zed');

    expect(rowQueries.at(-1)).toContain('LIMIT 25 OFFSET 25');
  });

  it('goes to the next page through the URL', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [{ id: 1, name: 'Alice' }],
      count: 60,
    });

    await findCell('Alice');
    await user.click(screen.getByRole('button', { name: 'Next page' }));

    expect(router.push).toHaveBeenCalledWith(
      expect.objectContaining({
        query: expect.objectContaining({ page: '2' }),
      }),
    );
  });
});

describe('column resizing', () => {
  it('resizes a column by dragging the edge of its header', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [{ id: 1, name: 'Alice' }],
    });

    const cell = await findCell('Alice');
    expect(cell).toHaveStyle({ width: '250px' });

    const header = screen.getByRole('columnheader', { name: /^name/ });
    const resizeHandle = header.parentElement?.querySelector(
      'button:not([role="columnheader"])',
    );

    await user.pointer([
      {
        keys: '[MouseLeft>]',
        target: resizeHandle as Element,
        coords: { clientX: 100 },
      },
      { target: resizeHandle as Element, coords: { clientX: 150 } },
      { keys: '[/MouseLeft]', target: resizeHandle as Element },
    ]);

    await waitFor(() => {
      expect(cell).toHaveStyle({ width: '300px' });
    });
  });
});

describe('toolbar', () => {
  it('deletes the selected rows after confirmation', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [
        { id: 1, name: 'Alice' },
        { id: 2, name: 'Bob' },
      ],
    });

    await findCell('Alice');
    const [, firstRow, secondRow] = screen.getAllByRole('checkbox');
    await user.click(firstRow);
    await user.click(secondRow);
    await user.click(screen.getByRole('button', { name: 'Delete' }));

    const dialog = await screen.findByRole('alertdialog');
    expect(within(dialog).getByText('Delete 2 rows')).toBeInTheDocument();

    await user.click(
      within(dialog).getByRole('button', { name: 'Delete 2 Rows' }),
    );

    expect(
      await screen.findByText('2 rows have been deleted successfully.'),
    ).toBeInTheDocument();
    expect(deleteStatements).toEqual([
      'DELETE FROM public.records WHERE (id=1) OR (id=2);',
    ]);
  });

  it('opens the Insert a New Row drawer', async () => {
    const user = new TestUserEvent();
    renderGrid({
      columns: [idColumn, nameColumn],
      rows: [{ id: 1, name: 'Alice' }],
    });

    await findCell('Alice');
    await user.click(screen.getByRole('button', { name: /Insert row/ }));

    expect(await screen.findByText('Insert a New Row')).toBeInTheDocument();
  });
});
