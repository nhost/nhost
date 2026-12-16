import { useAuthentication } from '@/providers/Authentication';

function useAccessToken() {
  const { session } = useAuthentication();

  return session?.accessToken;
}

export default useAccessToken;
