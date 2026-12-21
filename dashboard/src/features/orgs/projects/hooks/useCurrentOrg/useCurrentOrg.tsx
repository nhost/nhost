import { useRouter } from 'next/router';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import {
  type Exact,
  type GetOrganizationQuery,
  useGetOrganizationQuery,
} from '@/generated/graphql';
import { useAuthentication } from '@/providers/Authentication';

export type Org = GetOrganizationQuery['organizations'][0];

export interface UseCurrenOrgReturnType {
  org: Org;
  loading?: boolean;
  error: Error | null;
  refetch: (
    variables?: Partial<
      Exact<{
        orgSlug: string;
      }>
    >,
    // biome-ignore lint/suspicious/noExplicitAny: TODO
  ) => Promise<any>;
}

export default function useCurrentOrg(slug?: string): UseCurrenOrgReturnType {
  const isPlatform = useIsPlatform();
  const { isAuthenticated, isLoading: isAuthenticationLoading } =
    useAuthentication();

  const {
    query: { orgSlug: routeOrgSlug },
    isReady: isRouterReady,
  } = useRouter();

  const orgSlug = slug ?? routeOrgSlug;
  const isOrgSlugAvailable = Boolean(orgSlug);

  const shouldFetchOrg =
    isPlatform &&
    isRouterReady &&
    isOrgSlugAvailable &&
    isAuthenticated &&
    !isAuthenticationLoading;

  const { data, loading, error, refetch } = useGetOrganizationQuery({
    fetchPolicy: 'cache-and-network',
    skip: !shouldFetchOrg,
    variables: {
      orgSlug: (orgSlug as string) ?? '',
    },
  });

  const {
    organizations: [org],
  } = data || { organizations: [] };
  return {
    org,
    loading: org ? false : loading || isAuthenticationLoading,
    error: error
      ? new Error(error?.message || 'Unknown error occurred.')
      : null,
    refetch,
  };
}
