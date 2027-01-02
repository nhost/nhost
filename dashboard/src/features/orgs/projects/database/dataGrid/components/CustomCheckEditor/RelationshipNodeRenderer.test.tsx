import { setupServer } from 'msw/node';
import type { ReactNode } from 'react';
import { FormProvider, useForm } from 'react-hook-form';
import { vi } from 'vitest';
import type { HasuraOperator } from '@/features/orgs/projects/database/dataGrid/types/dataBrowser';
import type {
  ConditionNode,
  GroupNode,
  LogicalOperator,
  RelationshipNode,
  RuleNode,
} from '@/features/orgs/projects/database/dataGrid/utils/permissionUtils/types';
import { getProjectQuery } from '@/tests/msw/mocks/graphql/getProjectQuery';
import permissionVariablesQuery from '@/tests/msw/mocks/graphql/permissionVariablesQuery';
import hasuraMetadataQuery from '@/tests/msw/mocks/rest/hasuraMetadataQuery';
import tableQuery from '@/tests/msw/mocks/rest/tableQuery';
import tokenQuery from '@/tests/msw/mocks/rest/tokenQuery';
import {
  render,
  screen,
  TestUserEvent,
  waitFor,
  within,
} from '@/tests/testUtils';
import VisualRuleEditor from './VisualRuleEditor';

const mocks = vi.hoisted(() => ({
  useRouter: vi.fn(),
}));

vi.mock('next/router', () => ({
  useRouter: mocks.useRouter,
}));

const server = setupServer(
  tokenQuery,
  tableQuery,
  hasuraMetadataQuery,
  getProjectQuery,
  permissionVariablesQuery,
);

function condition(
  column: string,
  operator: HasuraOperator = '_eq',
  value: unknown = '',
): ConditionNode {
  return {
    type: 'condition',
    id: crypto.randomUUID(),
    column,
    operator,
    value,
  };
}

function group(operator: LogicalOperator, children: RuleNode[]): GroupNode {
  return { type: 'group', id: crypto.randomUUID(), operator, children };
}

function relationshipNode(
  relationship: string,
  child?: GroupNode,
): RelationshipNode {
  return {
    type: 'relationship',
    id: crypto.randomUUID(),
    relationship,
    child: child ?? group('_implicit', [condition('id')]),
  };
}

function TestWrapper({
  children,
  defaultValues,
  onFormReady,
}: {
  children: ReactNode;
  defaultValues: Record<string, unknown>;
  onFormReady?: (getValues: () => Record<string, unknown>) => void;
}) {
  const form = useForm({ defaultValues });
  onFormReady?.(form.getValues);
  return <FormProvider {...form}>{children}</FormProvider>;
}

describe('RelationshipNodeRenderer - nested context propagation', () => {
  beforeAll(() => {
    process.env.NEXT_PUBLIC_ENV = 'dev';
    process.env.NEXT_PUBLIC_NHOST_CONFIGSERVER_URL =
      'https://local.graphql.local.nhost.run/v1';
    Element.prototype.scrollIntoView = vi.fn();
    server.listen();
  });

  beforeEach(() => {
    mocks.useRouter.mockReturnValue({
      basePath: '',
      pathname: '/orgs/xyz/projects/test-project',
      route: '/orgs/[orgSlug]/projects/[appSubdomain]',
      asPath: '/orgs/xyz/projects/test-project',
      isLocaleDomain: false,
      isReady: true,
      isPreview: false,
      query: {
        orgSlug: 'xyz',
        appSubdomain: 'test-project',
        dataSourceSlug: 'default',
      },
      push: vi.fn(),
      replace: vi.fn(),
      reload: vi.fn(),
      back: vi.fn(),
      prefetch: vi.fn(),
      beforePopState: vi.fn(),
      events: { on: vi.fn(), off: vi.fn(), emit: vi.fn() },
      isFallback: false,
      forward: vi.fn(),
    });
  });

  afterEach(() => {
    server.resetHandlers();
  });

  afterAll(() => {
    server.close();
  });

  it('condition inside a relationship node uses the resolved relationship table as context', async () => {
    render(
      <TestWrapper
        defaultValues={{
          rule: group('_and', [
            condition('title'),
            relationshipNode('author', group('_and', [condition('name')])),
          ]),
        }}
      >
        <VisualRuleEditor schema="public" table="books" name="rule" />
      </TestWrapper>,
    );

    // Root condition resolves 'title' from the books table
    expect(await screen.findByText('title')).toBeInTheDocument();
    // Condition inside the 'author' relationship resolves 'name' from the authors table
    expect(await screen.findByText('name')).toBeInTheDocument();
  });

  it('nested relationship node uses the outer relationship resolved table as context', async () => {
    render(
      <TestWrapper
        defaultValues={{
          rule: group('_and', [
            relationshipNode(
              'author',
              group('_and', [
                condition('name'),
                relationshipNode('books', group('_and', [condition('title')])),
              ]),
            ),
          ]),
        }}
      >
        <VisualRuleEditor schema="public" table="books" name="rule" />
      </TestWrapper>,
    );

    // Condition inside 'author' relationship resolves 'name' from the authors table
    expect(await screen.findByText('name')).toBeInTheDocument();
    // Condition inside the nested 'books' relationship resolves 'title' from the books table
    expect(await screen.findByText('title')).toBeInTheDocument();
  });

  it('offers root-table columns with ["$", col] and preserves root references when re-picked inside a relationship (#5073)', async () => {
    let getValues: (() => Record<string, unknown>) | undefined;

    render(
      <TestWrapper
        defaultValues={{
          rule: group('_and', [
            relationshipNode(
              'author',
              group('_and', [condition('id', '_ceq', ['$', 'id'])]),
            ),
          ]),
        }}
        onFormReady={(fn) => {
          getValues = fn;
        }}
      >
        <VisualRuleEditor schema="public" table="books" name="rule" />
      </TestWrapper>,
    );

    const user = new TestUserEvent();

    // Wait for the relationship target (`author -> authors`) to resolve before opening the picker
    await screen.findByText('author');

    // A root-table reference ["$", "id"] must render distinctly from same-table ["id"]
    const valueTrigger = await screen.findByRole('combobox', {
      name: /\$\.id/i,
    });
    expect(valueTrigger).toHaveTextContent('$.id');

    // Opening the picker must list both root table (books) and related table (authors) columns
    await waitFor(async () => {
      await user.click(screen.getByRole('combobox', { name: /\$\.id/i }));
      expect(screen.getByRole('listbox')).toBeInTheDocument();
    });

    const listbox = screen.getByRole('listbox');
    expect(
      await within(listbox).findByText('Root table (books)'),
    ).toBeInTheDocument();
    expect(
      await within(listbox).findByText('Current table (authors)'),
    ).toBeInTheDocument();
    expect(within(listbox).getByText('$.author_id')).toBeInTheDocument();
    expect(within(listbox).getByText('name')).toBeInTheDocument();

    // Re-picking the root column must keep ["$", "id"] rather than degrading to ["id"]
    await user.click(within(listbox).getByText('$.id'));
    await waitFor(() => {
      const rule = getValues?.().rule as GroupNode;
      const rel = rule.children[0] as RelationshipNode;
      const cond = rel.child.children[0] as ConditionNode;
      expect(cond.value).toStrictEqual(['$', 'id']);
    });

    // Picking a root-only column writes ["$", "author_id"]
    await user.click(screen.getByRole('combobox', { name: /\$\.id/i }));
    const listbox2 = await screen.findByRole('listbox');
    await user.click(await within(listbox2).findByText('$.author_id'));
    await waitFor(() => {
      const rule = getValues?.().rule as GroupNode;
      const rel = rule.children[0] as RelationshipNode;
      const cond = rel.child.children[0] as ConditionNode;
      expect(cond.value).toStrictEqual(['$', 'author_id']);
    });

    // Picking a current-table column writes ["name"]
    await user.click(screen.getByRole('combobox', { name: /\$\.author_id/i }));
    const listbox3 = await screen.findByRole('listbox');
    await user.click(await within(listbox3).findByText('name'));
    await waitFor(() => {
      const rule = getValues?.().rule as GroupNode;
      const rel = rule.children[0] as RelationshipNode;
      const cond = rel.child.children[0] as ConditionNode;
      expect(cond.value).toStrictEqual(['name']);
    });
  });

  it('distinguishes root and current table columns even when nested back into the root table (books -> author -> books)', async () => {
    let getValues: (() => Record<string, unknown>) | undefined;

    render(
      <TestWrapper
        defaultValues={{
          rule: group('_and', [
            relationshipNode(
              'author',
              group('_and', [
                relationshipNode(
                  'books',
                  group('_and', [condition('title', '_ceq', ['title'])]),
                ),
              ]),
            ),
          ]),
        }}
        onFormReady={(fn) => {
          getValues = fn;
        }}
      >
        <VisualRuleEditor schema="public" table="books" name="rule" />
      </TestWrapper>,
    );

    const user = new TestUserEvent();

    // Wait for both column trigger ("title") and value trigger ("title") to resolve
    await waitFor(() => {
      expect(
        screen.getAllByRole('combobox', { name: /^title$/i }).length,
      ).toBeGreaterThanOrEqual(2);
    });

    const valueTriggers = screen.getAllByRole('combobox', { name: /^title$/i });
    const valueTrigger = valueTriggers[valueTriggers.length - 1];
    await user.click(valueTrigger);

    const listbox = await screen.findByRole('listbox');
    await user.click(await within(listbox).findByText('$.title'));

    await waitFor(() => {
      const rule = getValues?.().rule as GroupNode;
      const outerRel = rule.children[0] as RelationshipNode;
      const innerRel = outerRel.child.children[0] as RelationshipNode;
      const cond = innerRel.child.children[0] as ConditionNode;
      expect(cond.value).toStrictEqual(['$', 'title']);
    });
  });
});
