import { useQuery } from '@tanstack/react-query';
import { useRouter } from 'next/router';
import { useMemo } from 'react';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import { localApplication } from '@/features/orgs/utils/local-dashboard';
import {
  GetProjectStateDocument,
  type GetProjectStateQuery,
} from '@/generated/graphql';
import { isEmptyValue } from '@/lib/utils';
import { useAuthentication } from '@/providers/Authentication';
import { useNhostClient } from '@/providers/nhost';

export type ProjectWithState = GetProjectStateQuery['apps'][0];

export interface UseProjectWithStateReturnType {
  project: ProjectWithState | null;
  loading?: boolean;
  error: Error | null;
  // biome-ignore lint/suspicious/noExplicitAny: TODO
  refetch: (variables?: any) => Promise<any>;
  projectNotFound: boolean;
}

export default function useProjectWithState(): UseProjectWithStateReturnType {
  const {
    query: { appSubdomain },
    isReady: isRouterReady,
  } = useRouter();
  const nhost = useNhostClient();
  const isPlatform = useIsPlatform();
  const { isAuthenticated, isLoading: isAuthenticationLoading } =
    useAuthentication();

  const shouldFetchProject = useMemo(
    () =>
      isPlatform &&
      isAuthenticated &&
      !isAuthenticationLoading &&
      !!appSubdomain &&
      isRouterReady,
    [
      isPlatform,
      isAuthenticated,
      isAuthenticationLoading,
      appSubdomain,
      isRouterReady,
    ],
  );

  const { data, isLoading, refetch, error, isFetched } = useQuery({
    queryKey: ['projectWithState', appSubdomain as string],
    queryFn: async () => {
      const response = await nhost.graphql.request<GetProjectStateQuery>(
        GetProjectStateDocument,
        {
          subdomain: (appSubdomain as string) || '',
        },
      );
      return response?.body.data;
    },
    enabled: shouldFetchProject,
    keepPreviousData: true,
    refetchOnWindowFocus: true,
    refetchInterval: 10000, // poll every 10s
    staleTime: 1000 * 60 * 5, // 1 minutes
    cacheTime: 1000 * 60 * 6, //
  });

  if (isPlatform) {
    return {
      project: data?.apps?.[0] || null,
      loading: isLoading && shouldFetchProject,
      error: Array.isArray(error) ? error[0] : error,
      refetch,
      projectNotFound: isFetched && !isLoading && isEmptyValue(data?.apps),
    };
  }

  return {
    project: localApplication,
    loading: false,
    error: null,
    refetch: () => Promise.resolve(),
    projectNotFound: false,
  };
}
