import {
  type ColumnSizingState,
  flexRender,
  getCoreRowModel,
  getExpandedRowModel,
  getSortedRowModel,
  type SortingState,
  useReactTable,
} from '@tanstack/react-table';
import { Fragment, useMemo, useState } from 'react';
import { Skeleton } from '@/components/ui/v3/skeleton';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/v3/table';
import type { EventsSection } from '@/features/orgs/projects/events/common/types';
import { OneOffInvocationLogsDataTable } from '@/features/orgs/projects/events/one-offs/components/OneOffInvocationLogsDataTable';
import { cn, isNotEmptyValue } from '@/lib/utils';
import type { ScheduledEventLogEntry } from '@/utils/hasura-api/generated/schemas';
import { createOneOffEventsDataTableColumns } from './oneOffEventsDataTableColumns';

interface OneOffEventsDataTableProps {
  eventLogsSection: EventsSection;
  onEventLogsSectionChange: (value: EventsSection) => void;
  data: ScheduledEventLogEntry[] | undefined;
  isLoading: boolean;
  limit: number;
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function OneOffEventsDataTable({
  eventLogsSection,
  onEventLogsSectionChange,
  data,
  isLoading,
  limit,
}: OneOffEventsDataTableProps) {
  const [sorting, setSorting] = useState<SortingState>([
    { id: 'scheduled_time', desc: true },
  ]);
  const [columnSizing, setColumnSizing] = useState<ColumnSizingState>({});

  const columns = useMemo(
    () =>
      createOneOffEventsDataTableColumns({
        eventLogsSection,
        onEventLogsSectionChange,
      }),
    [eventLogsSection, onEventLogsSectionChange],
  );

  const table = useReactTable({
    data: data ?? [],
    columns,
    state: {
      sorting,
      columnSizing,
    },
    getRowId: (row) => row.id,
    onSortingChange: setSorting,
    enableColumnResizing: true,
    columnResizeMode: 'onChange',
    onColumnSizingChange: setColumnSizing,
    getCoreRowModel: getCoreRowModel(),
    getSortedRowModel: getSortedRowModel(),
    getExpandedRowModel: getExpandedRowModel(),
    getRowCanExpand: () => true,
  });

  const skeletonRowKeys = useMemo(
    () => Array.from({ length: limit }, (_, index) => `s${index + 1}`),
    [limit],
  );

  return (
    <Table
      containerClassName="overflow-visible"
      className="w-auto caption-bottom border-separate border-spacing-0 border-r-1 border-b-1 text-sm"
    >
      <TableHeader className="sticky top-0 z-30">
        {table.getHeaderGroups().map((headerGroup) => (
          <TableRow
            key={headerGroup.id}
            className="!border-0 hover:bg-transparent"
          >
            {headerGroup.headers.map((header, index) => {
              const isLast = index === headerGroup.headers.length - 1;
              return (
                <TableHead
                  key={header.id}
                  className={cn(
                    'group relative bg-background font-bold font-display text-primary-text text-xs',
                    '!h-8 p-0',
                    index === 0 ? 'pl-2' : '',
                    'border-b-1',
                    !isLast && 'border-r-1',
                  )}
                  style={{
                    width: header.getSize(),
                  }}
                >
                  {header.isPlaceholder
                    ? null
                    : flexRender(
                        header.column.columnDef.header,
                        header.getContext(),
                      )}

                  {header.column.getCanResize() && (
                    <button
                      type="button"
                      aria-label={`Resize column ${header.column.id}`}
                      onMouseDown={header.getResizeHandler()}
                      onTouchStart={header.getResizeHandler()}
                      onDoubleClick={() => header.column.resetSize()}
                      className={cn(
                        'absolute top-0 right-0 z-20 h-full w-2',
                        'cursor-col-resize touch-none select-none',
                        'border-0 bg-transparent p-0',
                        'group-hover:bg-border group-active:bg-border motion-safe:transition-colors',
                        header.column.getIsResizing() && 'bg-border',
                      )}
                    />
                  )}
                </TableHead>
              );
            })}
          </TableRow>
        ))}
      </TableHeader>
      <TableBody>
        {isLoading &&
          skeletonRowKeys.map((key) => (
            <TableRow
              key={`skeleton-${key}`}
              className="border-0 hover:bg-muted/60 [&:last-child>td]:border-b-0 [&>td]:border-b-1 [&>td]:border-b-data-table-border-color"
            >
              {table.getAllLeafColumns().map((col) => (
                <TableCell
                  key={`skeleton-cell-${col.id}`}
                  style={{ width: col.getSize() }}
                  className="bg-inherit p-2 px-2"
                >
                  <Skeleton className="h-4 w-full" />
                </TableCell>
              ))}
            </TableRow>
          ))}

        {!isLoading &&
          isNotEmptyValue(table.getRowModel().rows) &&
          table.getRowModel().rows.map((row) => (
            <Fragment key={row.id}>
              <TableRow
                aria-expanded={row.getIsExpanded()}
                className={cn(
                  'border-0',
                  'hover:bg-muted/60 [&:last-child>td]:border-b-0 [&>td]:border-b-1 [&>td]:border-b-data-table-border-color',
                  row.getIsExpanded() &&
                    'bg-table-selected hover:bg-table-selected',
                )}
              >
                {row.getVisibleCells().map((cell) => (
                  <TableCell
                    key={cell.id}
                    className={cn('bg-inherit px-2', {
                      'max-w-0 truncate':
                        cell.column.id === 'id' ||
                        cell.column.id === 'scheduled_time' ||
                        cell.column.id === 'comment' ||
                        cell.column.id === 'webhook_conf',
                      'group/cell':
                        cell.column.id === 'id' ||
                        cell.column.id === 'webhook_conf',
                      'p-1': cell.column.id === 'actions',
                    })}
                  >
                    {flexRender(cell.column.columnDef.cell, cell.getContext())}
                  </TableCell>
                ))}
              </TableRow>
              {row.getIsExpanded() && (
                <TableRow key={`${row.id}-expanded`} className="border-0">
                  <TableCell colSpan={columns.length} className="p-0">
                    <OneOffInvocationLogsDataTable eventId={row.id} />
                  </TableCell>
                </TableRow>
              )}
            </Fragment>
          ))}

        {!isLoading && table.getRowModel().rows?.length === 0 && (
          <TableRow className="border-0">
            <TableCell colSpan={columns.length} className="h-24 text-center">
              No results.
            </TableCell>
          </TableRow>
        )}
      </TableBody>
    </Table>
  );
}
