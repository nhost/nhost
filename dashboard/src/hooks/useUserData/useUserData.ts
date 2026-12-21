import { useAuthentication } from '@/providers/Authentication';

function useUserData() {
  const authenticationContext = useAuthentication();

  const userData = authenticationContext.user;

  return userData;
}

export default useUserData;
