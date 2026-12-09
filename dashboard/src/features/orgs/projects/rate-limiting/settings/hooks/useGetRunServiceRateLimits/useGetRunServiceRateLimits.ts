import type { ApolloError } from '@apollo/client';
import { useMemo } from 'react';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import { useLocalMimirClient } from '@/features/orgs/projects/hooks/useLocalMimirClient';
import { useProject } from '@/features/orgs/projects/hooks/useProject';
import { DEFAULT_RATE_LIMITS } from '@/features/orgs/projects/rate-limiting/settings/utils/constants';
import { parseIntervalNameUnit } from '@/features/orgs/projects/rate-limiting/settings/utils/parseIntervalNameUnit';
import {
  type GetRunServicesRateLimitQuery,
  useGetLocalRunServiceRateLimitQuery,
  useGetRunServicesRateLimitQuery,
} from '@/generated/graphql';

type RunService = Pick<
  NonNullable<GetRunServicesRateLimitQuery['app']>['runServices'][number],
  'config'
> & {
  id?: string;
  serviceID?: string;
  createdAt?: string;
  updatedAt?: string;
  subdomain?: string;
};

export interface UseGetRunServiceRateLimitsReturn {
  services: {
    name?: string;
    id?: string;
    enabled?: boolean;
    ports?: {
      type?: string;
      port?: string;
      publish?: boolean | null;
      rateLimit?: {
        limit?: number;
        interval?: number;
        intervalUnit?: string;
      };
    }[];
  }[];
  loading: boolean;
  error?: ApolloError;
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function useGetRunServiceRateLimits(): UseGetRunServiceRateLimitsReturn {
  const { project } = useProject();
  const isPlatform = useIsPlatform();
  const localMimirClient = useLocalMimirClient();
  const {
    data,
    loading: loadingPlatformServices,
    error: platformServicesError,
  } = useGetRunServicesRateLimitQuery({
    variables: {
      appID: project?.id,
      resolve: false,
    },
    skip: !isPlatform,
  });

  const {
    loading: loadingLocalServices,
    data: localServicesData,
    error: localServicesError,
  } = useGetLocalRunServiceRateLimitQuery({
    variables: { appID: project?.id, resolve: false },
    skip: isPlatform,
    client: localMimirClient,
  });

  const platformServices = useMemo(
    () => data?.app?.runServices.map((service) => service) ?? [],
    [data],
  );

  const localServices = useMemo(
    () => localServicesData?.runServiceConfigs.map((service) => service) ?? [],
    [localServicesData],
  );

  const services: RunService[] = isPlatform ? platformServices : localServices;
  const loading = isPlatform ? loadingPlatformServices : loadingLocalServices;
  const error = isPlatform ? platformServicesError : localServicesError;

  const servicesInfo = services.map((service) => {
    const enabled = service?.config?.ports?.some(
      (port) => port?.rateLimit && port?.type === 'http' && port?.publish,
    );

    const ports = service?.config?.ports?.map((port) => {
      const { interval, intervalUnit } = parseIntervalNameUnit(
        port?.rateLimit?.interval,
      );
      const rateLimit = {
        limit: port?.rateLimit?.limit || DEFAULT_RATE_LIMITS.limit,
        interval: interval || DEFAULT_RATE_LIMITS.interval,
        intervalUnit: intervalUnit || DEFAULT_RATE_LIMITS.intervalUnit,
      };
      return {
        type: port?.type,
        publish: port?.publish,
        port: port?.port,
        rateLimit,
      };
    });

    return {
      enabled,
      name: service.config?.name,
      id: service.id ?? service.serviceID,
      ports,
    };
  });

  return { services: servicesInfo, loading, error };
}
