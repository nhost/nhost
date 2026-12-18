import { useRouter } from 'next/router';
import { executeWithProjectToast } from '@/features/orgs/projects/common/utils/executeWithProjectToast';
import { useRefreshMaterializedViewMutation } from '@/features/orgs/projects/database/dataGrid/hooks/useRefreshMaterializedViewMutation';

export interface UseRefreshMaterializedViewOptions {
  refetch: () => Promise<unknown>;
}

export default function useRefreshMaterializedView({
  refetch,
}: UseRefreshMaterializedViewOptions) {
  const {
    query: { schemaSlug, tableSlug },
  } = useRouter();

  const { mutateAsync, status } = useRefreshMaterializedViewMutation();

  async function handleRefresh() {
    if (typeof schemaSlug !== 'string' || typeof tableSlug !== 'string') {
      return;
    }

    await executeWithProjectToast(
      async () => {
        await mutateAsync({ schema: schemaSlug, table: tableSlug });
        await refetch();
      },
      {
        loadingMessage: 'Refreshing the materialized view...',
        successMessage:
          'The materialized view has been refreshed successfully.',
        errorMessage:
          'An error occurred while refreshing the materialized view.',
      },
    );
  }

  return { handleRefresh, isRefreshing: status === 'loading' };
}
