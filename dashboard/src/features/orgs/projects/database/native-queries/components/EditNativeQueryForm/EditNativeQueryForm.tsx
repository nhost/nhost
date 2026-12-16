import { useRouter } from 'next/router';
import { useCallback } from 'react';
import { useDialog } from '@/components/common/DialogProvider';
import { useGetMetadataResourceVersion } from '@/features/orgs/projects/common/hooks/useGetMetadataResourceVersion';
import { executeWithProjectToast } from '@/features/orgs/projects/common/utils/executeWithProjectToast';
import { BaseNativeQueryForm } from '@/features/orgs/projects/database/native-queries/components/BaseNativeQueryForm';
import { useGetLogicalModels } from '@/features/orgs/projects/database/native-queries/hooks/useGetLogicalModels';
import { useNativeQueryMetadataMutation } from '@/features/orgs/projects/database/native-queries/hooks/useNativeQueryMetadataMutation';
import {
  buildNativeQueryDTO,
  type NativeQueryFormValues,
} from '@/features/orgs/projects/database/native-queries/utils/buildNativeQueryDTO';
import { nativeQueryToFormValues } from '@/features/orgs/projects/database/native-queries/utils/nativeQueryToFormValues';
import type { DialogFormProps } from '@/types/common';
import type { NativeQueryItem } from '@/utils/hasura-api/generated/schemas';

const DIRTY_SOURCE_ID = 'edit-native-query';

export interface EditNativeQueryFormProps extends DialogFormProps {
  query: NativeQueryItem;
  onSubmit?: () => void;
  onCancel?: (event?: unknown) => void;
}

export default function EditNativeQueryForm({
  query,
  onSubmit,
  onCancel,
  location,
}: EditNativeQueryFormProps) {
  const router = useRouter();
  const { setDirtySource } = useDialog();
  const { data: models = [] } = useGetLogicalModels();
  const { data: resourceVersion } = useGetMetadataResourceVersion();
  const { mutateAsync: updateNativeQuery, isPending } =
    useNativeQueryMetadataMutation({ type: 'edit' });

  const reportDirtyState = useCallback(
    (isDirty: boolean) => setDirtySource(DIRTY_SOURCE_ID, isDirty, location),
    [location, setDirtySource],
  );

  async function handleSubmit(nextValues: NativeQueryFormValues) {
    const result = await executeWithProjectToast(
      () =>
        updateNativeQuery({
          ...buildNativeQueryDTO(nextValues, query),
          resourceVersion: resourceVersion!,
          original: query,
        }),
      {
        loadingMessage: 'Updating native query...',
        successMessage: 'Native query updated.',
        errorMessage: 'Could not update the native query.',
      },
    );
    if (!result) {
      return;
    }

    reportDirtyState(false);
    const { orgSlug, appSubdomain, querySlug } = router.query;
    if (
      querySlug === query.root_field_name &&
      nextValues.rootFieldName !== query.root_field_name
    ) {
      await router.push(
        `/orgs/${orgSlug}/projects/${appSubdomain}/database/native-queries/default/queries/${encodeURIComponent(nextValues.rootFieldName)}`,
      );
    }
    onSubmit?.();
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col text-foreground">
      <BaseNativeQueryForm
        key={query.root_field_name}
        values={nativeQueryToFormValues(query)}
        originalName={query.root_field_name}
        logicalModelNames={models.map((model) => model.name)}
        isPending={isPending}
        onCancel={(event) => onCancel?.(event)}
        onDirtyChange={reportDirtyState}
        onSubmit={handleSubmit}
      />
    </div>
  );
}
