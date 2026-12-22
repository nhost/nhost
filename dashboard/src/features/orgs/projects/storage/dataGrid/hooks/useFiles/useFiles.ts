import type { QueryHookOptions } from '@apollo/client';
import { generateAppServiceUrl } from '@/features/orgs/projects/common/utils/generateAppServiceUrl';
import { useProject } from '@/features/orgs/projects/hooks/useProject';
import type {
  Files_Bool_Exp,
  Files_Order_By as FilesOrderBy,
  GetFilesQuery,
} from '@/generated/graphql';
import { useGetFilesQuery } from '@/generated/graphql';

export interface UseFilesOptions {
  /**
   * Hasura where clause to filter files.
   */
  where?: Files_Bool_Exp;
  /**
   * Number of files to fetch.
   */
  limit?: number;
  /**
   * Offset of files to fetch.
   */
  offset?: number;
  /**
   * Order of files to fetch.
   */
  orderBy?: FilesOrderBy | FilesOrderBy[];
  /**
   * Custom options for the query.
   */
  options?: QueryHookOptions<GetFilesQuery>;
}

export default function useFiles({
  where,
  limit,
  offset,
  orderBy,
  options = {},
}: UseFilesOptions) {
  const { project } = useProject();

  const { data, previousData, ...rest } = useGetFilesQuery({
    variables: {
      where,
      limit,
      offset,
      order_by: orderBy,
    },
    ...options,
  });

  const cachedOrFetchedFiles = data?.files || previousData?.files || [];

  return {
    files:
      project?.config?.hasura.adminSecret && cachedOrFetchedFiles
        ? cachedOrFetchedFiles.map((file) => ({
            ...file,
            preview: {
              fetchBlob: async (
                init: RequestInit,
                size?: { width?: number; height?: number },
                // biome-ignore lint/complexity/noExcessiveCognitiveComplexity: existing violation; split this function when you change it. Never add new suppressions for this rule.
              ) => {
                const fetchUrl = `${generateAppServiceUrl(
                  project.subdomain,
                  project.region,
                  'storage',
                )}/files/${file.id}`;

                const fetchParams = new URLSearchParams();

                if (size?.width) {
                  fetchParams.set('w', size.width.toString());
                }

                if (size?.height) {
                  fetchParams.set('h', size.height.toString());
                }

                const finalUrl =
                  size && (size.width || size.height)
                    ? `${fetchUrl}?${fetchParams}`
                    : fetchUrl;

                try {
                  const response = await fetch(finalUrl, {
                    headers: {
                      'x-hasura-admin-secret':
                        project!.config!.hasura.adminSecret,
                    },
                    mode: 'cors',
                    ...init,
                  });

                  return await response.blob();
                } catch {
                  return null;
                }
              },
              id: file.id,
              alt: file.name,
              mimeType: file.mimeType,
            },
          }))
        : [],
    ...rest,
  };
}
