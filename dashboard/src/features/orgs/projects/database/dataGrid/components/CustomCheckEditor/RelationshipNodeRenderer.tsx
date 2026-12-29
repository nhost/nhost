import { X } from 'lucide-react';
import { useMemo } from 'react';
import { useFormContext, useWatch } from 'react-hook-form';
import { useExportMetadata } from '@/features/orgs/projects/common/hooks/useExportMetadata';
import { useTableSchemaQuery } from '@/features/orgs/projects/database/common/hooks/useTableSchemaQuery';
import useColumnGroups from '@/features/orgs/projects/database/dataGrid/components/ColumnAutocomplete/useColumnGroups';
import type { FetchMetadataReturnType } from '@/features/orgs/projects/database/dataGrid/types/dataBrowser';
import { cn } from '@/lib/utils';
import GroupNodeRenderer from './GroupNodeRenderer';
import RelationshipComboBox from './RelationshipComboBox';
import useCustomCheckEditor, {
  CustomCheckEditorContext,
} from './useCustomCheckEditor';

interface RelationshipNodeRendererProps {
  name: string;
  onRemove?: VoidFunction;
  depth?: number;
  maxDepth?: number;
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function RelationshipNodeRenderer({
  name,
  onRemove,
  depth = 0,
  maxDepth,
}: RelationshipNodeRendererProps) {
  const {
    schema: parentSchema,
    table: parentTable,
    rootSchema,
    rootTable,
  } = useCustomCheckEditor();
  const { setValue, getFieldState, formState } = useFormContext();

  const { error: childError } = getFieldState(`${name}.child`, formState);

  const relationshipName: string =
    useWatch({ name: `${name}.relationship` }) ?? '';

  const { data: tableData } = useTableSchemaQuery(
    [`default.${parentSchema}.${parentTable}`],
    {
      schema: parentSchema,
      table: parentTable,
      queryOptions: { refetchOnWindowFocus: false },
    },
  );

  const { data: metadata } = useExportMetadata((data) => {
    const source = data.metadata.sources?.find((s) => s.name === 'default');

    return source
      ? ({
          ...source,
          resourceVersion: data.resource_version,
        } as FetchMetadataReturnType)
      : ({ resourceVersion: data.resource_version } as FetchMetadataReturnType);
  });

  const options = useColumnGroups({
    selectedSchema: parentSchema,
    selectedTable: parentTable,
    tableData,
    metadata,
  });

  const resolvedTarget = useMemo(() => {
    if (!relationshipName) {
      return { schema: '', table: '' };
    }
    const match = options.find(
      (opt) => opt.group === 'relationships' && opt.value === relationshipName,
    );

    if (!match) {
      return { schema: '', table: '' };
    }

    const target = match.metadata?.target as
      | {
          schema: string;
          table: string;
        }
      | undefined;

    return {
      schema: target?.schema || 'public',
      table: target?.table || '',
    };
  }, [relationshipName, options]);

  const contextValue = useMemo(
    () => ({
      schema: resolvedTarget.schema,
      table: resolvedTarget.table,
      rootSchema: rootSchema ?? parentSchema,
      rootTable: rootTable ?? parentTable,
      isNested: true,
    }),
    [
      resolvedTarget.schema,
      resolvedTarget.table,
      rootSchema,
      rootTable,
      parentSchema,
      parentTable,
    ],
  );

  function handleRelationshipChange(value: {
    name: string;
    schema: string;
    table: string;
  }) {
    setValue(`${name}.relationship`, value.name, { shouldDirty: true });
  }

  return (
    <div
      className={cn(
        'group-node relative mt-4 rounded-lg border border-border bg-emerald-50 p-3 pt-5 transition-shadow dark:bg-emerald-950/30 [&:focus-within:not(:has(.group-node:focus-within))]:ring-2 [&:focus-within:not(:has(.group-node:focus-within))]:ring-emerald-400/40 [&:hover:not(:has(.group-node:hover))]:ring-2 [&:hover:not(:has(.group-node:hover))]:ring-emerald-400/30',
      )}
    >
      <div className="absolute -top-3 left-3">
        <span className="rounded-md bg-emerald-600 px-2 py-0.5 font-semibold text-white text-xs uppercase tracking-wide">
          Relationship
        </span>
      </div>

      {onRemove && (
        <button
          type="button"
          onClick={onRemove}
          aria-label="Delete relationship"
          className="absolute top-2 right-2 rounded p-0.5 opacity-50 hover:opacity-100"
        >
          <X className="h-4 w-4" />
        </button>
      )}

      <div className="mb-3 flex items-center gap-2">
        <span className="shrink-0 text-muted-foreground text-sm">
          Relationship:
        </span>
        <RelationshipComboBox
          name={name}
          relationship={relationshipName}
          onChange={handleRelationshipChange}
        />
      </div>

      <CustomCheckEditorContext.Provider value={contextValue}>
        <GroupNodeRenderer
          key={`${resolvedTarget.schema}.${resolvedTarget.table}`}
          name={`${name}.child`}
          depth={depth + 1}
          maxDepth={maxDepth}
        />
      </CustomCheckEditorContext.Provider>

      {childError?.message ? (
        <p className="mt-2 text-destructive text-sm">{childError.message}</p>
      ) : null}
    </div>
  );
}
