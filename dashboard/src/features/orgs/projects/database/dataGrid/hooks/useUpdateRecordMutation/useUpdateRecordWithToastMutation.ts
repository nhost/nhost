import { useEffect, useState } from 'react';
import { removeToast, showLoadingToast, showSuccessToast } from '@/utils/toast';
import type { UseUpdateRecordMutationOptions } from './useUpdateRecordMutation';
import useUpdateRecordMutation from './useUpdateRecordMutation';

export interface UseUpdateRecordWithToastMutationOptions
  extends UseUpdateRecordMutationOptions {}

/**
 * This hook is a wrapper around a fetch call that updates a row in a table. It
 * also shows toast messages based on the result of the mutation.
 *
 * @param options - Options to use for the mutation.
 * @returns The result of the mutation.
 */
export default function useUpdateRecordWithToastMutation(
  options: UseUpdateRecordWithToastMutationOptions = {},
) {
  const [toastId, setToastId] = useState<string>();
  const { status, ...rest } = useUpdateRecordMutation(options);

  useEffect(() => {
    if (status === 'loading') {
      const loadingToastId = showLoadingToast('Saving data...', {
        id: 'data-browser-data-save',
      });

      setToastId(loadingToastId);
    }

    // Error should be handled where it occurred
    if (status === 'error' && toastId) {
      removeToast(toastId);
    }

    if (status === 'success' && toastId) {
      setTimeout(() => {
        removeToast(toastId);
        showSuccessToast('Your changes were successfully saved.');
      }, 300);
    }
  }, [status, toastId]);

  return { status, ...rest };
}
