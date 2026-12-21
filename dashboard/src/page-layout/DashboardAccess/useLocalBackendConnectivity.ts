import { useQuery } from '@tanstack/react-query';
import { getHasuraApiUrl } from '@/utils/env';

export default function useLocalBackendConnectivity() {
  const url = `${getHasuraApiUrl()}/v1/version`;
  return useQuery({
    queryKey: ['localBackendConnectivity', url],
    queryFn: async ({ signal }) => {
      const response = await fetch(url, { signal });
      if (!response.ok) {
        throw new Error(`Backend returned HTTP ${response.status}`);
      }

      const data: unknown = await response.json();
      if (
        typeof data !== 'object' ||
        data === null ||
        !('version' in data) ||
        typeof data.version !== 'string'
      ) {
        throw new Error('Unexpected backend version response.');
      }

      return true;
    },
    retry: true,
    retryDelay: 5000,
    cacheTime: 0,
    networkMode: 'always',
  });
}
