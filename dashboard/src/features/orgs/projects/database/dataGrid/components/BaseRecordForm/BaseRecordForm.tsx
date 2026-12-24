import { useEffect } from 'react';
import { useFormContext } from 'react-hook-form';
import { useDialog } from '@/components/common/DialogProvider';
import { Form } from '@/components/form/Form';
import { ButtonWithLoading as Button } from '@/components/ui/v3/button';
import { DatabaseRecordInputGroup } from '@/features/orgs/projects/database/dataGrid/components/DatabaseRecordInputGroup';
import type {
  ColumnInsertOptions,
  DataBrowserColumnMetadata,
  ForeignKeyRelation,
} from '@/features/orgs/projects/database/dataGrid/types/dataBrowser';
import {
  getPickerRelations,
  requiresRecordValue,
} from '@/features/orgs/projects/database/dataGrid/utils/foreignKeyPicker';
import { getColumnInsertOptions } from '@/features/orgs/projects/database/dataGrid/utils/recordFormValues';
import { cn } from '@/lib/utils';
import type { DialogFormProps } from '@/types/common';

export interface BaseRecordFormProps extends DialogFormProps {
  /**
   * The columns of the table.
   */
  columns: DataBrowserColumnMetadata[];
  foreignKeyRelations?: ForeignKeyRelation[];
  /**
   * Function to be called when the form is submitted.
   */
  onSubmit: (values: Record<string, ColumnInsertOptions>) => Promise<void>;
  /**
   * Function to be called when the operation is cancelled.
   */
  onCancel?: () => void;
  /**
   * Submit button text.
   *
   * @default 'Save'
   */
  submitButtonText?: string;
  /**
   * Whether to disable submit until the form has dirty fields.
   *
   * @default false
   */
  disableSubmitWhenPristine?: boolean;
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function BaseRecordForm({
  columns,
  foreignKeyRelations = [],
  onSubmit: handleExternalSubmit,
  onCancel,
  submitButtonText = 'Save',
  disableSubmitWhenPristine = false,
  location,
}: BaseRecordFormProps) {
  const { onDirtyStateChange } = useDialog();
  const generatedColumnsCount = columns.filter((c) => c.isGenerated).length;
  const pickerRelations = getPickerRelations(columns, foreignKeyRelations);
  const requiredRelationColumns = new Set(
    pickerRelations
      .filter((relation) =>
        columns.some(
          (column) =>
            relation.columns.includes(column.id) && requiresRecordValue(column),
        ),
      )
      .flatMap((relation) => relation.columns),
  );

  const { requiredColumns, optionalColumns } = columns.reduce<{
    requiredColumns: DataBrowserColumnMetadata[];
    optionalColumns: DataBrowserColumnMetadata[];
  }>(
    (accumulator, column) => {
      if (column.isGenerated) {
        return accumulator;
      }

      if (
        requiresRecordValue(column) ||
        requiredRelationColumns.has(column.id)
      ) {
        return {
          ...accumulator,
          requiredColumns: [...accumulator.requiredColumns, column],
        };
      }

      return {
        ...accumulator,
        optionalColumns: [...accumulator.optionalColumns, column],
      };
    },
    {
      requiredColumns: [],
      optionalColumns: [],
    },
  );

  const {
    formState: { isSubmitting, dirtyFields },
  } = useFormContext();

  // react-hook-form's isDirty gets true even if an input field is focused, then
  // immediately unfocused - we can't rely on that information
  const isDirty = Object.keys(dirtyFields).length > 0;
  const isSubmitDisabled =
    isSubmitting || (disableSubmitWhenPristine && !isDirty);

  useEffect(() => {
    onDirtyStateChange(isDirty, location);
  }, [isDirty, location, onDirtyStateChange]);

  // Stores columns in a map to have constant time lookup. This is necessary
  // for tables with many columns.
  const gridColumnMap = columns.reduce(
    (map, column) => map.set(column.id, column),
    new Map<string, DataBrowserColumnMetadata>(),
  );

  if (!columns?.length) {
    return (
      <p className="px-10">This table doesn&apos;t contain any columns.</p>
    );
  }

  async function handleSubmit(columnValues: Record<string, unknown>) {
    const columnIds = Object.keys(columnValues);

    const insertableValues: Record<string, ColumnInsertOptions> =
      columnIds.reduce((options, columnId) => {
        const gridColumn = gridColumnMap.get(columnId);

        if (!gridColumn || gridColumn.isGenerated) {
          return options;
        }

        return {
          ...options,
          [columnId]: getColumnInsertOptions(
            gridColumn,
            columnValues[columnId],
          ),
        };
      }, {});

    await handleExternalSubmit(insertableValues);
  }

  return (
    <Form
      className="flex flex-auto flex-col content-between overflow-hidden border-t-1"
      onSubmit={handleSubmit}
    >
      <div className="relative flex-auto overflow-y-auto">
        {requiredColumns.length > 0 && (
          <DatabaseRecordInputGroup
            columns={requiredColumns}
            pickerRelations={pickerRelations}
            className="px-6"
            autoFocusFirstInput
          />
        )}

        {optionalColumns.length > 0 && (
          <DatabaseRecordInputGroup
            title="Optional columns"
            description="These columns are nullable and don't require a value."
            columns={optionalColumns}
            pickerRelations={pickerRelations}
            autoFocusFirstInput={requiredColumns.length === 0}
            className={cn(
              'px-6 pt-3',
              requiredColumns.length > 0 ? 'border-t-1' : 'border-t-0',
            )}
          />
        )}
      </div>

      {generatedColumnsCount > 0 && (
        <p className="border-t-1 px-6 py-2 text-muted-foreground text-sm">
          {generatedColumnsCount} generated column
          {generatedColumnsCount > 1 ? 's' : ''} omitted
        </p>
      )}

      <div className="box grid flex-shrink-0 grid-flow-col justify-between gap-3 border-t-1 p-2">
        <Button
          variant="outline"
          type="button"
          size="sm"
          onClick={onCancel}
          tabIndex={isDirty ? -1 : 0}
        >
          Cancel
        </Button>

        <Button
          loading={isSubmitting}
          disabled={isSubmitDisabled}
          size="sm"
          type="submit"
          className="justify-self-end"
        >
          {submitButtonText}
        </Button>
      </div>
    </Form>
  );
}
