import type { MutationOptions } from '@tanstack/react-query';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useRouter } from 'next/router';
import { useAdminApiTarget } from '@/features/orgs/projects/common/hooks/useAdminApiTarget';
import { EXPORT_METADATA_QUERY_KEY } from '@/features/orgs/projects/common/hooks/useExportMetadata';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import type {
  LogicalModelPermissionMutationType,
  LogicalModelPermissionMutationVariables,
} from '@/features/orgs/projects/database/native-queries/hooks/useLogicalModelPermissionMutation/types';
import { useProject } from '@/features/orgs/projects/hooks/useProject';
import type { MetadataOperation200 } from '@/utils/hasura-api/generated/schemas/metadataOperation200';
import type { SuccessResponse } from '@/utils/hasura-api/generated/schemas/successResponse';
import createLogicalModelPermission from './createLogicalModelPermission';
import createLogicalModelPermissionMigration from './createLogicalModelPermissionMigration';
import deleteLogicalModelPermission from './deleteLogicalModelPermission';
import deleteLogicalModelPermissionMigration from './deleteLogicalModelPermissionMigration';
import editLogicalModelPermission from './editLogicalModelPermission';
import editLogicalModelPermissionMigration from './editLogicalModelPermissionMigration';

export type LogicalModelPermissionMutationResponse =
  | SuccessResponse
  | MetadataOperation200;

interface UseLogicalModelPermissionMutationOptions<
  T extends LogicalModelPermissionMutationType,
> {
  type: T;
  mutationOptions?: MutationOptions<
    LogicalModelPermissionMutationResponse,
    unknown,
    LogicalModelPermissionMutationVariables<T>
  >;
}

/**
 * Manages a logical model select permission via the metadata API
 * (platform mode) or the migrations API (local mode), depending on the
 * environment. The `type` parameter selects the operation:
 *
 * - `add`    — creates a permission for a role.
 * - `edit`   — drops the role's permission and re-creates it from `args`. The
 *              migration variant records a rollback that restores `original`.
 * - `delete` — drops the role's permission. The migration variant records a
 *              rollback that re-creates `original`.
 */
// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function useLogicalModelPermissionMutation<
  T extends LogicalModelPermissionMutationType,
>({ type, mutationOptions }: UseLogicalModelPermissionMutationOptions<T>) {
  const { project } = useProject();
  const adminApi = useAdminApiTarget();
  const isPlatform = useIsPlatform();
  const queryClient = useQueryClient();
  const {
    query: { dataSourceSlug },
  } = useRouter();

  return useMutation<
    LogicalModelPermissionMutationResponse,
    unknown,
    LogicalModelPermissionMutationVariables<T>
  >(
    // biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
    async (variables) => {
      if (!adminApi) {
        throw new Error('Project metadata connection is unavailable.');
      }

      const { resourceVersion } = variables;
      const base = {
        adminSecret: adminApi.adminSecret,
        source: dataSourceSlug as string,
      } as const;

      if (isPlatform) {
        const { appUrl } = adminApi;

        switch (type) {
          case 'add':
            return createLogicalModelPermission({
              ...base,
              appUrl,
              resourceVersion,
              args: (
                variables as LogicalModelPermissionMutationVariables<'add'>
              ).args,
            });
          case 'edit':
            return editLogicalModelPermission({
              ...base,
              appUrl,
              resourceVersion,
              args: (
                variables as LogicalModelPermissionMutationVariables<'edit'>
              ).args,
            });
          case 'delete': {
            const deleteVariables =
              variables as LogicalModelPermissionMutationVariables<'delete'>;
            return deleteLogicalModelPermission({
              ...base,
              appUrl,
              resourceVersion,
              name: deleteVariables.name,
              role: deleteVariables.role,
            });
          }
          default:
            throw new Error(`Unsupported mutation type: ${type as string}`);
        }
      }

      switch (type) {
        case 'add':
          return createLogicalModelPermissionMigration({
            ...base,
            args: (variables as LogicalModelPermissionMutationVariables<'add'>)
              .args,
          });
        case 'edit': {
          const editVariables =
            variables as LogicalModelPermissionMutationVariables<'edit'>;
          return editLogicalModelPermissionMigration({
            ...base,
            args: editVariables.args,
            original: editVariables.original,
          });
        }
        case 'delete': {
          const deleteVariables =
            variables as LogicalModelPermissionMutationVariables<'delete'>;
          return deleteLogicalModelPermissionMigration({
            ...base,
            name: deleteVariables.name,
            role: deleteVariables.role,
            original: deleteVariables.original,
            originalComment: deleteVariables.originalComment,
          });
        }
        default:
          throw new Error(`Unsupported mutation type: ${type as string}`);
      }
    },
    {
      ...mutationOptions,
      onSuccess: async (...args) => {
        await queryClient.invalidateQueries({
          queryKey: [EXPORT_METADATA_QUERY_KEY, project?.subdomain],
        });
        await mutationOptions?.onSuccess?.(...args);
      },
    },
  );
}
