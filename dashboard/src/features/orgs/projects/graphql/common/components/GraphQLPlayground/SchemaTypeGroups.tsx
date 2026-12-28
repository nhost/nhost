import { useDocExplorerActions } from '@graphiql/plugin-doc-explorer';
import type {
  GraphQLNamedType,
  GraphQLObjectType,
  GraphQLSchema,
} from 'graphql';
import { ChevronRight } from 'lucide-react';
import { type ReactNode, useMemo, useState } from 'react';
import { PLAYGROUND_SECTION_TITLE_CLASSES } from '@/features/orgs/projects/graphql/common/constants/playground';
import { getMemberCount } from '@/features/orgs/projects/graphql/common/utils/describeSchemaType';
import { groupSchemaTypes } from '@/features/orgs/projects/graphql/common/utils/groupSchemaTypes';
import { cn } from '@/lib/utils';
import TypeName from './TypeName';

/**
 * A section title with its count after it, like "Tables 12". With `onToggle`
 * the title folds its section: the button goes inside the heading, so screen
 * readers still list it as one.
 */
export function SectionTitle({
  title,
  count,
  expanded,
  onToggle,
}: {
  title: string;
  count?: number;
  expanded?: boolean;
  onToggle?: VoidFunction;
}) {
  const text = (
    <>
      {title}
      {count !== undefined && (
        <span className="ml-1.5 font-normal tracking-normal">{count}</span>
      )}
    </>
  );

  if (!onToggle) {
    return <h2 className={PLAYGROUND_SECTION_TITLE_CLASSES}>{text}</h2>;
  }

  return (
    <h2>
      {/* The title's classes go on the button: buttons reset text-transform. */}
      <button
        type="button"
        aria-expanded={expanded}
        onClick={onToggle}
        className={cn(
          PLAYGROUND_SECTION_TITLE_CLASSES,
          'flex items-center gap-1 text-left',
        )}
      >
        <span>{text}</span>
        <ChevronRight
          aria-hidden="true"
          className={cn(
            'size-4 text-muted-foreground transition-transform',
            expanded && 'rotate-90',
          )}
        />
      </button>
    </h2>
  );
}

// One type per row: the whole row is the link, with its field count on the
// right and an arrow on hover. Opens the type the same way GraphiQL's own
// type links do, so the breadcrumb keeps working.
function TypeRow({
  type,
  label,
}: {
  type: GraphQLNamedType;
  label?: ReactNode;
}) {
  const { push } = useDocExplorerActions();
  const count = getMemberCount(type);

  return (
    <li>
      <button
        type="button"
        onClick={() => push({ name: type.name, def: type })}
        className="group -mx-2 flex w-[calc(100%+1rem)] items-center gap-3 rounded-md px-2 py-1.5 text-left text-sm hover:bg-accent"
      >
        <span className="min-w-0 flex-1 truncate">
          {label ?? <TypeName type={type} />}
        </span>
        {count && (
          <span className="shrink-0 text-muted-foreground text-xs">
            {count}
          </span>
        )}
        <ChevronRight
          aria-hidden="true"
          className="size-4 shrink-0 text-muted-foreground opacity-0 transition-opacity group-hover:opacity-100"
        />
      </button>
    </li>
  );
}

function TypeRows({ types }: { types: GraphQLNamedType[] }) {
  return (
    <ul className="flex flex-col">
      {types.map((type) => (
        <TypeRow key={type.name} type={type} />
      ))}
    </ul>
  );
}

/**
 * The Docs start page, in place of GraphiQL's root types and single list of
 * every type: root types, then tables, then the helper types Hasura
 * generates for each table (filters, inputs, aggregates…), folded away.
 */
export default function SchemaTypeGroups({
  schema,
}: {
  schema: GraphQLSchema;
}) {
  const [showOtherTypes, setShowOtherTypes] = useState(false);
  const { tables, otherTypes } = useMemo(
    () => groupSchemaTypes(schema),
    [schema],
  );

  const rootTypes: { operation: string; type: GraphQLObjectType }[] = [];

  for (const [operation, type] of [
    ['query', schema.getQueryType()],
    ['mutation', schema.getMutationType()],
    ['subscription', schema.getSubscriptionType()],
  ] as const) {
    if (type) {
      rootTypes.push({ operation, type });
    }
  }

  return (
    <div className="flex flex-col gap-6">
      <section className="flex flex-col gap-2">
        <SectionTitle title="Root types" />
        <ul className="flex flex-col">
          {rootTypes.map(({ operation, type }) => (
            <TypeRow
              key={operation}
              type={type}
              label={
                <>
                  <span className="text-[oklch(var(--accent-blue))]">
                    {operation}
                  </span>
                  : <TypeName type={type} />
                </>
              }
            />
          ))}
        </ul>
      </section>

      {tables.length > 0 && (
        <section className="flex flex-col gap-2">
          <SectionTitle title="Tables" count={tables.length} />
          <TypeRows types={tables} />
        </section>
      )}

      <section className="flex flex-col gap-2">
        <SectionTitle
          title="Other types"
          count={otherTypes.length}
          expanded={showOtherTypes}
          onToggle={() => setShowOtherTypes((value) => !value)}
        />
        {showOtherTypes && <TypeRows types={otherTypes} />}
      </section>
    </div>
  );
}
