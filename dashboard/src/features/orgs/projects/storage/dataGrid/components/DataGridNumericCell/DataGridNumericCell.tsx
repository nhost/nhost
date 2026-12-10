import {
  type ChangeEvent,
  type KeyboardEvent,
  type Ref,
  useEffect,
} from 'react';
import { Input } from '@/components/ui/v3/input';
import { CellResetButtons } from '@/features/orgs/projects/storage/dataGrid/components/CellResetButtons';
import type { UnknownDataGridRow } from '@/features/orgs/projects/storage/dataGrid/components/DataGrid';
import type { CommonDataGridCellProps } from '@/features/orgs/projects/storage/dataGrid/components/DataGridCell';
import { useDataGridCell } from '@/features/orgs/projects/storage/dataGrid/components/DataGridCell';
import { isNotEmptyValue } from '@/lib/utils';

export type DataGridNumericCellProps<TData extends UnknownDataGridRow> =
  CommonDataGridCellProps<TData, number | null>;

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function DataGridNumericCell<TData extends UnknownDataGridRow>({
  onSave,
  optimisticValue,
  temporaryValue,
  onTemporaryValueChange,
  cell: { column },
}: DataGridNumericCellProps<TData>) {
  const { inputRef, isEditing } = useDataGridCell<HTMLInputElement>();

  const baseType = column.columnDef.meta?.baseType;
  const isNullable = column.columnDef.meta?.isNullable;
  const hasDefault = column.columnDef.meta?.defaultValue != null;

  useEffect(() => {
    const controller = new AbortController();
    function preventWheelInNumberInput(event: WheelEvent) {
      event.preventDefault();
    }
    if (inputRef.current) {
      inputRef.current.addEventListener('wheel', preventWheelInNumberInput, {
        passive: false,
        signal: controller.signal,
      });
    }
    return () => controller.abort();
  }, [inputRef.current]);

  // biome-ignore lint/complexity/noExcessiveCognitiveComplexity: existing violation; split this function when you change it. Never add new suppressions for this rule.
  async function handleKeyDown(event: KeyboardEvent<HTMLInputElement>) {
    if (
      event.key === 'ArrowLeft' ||
      event.key === 'ArrowRight' ||
      event.key === 'ArrowUp' ||
      event.key === 'ArrowDown' ||
      event.key === 'Backspace'
    ) {
      event.stopPropagation();
    }
    if (event.key === 'Tab' && !event.shiftKey && (isNullable || hasDefault)) {
      event.stopPropagation();
      return;
    }

    if (isNotEmptyValue(onSave) && typeof temporaryValue !== 'undefined') {
      if (event.key === 'Tab') {
        await onSave?.(temporaryValue);
      }

      if (event.key === 'Enter') {
        await onSave?.(temporaryValue);
      }
    }
  }

  function handleChange(event: ChangeEvent<HTMLInputElement>) {
    if (onTemporaryValueChange) {
      const newValue = isNotEmptyValue(event.target.value)
        ? +event.target.value
        : null;
      onTemporaryValueChange(newValue);
    }
  }

  if (isEditing) {
    const step = baseType === 'integer' ? 1 : 0.1;

    return (
      <div className="absolute top-0 left-0 z-10 h-full w-full">
        <Input
          type="number"
          ref={inputRef as Ref<HTMLInputElement>}
          value={
            temporaryValue !== null && typeof temporaryValue !== 'undefined'
              ? temporaryValue
              : ''
          }
          onChange={handleChange}
          onKeyDown={handleKeyDown}
          wrapperClassName="h-full w-full"
          className="!text-xs h-full w-full resize-none rounded-none border-none px-2 py-1.5 outline-none [appearance:textfield] focus-within:rounded-none focus-within:border-transparent focus-within:bg-background focus-within:shadow-[inset_0_0_0_1.5px_rgba(0,82,205,1)] focus:outline-none focus:ring-0 md:h-full [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none"
          step={step}
        />
        {(isNullable || hasDefault) && (
          <CellResetButtons
            isNullable={isNullable}
            hasDefault={hasDefault}
            onSetNull={() => onSave?.(null, { reset: 'null' })}
            onSetDefault={() => onSave?.(null, { reset: 'default' })}
            className="absolute right-1 bottom-1"
          />
        )}
      </div>
    );
  }

  if (optimisticValue === null || typeof optimisticValue === 'undefined') {
    return <p className="!text-xs truncate text-disabled">null</p>;
  }

  return <p className="!text-xs truncate">{optimisticValue}</p>;
}
