import { CommandLoading } from 'cmdk';
import { Check, ChevronsUpDown } from 'lucide-react';
import { useState } from 'react';
import { useController, useFormContext } from 'react-hook-form';
import { Button } from '@/components/ui/v3/button';
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/components/ui/v3/command';
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/v3/popover';
import {
  type FetchTableSchemaReturnType,
  useTableSchemaQuery,
} from '@/features/orgs/projects/database/common/hooks/useTableSchemaQuery';
import { ColumnAutocomplete } from '@/features/orgs/projects/database/dataGrid/components/ColumnAutocomplete';
import { cn } from '@/lib/utils';

export interface ColumnComparisonSelectorProps {
  name: string;
  selectedTablePath: string;
  schema: string;
  table: string;
  rootSchema?: string;
  rootTable?: string;
  isNested?: boolean;
  className?: string;
}

type SchemaColumns = NonNullable<FetchTableSchemaReturnType['columns']>;

interface ColumnOptionGroupProps {
  heading: string;
  tableLabel: string;
  columns: SchemaColumns;
  isRootGroup: boolean;
  isGroupSelected: boolean;
  selectedColumnName: string;
  onSelectColumn: (columnName: string) => void;
}

function isRootColumnReference(value: unknown): boolean {
  return Array.isArray(value) && value.length >= 2 && value[0] === '$';
}

function getColumnName(value: unknown): string {
  if (Array.isArray(value) && value.length > 0) {
    const last = value[value.length - 1];
    return typeof last === 'string' ? last : '';
  }

  return typeof value === 'string' ? value : '';
}

function formatTriggerLabel(value: unknown): string {
  const columnName = getColumnName(value);

  if (!columnName) {
    return 'Select a column';
  }

  return isRootColumnReference(value) ? `$.${columnName}` : columnName;
}

function useComparisonColumns(
  schema: string,
  table: string,
  rootSchema?: string,
  rootTable?: string,
) {
  const effectiveRootSchema = rootSchema || schema;
  const effectiveRootTable = rootTable || table;

  const { data: currentTableData, status: currentStatus } = useTableSchemaQuery(
    [`default.${schema}.${table}`],
    {
      schema,
      table,
      queryOptions: {
        enabled: Boolean(schema && table),
        refetchOnWindowFocus: false,
      },
    },
  );

  const { data: rootTableData, status: rootStatus } = useTableSchemaQuery(
    [`default.${effectiveRootSchema}.${effectiveRootTable}`],
    {
      schema: effectiveRootSchema,
      table: effectiveRootTable,
      queryOptions: {
        enabled: Boolean(effectiveRootSchema && effectiveRootTable),
        refetchOnWindowFocus: false,
      },
    },
  );

  return {
    effectiveRootTable,
    currentColumns: currentTableData?.columns ?? [],
    rootColumns: rootTableData?.columns ?? [],
    isLoading: currentStatus === 'loading' || rootStatus === 'loading',
  };
}

function ColumnOptionGroup({
  heading,
  tableLabel,
  columns,
  isRootGroup,
  isGroupSelected,
  selectedColumnName,
  onSelectColumn,
}: ColumnOptionGroupProps) {
  if (columns.length === 0) {
    return null;
  }

  const keyPrefix = isRootGroup ? 'root' : 'current';

  return (
    <CommandGroup heading={heading}>
      {columns.map((column) => {
        const displayLabel = isRootGroup
          ? `$.${column.column_name}`
          : column.column_name;
        const isSelected =
          isGroupSelected && selectedColumnName === column.column_name;

        return (
          <CommandItem
            key={`${keyPrefix}:${column.column_name}`}
            value={isRootGroup ? displayLabel : `current:${column.column_name}`}
            keywords={[column.column_name, tableLabel]}
            onSelect={() => onSelectColumn(column.column_name)}
            className="overflow-x-hidden"
          >
            <Check
              className={cn(
                'mr-2 h-4 w-4',
                isSelected ? 'opacity-100' : 'opacity-0',
              )}
            />
            <div className="flex gap-3">
              <span title={displayLabel} className="line-clamp-2 break-all">
                {displayLabel}
              </span>
              <div className="flex items-center">
                <code className="relative rounded bg-primary px-[0.2rem] font-mono text-white">
                  {column.udt_name || column.column_name}
                </code>
              </div>
            </div>
          </CommandItem>
        );
      })}
    </CommandGroup>
  );
}

function NestedColumnComparisonSelector({
  name,
  schema,
  table,
  rootSchema,
  rootTable,
  className,
}: Omit<ColumnComparisonSelectorProps, 'selectedTablePath' | 'isNested'>) {
  const { setValue, control } = useFormContext();
  const { field } = useController({ name, control });
  const [open, setOpen] = useState(false);

  const { effectiveRootTable, currentColumns, rootColumns, isLoading } =
    useComparisonColumns(schema, table, rootSchema, rootTable);

  const selectedIsRoot = isRootColumnReference(field.value);
  const selectedColumnName = getColumnName(field.value);
  const triggerLabel = formatTriggerLabel(field.value);

  function selectValue(nextValue: string[]) {
    setValue(name, nextValue, { shouldDirty: true });
    setOpen(false);
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild title={triggerLabel}>
        <Button
          variant="outline"
          role="combobox"
          aria-expanded={open}
          className={cn('w-full justify-between', className)}
        >
          <span className="truncate">{triggerLabel}</span>
          <ChevronsUpDown className="ml-2 h-5 w-5 shrink-0 opacity-50" />
        </Button>
      </PopoverTrigger>
      <PopoverContent
        side="bottom"
        align="start"
        className="max-h-[var(--radix-popover-content-available-height)] w-[var(--radix-popover-trigger-width)] p-0"
      >
        <Command>
          <CommandInput autoFocus placeholder="Search column..." />
          <CommandList>
            <CommandEmpty>No options found.</CommandEmpty>
            {isLoading && <CommandLoading>Loading...</CommandLoading>}
            <ColumnOptionGroup
              heading={`Root table (${effectiveRootTable})`}
              tableLabel={effectiveRootTable}
              columns={rootColumns}
              isRootGroup
              isGroupSelected={selectedIsRoot}
              selectedColumnName={selectedColumnName}
              onSelectColumn={(col) => selectValue(['$', col])}
            />
            <ColumnOptionGroup
              heading={`Current table (${table})`}
              tableLabel={table}
              columns={currentColumns}
              isRootGroup={false}
              isGroupSelected={!selectedIsRoot}
              selectedColumnName={selectedColumnName}
              onSelectColumn={(col) => selectValue([col])}
            />
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  );
}

export default function ColumnComparisonSelector({
  name,
  selectedTablePath,
  schema,
  table,
  rootSchema,
  rootTable,
  isNested,
  className,
}: ColumnComparisonSelectorProps) {
  const { setValue, control } = useFormContext();
  const { field } = useController({
    name,
    control,
  });

  if (isNested || isRootColumnReference(field.value)) {
    return (
      <NestedColumnComparisonSelector
        name={name}
        schema={schema}
        table={table}
        rootSchema={rootSchema}
        rootTable={rootTable}
        className={className}
      />
    );
  }

  return (
    <ColumnAutocomplete
      className={className}
      {...field}
      value={getColumnName(field.value)}
      schema={schema}
      table={table}
      disableRelationships
      onChange={({ value }) => {
        if (selectedTablePath && selectedTablePath !== `${schema}.${table}`) {
          // For more information, see https://github.com/hasura/graphql-engine/issues/3459#issuecomment-1085666541
          setValue(name, ['$', value], { shouldDirty: true });
          return;
        }

        setValue(name, [value], { shouldDirty: true });
      }}
    />
  );
}
