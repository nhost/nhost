import { useState } from 'react';
import {
  findPermission,
  PermissionsGrid,
} from '@/components/common/PermissionsGrid';
import { PermissionsGridLayout } from '@/components/common/PermissionsGridLayout';
import { Spinner } from '@/components/ui/v3/spinner';
import { useRemoteApplicationGQLClient } from '@/features/orgs/hooks/useRemoteApplicationGQLClient';
import { useExportMetadata } from '@/features/orgs/projects/common/hooks/useExportMetadata';
import { useTableSchemaQuery } from '@/features/orgs/projects/database/common/hooks/useTableSchemaQuery';
import type {
  DatabaseAccessLevel,
  DatabaseAction,
  DatabaseObjectType,
  HasuraMetadataPermission,
  HasuraMetadataTable,
} from '@/features/orgs/projects/database/dataGrid/types/dataBrowser';
import { getAllowedActions } from '@/features/orgs/projects/database/dataGrid/utils/getAllowedActions';
import { isGeneratedColumn } from '@/features/orgs/projects/database/dataGrid/utils/isGeneratedColumn';
import { useGetRemoteAppRolesQuery } from '@/generated/graphql';
import { areStrArraysEqual } from '@/lib/utils';
import type { DialogFormProps } from '@/types/common';
import RolePermissionEditorForm from './RolePermissionEditorForm';

const actionLabels: Record<DatabaseAction, string> = {
  insert: 'Insert',
  select: 'Select',
  update: 'Update',
  delete: 'Delete',
};

export interface EditPermissionsFormProps extends DialogFormProps {
  /**
   * The schema that is being edited.
   */
  schema: string;
  /**
   * The table that is being edited.
   */
  table: string;
  /**
   * The type of database object (table, view, etc.).
   */
  objectType?: DatabaseObjectType;
  /**
   * Bitmask from pg_relation_is_updatable(oid, true) indicating which
   * operations the relation supports (8=insert, 4=update, 16=delete).
   */
  updatability?: number;
  /**
   * Function to be called when the operation is cancelled.
   */
  onCancel?: VoidFunction;
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function EditPermissionsForm({
  schema,
  table,
  objectType,
  updatability,
  onCancel,
  location,
}: EditPermissionsFormProps) {
  const [role, setRole] = useState<string>();
  const [action, setAction] = useState<DatabaseAction>();
  const allowedActions = getAllowedActions(objectType, updatability);

  const client = useRemoteApplicationGQLClient();
  const {
    data: rolesData,
    loading: rolesLoading,
    error: rolesError,
  } = useGetRemoteAppRolesQuery({ client });

  const {
    data: tableData,
    status: tableStatus,
    error: tableError,
  } = useTableSchemaQuery([`default.${schema}.${table}`], { schema, table });

  const {
    data: metadata,
    status: metadataStatus,
    error: metadataError,
  } = useExportMetadata((data) => {
    const source = data.metadata.sources?.find((s) => s.name === 'default');

    const metadataForTable = source?.tables?.find(
      ({ table: currentTable }) =>
        currentTable.name === table && currentTable.schema === schema,
    ) as HasuraMetadataTable | undefined;

    return {
      resourceVersion: data.resource_version,
      metadataForTable,
    };
  });

  if (tableStatus === 'loading') {
    return (
      <div className="p-6">
        <Spinner>Loading table...</Spinner>
      </div>
    );
  }

  if (tableError) {
    throw tableError;
  }

  if (metadataStatus === 'loading') {
    return (
      <div className="p-6">
        <Spinner>Loading table metadata...</Spinner>
      </div>
    );
  }

  if (metadataError) {
    throw metadataError;
  }

  if (rolesLoading) {
    return (
      <div className="p-6">
        <Spinner>Loading available roles...</Spinner>
      </div>
    );
  }

  if (rolesError) {
    throw rolesError;
  }

  const availableRoles = [
    'public',
    ...(rolesData?.authRoles?.map(({ role: authRole }) => authRole) || []),
  ];

  const metadataForTable = metadata?.metadataForTable;

  const availableColumns =
    tableData?.columns.map((column) => column.column_name) || [];

  const availableWritableColumns =
    tableData?.columns
      .filter((column) => !isGeneratedColumn(column))
      .map((column) => column.column_name) || [];

  const availableComputedFields =
    metadataForTable?.computed_fields?.map(({ name }) => name) || [];

  function handleSubmit() {
    setRole(undefined);
    setAction(undefined);
  }

  function handleCancel() {
    setRole(undefined);
    setAction(undefined);
  }

  // biome-ignore lint/complexity/noExcessiveCognitiveComplexity: existing violation; split this function when you change it. Never add new suppressions for this rule.
  function getAccessLevel(
    currentAction: DatabaseAction,
    permission?: HasuraMetadataPermission['permission'],
  ): DatabaseAccessLevel {
    if (!permission) {
      return 'none';
    }

    const isSelect = currentAction === 'select';
    const hasGrantedComputedFields =
      isSelect && (permission.computed_fields?.length ?? 0) > 0;

    if (
      !permission.check &&
      permission.columns?.length === 0 &&
      !hasGrantedComputedFields
    ) {
      return 'none';
    }

    const isAllColumnsSelected = areStrArraysEqual(
      isSelect ? availableColumns : availableWritableColumns,
      permission.columns ?? [],
    );

    const isAllComputedFieldsSelected =
      !isSelect ||
      availableComputedFields.length === 0 ||
      areStrArraysEqual(
        availableComputedFields,
        permission.computed_fields ?? [],
      );

    if (
      Object.keys(permission.check || {}).length === 0 &&
      Object.keys(permission.filter || {}).length === 0 &&
      isAllColumnsSelected &&
      isAllComputedFieldsSelected
    ) {
      return 'full';
    }

    return 'partial';
  }

  if (role && action) {
    return (
      <RolePermissionEditorForm
        key={`${role}.${action}`}
        location={location}
        resourceVersion={metadata?.resourceVersion as number}
        schema={schema}
        table={table}
        role={role}
        action={action}
        availableRoles={availableRoles}
        allowedActions={allowedActions}
        actionLabels={actionLabels}
        availableComputedFields={availableComputedFields}
        onRoleChange={setRole}
        onActionChange={setAction}
        onSubmit={handleSubmit}
        onCancel={handleCancel}
        permission={findPermission(metadataForTable, role, action)}
      />
    );
  }

  return (
    <PermissionsGridLayout onCancel={onCancel}>
      <PermissionsGrid
        roles={availableRoles}
        actions={allowedActions}
        actionLabels={actionLabels}
        getAccessLevel={(currentRole, dbAction) =>
          getAccessLevel(
            dbAction,
            findPermission(metadataForTable, currentRole, dbAction),
          )
        }
        onSelect={(selectedRole, selectedAction) => {
          setRole(selectedRole);
          setAction(selectedAction);
        }}
      />
    </PermissionsGridLayout>
  );
}
