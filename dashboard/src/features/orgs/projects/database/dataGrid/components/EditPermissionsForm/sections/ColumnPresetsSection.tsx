import { Plus, X } from 'lucide-react';
import {
  Controller,
  useFieldArray,
  useFormContext,
  useWatch,
} from 'react-hook-form';
import { Button } from '@/components/ui/v3/button';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/v3/select';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import { useTableSchemaQuery } from '@/features/orgs/projects/database/common/hooks/useTableSchemaQuery';
import type { RolePermissionEditorFormValues } from '@/features/orgs/projects/database/dataGrid/components/EditPermissionsForm/RolePermissionEditorForm';
import { isGeneratedColumn } from '@/features/orgs/projects/database/dataGrid/utils/isGeneratedColumn';
import { useLocalMimirClient } from '@/features/orgs/projects/hooks/useLocalMimirClient';
import { useProject } from '@/features/orgs/projects/hooks/useProject';
import { getAllPermissionVariables } from '@/features/orgs/projects/permissions/settings/utils/getAllPermissionVariables';
import { useGetRolesPermissionsQuery } from '@/generated/graphql';
import { cn } from '@/lib/utils';
import ColumnPresetValueCombobox from './ColumnPresetValueCombobox';
import PermissionSettingsSection from './PermissionSettingsSection';

export interface ColumnPreset {
  column: string;
  value: string;
}

export interface ColumnPresetSectionProps {
  schema: string;
  table: string;
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function ColumnPresetsSection({
  schema,
  table,
}: ColumnPresetSectionProps) {
  const { data: tableData, error: tableError } = useTableSchemaQuery(
    [`default.${schema}.${table}`],
    { schema, table },
  );

  const { project } = useProject();
  const isPlatform = useIsPlatform();
  const localMimirClient = useLocalMimirClient();

  const { data: permissionVariablesData } = useGetRolesPermissionsQuery({
    variables: { appId: project?.id },
    skip: !project?.id,
    ...(!isPlatform ? { client: localMimirClient } : {}),
  });
  const {
    control,
    formState: { errors },
  } = useFormContext<RolePermissionEditorFormValues>();
  const { fields, append, remove } = useFieldArray({
    control,
    name: 'columnPresets',
  });
  const columnPresets = useWatch({
    control,
    name: 'columnPresets',
  }) as ColumnPreset[];

  const allColumnNames: string[] =
    tableData?.columns
      .filter((column) => !isGeneratedColumn(column))
      .map((column) => column.column_name) || [];
  const selectedColumnsMap = columnPresets.reduce(
    (map, { column }) => map.set(column, true),
    new Map<string, boolean>(),
  );
  const isAddColumnDisabled = allColumnNames.every((column) =>
    selectedColumnsMap.has(column),
  );

  if (tableError) {
    throw tableError;
  }

  const permissionVariableOptions = getAllPermissionVariables(
    permissionVariablesData?.config?.auth?.session?.accessToken?.customClaims,
  ).map(({ key }) => ({
    label: `X-Hasura-${key}`,
    value: `X-Hasura-${key}`,
  }));

  return (
    <PermissionSettingsSection title="Column presets" className="gap-6">
      <p className="text-secondary text-sm">
        Set static values or session variables as pre-determined values for
        columns while inserting.
      </p>

      <div className="grid grid-flow-row gap-2">
        <div className="grid grid-cols-[1fr_1fr_40px] gap-2">
          <span className="font-medium text-sm">Column Name</span>
          <span className="font-medium text-sm">Column Value</span>
        </div>

        <div className="grid grid-flow-row gap-4">
          {/** biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule. */}
          {fields.map((field, index) => {
            const columnError =
              errors?.columnPresets?.at?.(index)?.column?.message;
            const valueError =
              errors?.columnPresets?.at?.(index)?.value?.message;

            return (
              <div
                key={field.id}
                className="grid grid-cols-[1fr_1fr_40px] gap-2"
              >
                <Controller
                  name={`columnPresets.${index}.column`}
                  control={control}
                  render={({ field: columnField }) => {
                    const staleValue =
                      columnField.value &&
                      !allColumnNames.includes(columnField.value)
                        ? columnField.value
                        : null;

                    return (
                      <Select
                        value={columnField.value || undefined}
                        onValueChange={columnField.onChange}
                      >
                        <SelectTrigger
                          className={cn(
                            Boolean(columnError) &&
                              'border-destructive text-destructive',
                          )}
                        >
                          <SelectValue placeholder="Select column" />
                        </SelectTrigger>
                        <SelectContent>
                          {allColumnNames.map((column) => (
                            <SelectItem
                              key={column}
                              value={column}
                              disabled={
                                selectedColumnsMap.has(column) &&
                                columnField.value !== column
                              }
                            >
                              {column}
                            </SelectItem>
                          ))}
                          {staleValue && (
                            <SelectItem
                              key={staleValue}
                              value={staleValue}
                              disabled
                            >
                              {staleValue}
                            </SelectItem>
                          )}
                        </SelectContent>
                      </Select>
                    );
                  }}
                />

                <ColumnPresetValueCombobox
                  name={`columnPresets.${index}.value`}
                  options={permissionVariableOptions}
                  hasError={Boolean(valueError)}
                />

                <Button
                  variant="outline"
                  size="icon"
                  type="button"
                  aria-label="Delete preset"
                  onClick={() => {
                    if (fields.length === 1) {
                      remove(index);
                      append({ column: '', value: '' });
                      return;
                    }
                    remove(index);
                  }}
                >
                  <X className="h-4 w-4" />
                </Button>
              </div>
            );
          })}
        </div>

        <Button
          variant="outline"
          size="sm"
          type="button"
          onClick={() => append({ column: '', value: '' })}
          disabled={isAddColumnDisabled}
          className="justify-self-start"
        >
          <Plus className="mr-2 h-4 w-4" />
          Add Column
        </Button>
      </div>
    </PermissionSettingsSection>
  );
}
