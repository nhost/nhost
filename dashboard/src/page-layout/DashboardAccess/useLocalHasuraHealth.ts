import { useQuery } from '@tanstack/react-query';
import { getHasuraApiUrl } from '@/utils/env';

export default function useLocalHasuraHealth() {
  const url = `${getHasuraApiUrl()}/v1/version`;
  return useQuery({
    queryKey: ['localHasuraHealth', url],
    queryFn: async ({ signal }) => {
      const response = await fetch(url, { signal });
      if (!response.ok) {
        throw new Error(`Hasura returned HTTP ${response.status}`);
      }
      return true;
    },
    retry: true,
    retryDelay: 5000,
    cacheTime: 0,
    staleTime: Infinity,
    networkMode: 'always',
  });
}
