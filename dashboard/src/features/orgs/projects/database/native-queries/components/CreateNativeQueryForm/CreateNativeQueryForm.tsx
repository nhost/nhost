import { useRouter } from 'next/router';
import { useCallback } from 'react';
import { useDialog } from '@/components/common/DialogProvider';
import { Button } from '@/components/ui/v3/button';
import { Skeleton } from '@/components/ui/v3/skeleton';
import { useGetMetadataResourceVersion } from '@/features/orgs/projects/common/hooks/useGetMetadataResourceVersion';
import { executeWithProjectToast } from '@/features/orgs/projects/common/utils/executeWithProjectToast';
import { BaseNativeQueryForm } from '@/features/orgs/projects/database/native-queries/components/BaseNativeQueryForm';
import { useGetLogicalModels } from '@/features/orgs/projects/database/native-queries/hooks/useGetLogicalModels';
import { useGetNativeQueries } from '@/features/orgs/projects/database/native-queries/hooks/useGetNativeQueries';
import { useNativeQueryMetadataMutation } from '@/features/orgs/projects/database/native-queries/hooks/useNativeQueryMetadataMutation';
import {
  buildNativeQueryDTO,
  type NativeQueryFormValues,
} from '@/features/orgs/projects/database/native-queries/utils/buildNativeQueryDTO';
import type { DialogFormProps } from '@/types/common';

const DIRTY_SOURCE_ID = 'create-native-query';

export interface CreateNativeQueryFormProps extends DialogFormProps {
  onSubmit?: () => void;
  onCancel?: (event?: unknown) => void;
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function CreateNativeQueryForm({
  onSubmit,
  onCancel,
  location,
}: CreateNativeQueryFormProps) {
  const router = useRouter();
  const { setDirtySource } = useDialog();
  const modelsResult = useGetLogicalModels();
  const queriesResult = useGetNativeQueries();
  const { data: resourceVersion } = useGetMetadataResourceVersion();
  const { mutateAsync: createNativeQuery, isPending } =
    useNativeQueryMetadataMutation({ type: 'add' });
  const reportDirtyState = useCallback(
    (isDirty: boolean) => setDirtySource(DIRTY_SOURCE_ID, isDirty, location),
    [location, setDirtySource],
  );

  const models = modelsResult.data ?? [];

  if (modelsResult.isLoading || queriesResult.isLoading) {
    return (
      <div
        className="space-y-4 p-6"
        role="status"
        aria-label="Loading creation form"
      >
        <Skeleton className="h-5 w-56" />
        <Skeleton className="h-10 w-full" />
        <Skeleton className="h-48 w-full" />
      </div>
    );
  }

  if (
    modelsResult.error instanceof Error ||
    queriesResult.error instanceof Error
  ) {
    return (
      <div className="space-y-4 p-6 text-foreground" role="alert">
        <p>Logical models and native queries could not be loaded.</p>
        <Button type="button" variant="outline" onClick={() => onCancel?.()}>
          Close
        </Button>
      </div>
    );
  }

  const initialValues: NativeQueryFormValues = {
    rootFieldName: '',
    description: '',
    returns: models[0]?.name ?? '',
    code: '',
    arguments: [],
  };

  async function handleSubmit(nextValues: NativeQueryFormValues) {
    const result = await executeWithProjectToast(
      () =>
        createNativeQuery({
          ...buildNativeQueryDTO(nextValues),
          resourceVersion: resourceVersion!,
        }),
      {
        loadingMessage: 'Creating native query...',
        successMessage: 'Native query created.',
        errorMessage: 'Could not create the native query.',
      },
    );
    if (!result) {
      return;
    }

    reportDirtyState(false);
    const { orgSlug, appSubdomain } = router.query;
    await router.push(
      `/orgs/${orgSlug}/projects/${appSubdomain}/database/native-queries/default/queries/${encodeURIComponent(nextValues.rootFieldName)}`,
    );
    onSubmit?.();
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col text-foreground">
      <BaseNativeQueryForm
        values={initialValues}
        logicalModelNames={models.map((model) => model.name)}
        isPending={isPending}
        onCancel={(event) => onCancel?.(event)}
        onDirtyChange={reportDirtyState}
        onSubmit={handleSubmit}
      />
    </div>
  );
}
