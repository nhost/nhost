// biome-ignore lint/style/noExcessiveLinesPerFile: existing violation; split this file when you change it. Never add new suppressions for this rule.
import { flexRender } from '@tanstack/react-table';
import { Copy } from 'lucide-react';
import type {
  FocusEvent,
  KeyboardEvent,
  MouseEvent,
  PropsWithChildren,
} from 'react';
import { useEffect, useState } from 'react';
import { useDialog } from '@/components/common/DialogProvider';
import { Button } from '@/components/ui/v3/button';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/v3/tooltip';
import type {
  DataBrowserGridCell,
  DataBrowserGridCellProps,
} from '@/features/orgs/projects/database/dataGrid/types/dataBrowser';
import type { UnknownDataGridRow } from '@/features/orgs/projects/storage/dataGrid/components/DataGrid';
import {
  ACTIONS_COLUMN_ID,
  SELECTION_COLUMN_ID,
} from '@/features/orgs/projects/storage/dataGrid/components/DataGrid';
import { cn, isNotEmptyValue } from '@/lib/utils';
import { copy } from '@/utils/copy';
import { getCaughtErrorMessage } from '@/utils/getCaughtErrorMessage';
import { triggerToast } from '@/utils/toast';
import DataGridCellProvider from './DataGridCellProvider';
import useDataGridCell from './useDataGridCell';

type DataGridCellValue = string | number | boolean | undefined | null;

export interface CommonDataGridCellProps<
  TData extends UnknownDataGridRow,
  TValue = DataGridCellValue,
> extends DataBrowserGridCellProps<TData, TValue> {
  /**
   * Function that is called when the cell is saved.
   */
  onSave?: (
    value: TValue,
    options?: { reset?: 'null' | 'default' },
  ) => Promise<void>;
  /**
   * Optimistic value for the cell.
   */
  optimisticValue?: TValue;
  /**
   * Function to be called when the optimistic value should be changed.
   */
  onOptimisticValueChange?: (value: TValue) => void;
  /**
   * Temporary value for the cell. This is used for storing the current input
   * value, that should be later saved as an optimistic value before saving the
   * data.
   */
  temporaryValue?: TValue;
  /**
   * Function to be called when the temporary value should be changed.
   */
  onTemporaryValueChange?: (value: TValue) => void;
}

export interface DataGridCellProps<
  TData extends UnknownDataGridRow = UnknownDataGridRow,
> {
  /**
   * Current cell's props.
   */
  cell: DataBrowserGridCell<TData, unknown>;
}
// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
function DataGridCellContent<
  TData extends UnknownDataGridRow = UnknownDataGridRow,
>({ cell }: PropsWithChildren<DataGridCellProps<TData>>) {
  const originalValue = cell.getValue<DataGridCellValue>();
  const {
    column: { id, columnDef },
    row,
  } = cell;
  const { onCellEdit, isNullable, isEditable, baseType, isArray } =
    columnDef.meta || {};
  const isBooleanColumn = baseType === 'boolean' && !isArray;
  const { openAlertDialog } = useDialog();

  const [optimisticValue, setOptimisticValue] = useState(originalValue);
  const [temporaryValue, setTemporaryValue] = useState(originalValue);

  useEffect(() => {
    setOptimisticValue(originalValue);
    setTemporaryValue(originalValue);
  }, [originalValue]);

  const {
    cellRef,
    inputRef,
    focusCell,
    focusInput,
    blurInput,
    clickInput,
    isEditing,
    isSelected,
    selectCell,
    deselectCell,
    cancelEditCell,
    editCell,
    focusPrevCell,
    focusNextCell,
  } = useDataGridCell();

  function activateInput() {
    editCell();

    if (isBooleanColumn) {
      clickInput();
    } else {
      focusInput();
    }
  }

  async function handleClick(event: MouseEvent<HTMLDivElement>) {
    if (!isEditable || isEditing) {
      return;
    }

    if (event.detail === 2 && !isBooleanColumn) {
      editCell();
      await focusInput();
    }
  }

  function handleFocus() {
    if (!isEditable) {
      return;
    }

    selectCell();
  }

  async function handleSave(
    value: DataGridCellValue,
    options: { reset?: 'null' | 'default' } = {},
  ) {
    if (!onCellEdit) {
      return;
    }

    function normalize(v: DataGridCellValue) {
      if (v === null || v === undefined) {
        return null;
      }
      if (typeof v === 'object') {
        return JSON.stringify(v);
      }
      return String(v);
    }

    const normalizedValue = normalize(value);
    const normalizedOptimisticValue = normalize(optimisticValue);

    // We are making sure that optimistic value is not equal to the current
    // value. If it is, we are not going to save the value.
    const escapeNewlines = (v: string | null) =>
      v === null ? null : v.replace(/\n/gi, '\\n');

    if (
      escapeNewlines(normalizedValue) ===
        escapeNewlines(normalizedOptimisticValue) &&
      !options.reset
    ) {
      return;
    }

    // In case of an error, we need to reset optimistic value
    const latestOptimisticValue = optimisticValue;

    setOptimisticValue(value);

    try {
      const data = await onCellEdit({
        row,
        columnsToUpdate: {
          [id]: {
            value: options.reset ? undefined : value,
            reset: options.reset,
          },
        },
      });

      focusCell();
      cancelEditCell();
      // Syncing optimistic value with server-side value
      setTemporaryValue(data.original[id.toString()] as DataGridCellValue);
      setOptimisticValue(data.original[id.toString()] as DataGridCellValue);
    } catch (error) {
      triggerToast(
        `Error: ${getCaughtErrorMessage(error, 'Unknown error occurred.')}`,
      );

      // Resetting values
      setTemporaryValue(latestOptimisticValue);
      setOptimisticValue(latestOptimisticValue);
      activateInput();
    }
  }

  async function handleBlur(event: FocusEvent<HTMLDivElement>) {
    // We are deselecting cell only if focus target is not a descendant of it.
    const isTargetDropdownMenu =
      event.relatedTarget?.id === cell.id ||
      event.relatedTarget?.parentElement?.id === cell.id;

    if (
      !isEditable ||
      event.currentTarget.contains(event.relatedTarget) ||
      (isEditing && isBooleanColumn && isTargetDropdownMenu)
    ) {
      return;
    }

    if (!isBooleanColumn) {
      await handleSave(temporaryValue);
    }
    deselectCell();
  }

  function resetCell() {
    if (!isNullable) {
      return;
    }

    openAlertDialog({
      title: 'Set value to null',
      payload: (
        <p>
          Are you sure you want to set this cell to <strong>null</strong>?
        </p>
      ),
      props: {
        primaryButtonText: 'Set to null',
        primaryButtonColor: 'error',
        onPrimaryAction: async () => {
          await handleSave(null, { reset: 'null' });
          focusCell();
        },
      },
    });
  }

  // biome-ignore lint/complexity/noExcessiveCognitiveComplexity: existing violation; split this function when you change it. Never add new suppressions for this rule.
  async function handleKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    if (!isEditable) {
      return;
    }

    // Resetting temporary value and focusing cell on Escape when input field is
    // focused
    if (event.key === 'Escape' && event.target === inputRef.current) {
      setTemporaryValue(optimisticValue);
      await focusCell();
      cancelEditCell();
    }

    // Activating input field on Enter
    if (event.key === 'Enter' && event.target === cellRef.current) {
      activateInput();
    }

    // Focusing next cell on Tab
    if (event.key === 'Tab' && !event.shiftKey) {
      event.stopPropagation();
      const nextCellAvailable = focusNextCell();

      if (!nextCellAvailable) {
        event.preventDefault();
        event.stopPropagation();
        await blurInput();
        await focusCell();
      }
    }

    // Focusing previous cell on Shift-Tab
    if (event.key === 'Tab' && event.shiftKey) {
      event.stopPropagation();
      const prevCellAvailable = focusPrevCell();

      if (!prevCellAvailable) {
        event.preventDefault();
        event.stopPropagation();
        await blurInput();
        await focusCell();
      }
    }

    // Initiating cell reset when cell is focused
    if (event.key === 'Backspace' && event.target === cellRef.current) {
      resetCell();
    }
  }

  const cellProps = {
    ...cell.getContext(),
    onSave: handleSave,
    optimisticValue,
    onOptimisticValueChange: setOptimisticValue,
    temporaryValue,
    onTemporaryValueChange: setTemporaryValue,
  };

  const content = (
    // biome-ignore lint/a11y/useSemanticElements: need to add event handler to static element
    <div
      ref={cellRef}
      className={cn(
        'group !inline-flex items-center bg-inherit font-display text-xs',
        'border-r-1 border-b-0',
        'scroll-mt-[57px] scroll-ml-8',
        'border-r-transparent last:border-r-data-table-border-color',
        'relative grid w-full cursor-default grid-flow-col items-center gap-1 border-divider px-2 py-1.5 text-primary-text',
        cell.column.id === SELECTION_COLUMN_ID &&
          'sticky left-0 z-20 justify-center px-0',
        cell.column.id === ACTIONS_COLUMN_ID &&
          'sticky right-0 z-20 justify-center border-l-1 bg-inherit px-0',
        isEditable &&
          'focus-within:outline-none focus-within:ring-0 focus:ring-0',
        isSelected && 'shadow-outline',
        isEditing && 'shadow-outline-dark',
      )}
      style={{
        width: cell.column.getSize(),
        right: cell.column.id === ACTIONS_COLUMN_ID ? 0 : undefined,
      }}
      onFocus={handleFocus}
      onBlur={handleBlur}
      onKeyDown={handleKeyDown}
      tabIndex={isEditable ? 0 : undefined}
      onClick={handleClick}
      role="cell"
      id={cell.id}
    >
      {flexRender(cell.column.columnDef.cell, cellProps)}
      {id !== 'preview-column' &&
        !isBooleanColumn &&
        isNotEmptyValue(optimisticValue) && (
          <Tooltip>
            <TooltipTrigger asChild>
              <Button
                variant="subtle"
                size="icon-sm"
                onClick={(event) => {
                  event.stopPropagation();

                  const copiableValue =
                    typeof optimisticValue === 'object'
                      ? JSON.stringify(optimisticValue)
                      : String(optimisticValue).replace(/\\n/gi, '\n');

                  copy(copiableValue, 'Value');
                }}
                className="-ml-px shrink-0 opacity-0 group-hover:opacity-100"
                aria-label="Copy value"
              >
                <Copy className="h-4 w-4" />
              </Button>
            </TooltipTrigger>
            <TooltipContent side="top">Copy value</TooltipContent>
          </Tooltip>
        )}
    </div>
  );

  if (
    id === 'preview-column' ||
    isBooleanColumn ||
    !isNotEmptyValue(optimisticValue)
  ) {
    return content;
  }

  const cellPreview =
    typeof optimisticValue === 'object'
      ? JSON.stringify(optimisticValue)
      : String(optimisticValue);

  return (
    <Tooltip delayDuration={1000}>
      <TooltipTrigger asChild>{content}</TooltipTrigger>
      <TooltipContent
        side="bottom"
        align="center"
        className="max-w-sm break-words"
      >
        {cellPreview}
      </TooltipContent>
    </Tooltip>
  );
}

export default function DataGridCell<
  TData extends UnknownDataGridRow = UnknownDataGridRow,
>(props: PropsWithChildren<DataGridCellProps<TData>>) {
  return (
    <DataGridCellProvider>
      <DataGridCellContent {...props} />
    </DataGridCellProvider>
  );
}
