import useGetSecurityKeys from '@/features/account/settings/hooks/useGetSecurityKeys';
import { useRemoveSecurityKeyMutation } from '@/generated/graphql';
import { useElevation } from '@/providers/Elevation';
import { executeWithToast } from '@/utils/executeWithToast';

function useRemoveSecurityKey() {
  const [removeSecurityKeyMutation] = useRemoveSecurityKeyMutation();
  const { requestElevation } = useElevation();
  const { refetch: refetchSecurityKeys } = useGetSecurityKeys();

  async function removeSecurityKey(id: string) {
    const permissionGranted = await requestElevation();

    if (!permissionGranted) {
      return;
    }

    await executeWithToast(
      async () => {
        await removeSecurityKeyMutation({ variables: { id } });
        await refetchSecurityKeys();
      },
      {
        loadingMessage: 'Removing passkey...',
        successMessage: 'Passkey removed.',
        errorMessage:
          'An error occurred while trying to remove the passkey. Please try again.',
      },
    );
  }

  return removeSecurityKey;
}

export default useRemoveSecurityKey;
