import { KeyRound } from 'lucide-react';
import { type ChangeEvent, useEffect, useRef } from 'react';
import { useFormContext } from 'react-hook-form';
import { FormInput } from '@/components/form/FormInput';
import { FormSelect } from '@/components/form/FormSelect';
import { FormTextarea } from '@/components/form/FormTextarea';
import { ReadOnlyToggle } from '@/components/presentational/ReadOnlyToggle';
import { InlineCode } from '@/components/ui/v3/inline-code';
import { SelectItem } from '@/components/ui/v3/select';
import ForeignKeyRecordField from '@/features/orgs/projects/database/dataGrid/components/ForeignKeyRecordField/ForeignKeyRecordField';
import type { ForeignKeyRelation } from '@/features/orgs/projects/database/dataGrid/types/dataBrowser';
import type { DataBrowserColumnMetadata } from '@/features/orgs/projects/database/dataGrid/types/dataBrowser/dataBrowser';
import { getInputType } from '@/features/orgs/projects/database/dataGrid/utils/inputHelpers';
import { POSTGRES_DEFAULT_PLACEHOLDER } from '@/features/orgs/projects/database/dataGrid/utils/postgresDefaultPlaceholder';
import { isSpatialType } from '@/features/orgs/projects/database/dataGrid/utils/spatialTypeHelpers';
import {
  isDateType,
  isTimestampType,
  isTimeType,
} from '@/features/orgs/projects/database/dataGrid/utils/temporalTypeHelpers';
import { cn } from '@/lib/utils';
import NullDefaultToggleField from './NullDefaultToggleField';
import TemporalRecordField from './TemporalRecordField';

export interface DatabaseRecordInputGroupProps {
  /**
   * List of columns for which input fields should be generated.
   */
  columns: DataBrowserColumnMetadata[];
  pickerRelations?: ForeignKeyRelation[];
  /**
   * Title of the input group.
   */
  title?: string;
  /**
   * Description of the input group.
   */
  description?: string;
  /**
   * Determines whether the first input field should be focused.
   */
  autoFocusFirstInput?: boolean;
  className?: string;
}

function getInputValueTransformer(hasDefault: boolean) {
  return {
    in(value: string | null) {
      if (value === null || value === POSTGRES_DEFAULT_PLACEHOLDER) {
        return '';
      }

      return value;
    },
    out(event: ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) {
      if (event.target.value !== '') {
        return event.target.value;
      }

      return hasDefault ? POSTGRES_DEFAULT_PLACEHOLDER : null;
    },
  };
}

function getDefaultPlaceholder(
  defaultValue: string | null | undefined,
  isIdentity?: boolean,
) {
  if (isIdentity) {
    return 'Automatically generated as identity';
  }

  if (!defaultValue) {
    return undefined;
  }

  if (!Number.isNaN(parseInt(defaultValue, 10))) {
    return defaultValue;
  }

  const display = defaultValue.replace(/\([^)]*\)/g, '()');
  return `Automatically generated value: ${display}`;
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function DatabaseRecordInputGroup({
  title,
  description,
  columns,
  pickerRelations = [],
  autoFocusFirstInput,
  className,
}: DatabaseRecordInputGroupProps) {
  const { control } = useFormContext();
  const inputRef = useRef<HTMLInputElement | HTMLTextAreaElement | null>(null);

  useEffect(() => {
    if (inputRef.current) {
      inputRef.current.focus();
    }
  }, []);

  function getRef(index: number) {
    return (element: HTMLTextAreaElement | HTMLInputElement | null) => {
      if (element && index === 0 && autoFocusFirstInput) {
        inputRef.current = element;
      }
    };
  }

  return (
    <section className={cn('box py-3 font-display', className)}>
      {title && <h2 className="mt-3 mb-1.5 font-bold text-sm+">{title}</h2>}
      {description && (
        <p className="mb-3 text-secondary text-xs">{description}</p>
      )}
      <div className="space-y-4 sm:space-y-0">
        {/** biome-ignore lint/complexity/noExcessiveCognitiveComplexity: existing violation; split this function when you change it. Never add new suppressions for this rule. */}
        {/** biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule. */}
        {columns.map((column, index) => {
          const relation = pickerRelations.find((item) =>
            item.columns.includes(column.id),
          );
          if (relation) {
            const firstColumn = columns.find((item) =>
              relation.columns.includes(item.id),
            );
            if (firstColumn?.id !== column.id) {
              return null;
            }
            return (
              <ForeignKeyRecordField
                key={column.id}
                relation={relation}
                columns={relation.columns.map(
                  (id) => columns.find((item) => item.id === id)!,
                )}
                autoFocus={autoFocusFirstInput && index === 0}
              />
            );
          }
          const {
            id: columnId,
            specificType,
            baseType,
            isArray,
            displayType,
            defaultValue,
            isPrimary,
            isNullable,
            isIdentity,
            comment,
          } = column;

          const hasDefault = !!(defaultValue || isIdentity);

          const isMultiline =
            isArray ||
            baseType === 'text' ||
            baseType === 'bpchar' ||
            baseType === 'character' ||
            baseType === 'character varying' ||
            baseType === 'json' ||
            baseType === 'jsonb' ||
            isSpatialType(baseType);

          const inputLabel = (
            <span className="inline-grid grid-flow-col gap-1">
              <span className="inline-grid grid-flow-col items-center gap-1 break-all">
                {isPrimary && (
                  <KeyRound className="text-base text-inherit" size={13} />
                )}
                <span>{columnId}</span>
              </span>

              <InlineCode
                className="h-[1.125rem] overflow-hidden whitespace-nowrap leading-[1.125rem]"
                title={specificType}
              >
                {displayType}
              </InlineCode>
            </span>
          );

          if (!isArray && baseType === 'boolean') {
            return (
              <FormSelect
                key={columnId}
                inline
                name={columnId!}
                control={control}
                label={inputLabel}
                placeholder="Select an option"
                helperText={comment}
              >
                <SelectItem value="true">
                  <ReadOnlyToggle checked />
                </SelectItem>

                <SelectItem value="false">
                  <ReadOnlyToggle checked={false} />
                </SelectItem>

                {isNullable && (
                  <SelectItem value="null">
                    <ReadOnlyToggle checked={null} />
                  </SelectItem>
                )}

                {hasDefault && (
                  <SelectItem value={POSTGRES_DEFAULT_PLACEHOLDER}>
                    <span className="text-muted-foreground">DEFAULT</span>
                  </SelectItem>
                )}
              </FormSelect>
            );
          }

          const isTemporalPicker =
            !isArray &&
            (isTimestampType(baseType) ||
              isDateType(baseType) ||
              isTimeType(baseType));

          if (isTemporalPicker) {
            return (
              <TemporalRecordField
                key={columnId}
                inline
                name={columnId!}
                control={control}
                label={inputLabel}
                baseType={baseType}
                isNullable={!!isNullable}
                hasDefault={hasDefault}
                placeholder={getDefaultPlaceholder(defaultValue, isIdentity)}
                helperText={comment}
              />
            );
          }

          if (isNullable && hasDefault) {
            return (
              <NullDefaultToggleField
                ref={getRef(index)}
                key={columnId}
                inline
                name={columnId!}
                control={control}
                label={inputLabel}
                placeholder={getDefaultPlaceholder(defaultValue, isIdentity)}
                helperText={comment}
                multiline={isMultiline}
                className={cn({ 'focus-visible:ring-0': isMultiline })}
                type={getInputType(baseType)}
              />
            );
          }

          let fallbackPlaceholder: string | undefined;
          if (isArray) {
            fallbackPlaceholder = 'e.g. [1, 2, 3]';
          } else if (isNullable) {
            fallbackPlaceholder = 'NULL';
          }

          const placeholder =
            getDefaultPlaceholder(defaultValue, isIdentity) ??
            fallbackPlaceholder;
          const InputComponent = isMultiline ? FormTextarea : FormInput;
          return (
            <InputComponent
              ref={getRef(index)}
              key={columnId}
              inline
              name={columnId!}
              control={control}
              label={inputLabel}
              placeholder={placeholder}
              helperText={comment}
              transform={getInputValueTransformer(hasDefault)}
              className={cn(
                { 'resize-y': isMultiline },
                'focus-visible:ring-0',
              )}
              type={getInputType(baseType)}
            />
          );
        })}
      </div>
    </section>
  );
}
