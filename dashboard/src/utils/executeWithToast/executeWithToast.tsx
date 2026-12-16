import type { ApolloError } from '@apollo/client';
import type { ComponentType } from 'react';
import { toast } from 'react-hot-toast';
import {
  ErrorToast,
  type ErrorToastProps,
} from '@/components/common/ErrorToast';

interface ErrorExtensions {
  internal?: { error?: { message?: string } };
}

const getInternalErrorMessage = (
  error: Error | ApolloError | undefined,
): string | null => {
  if (!error) {
    return null;
  }

  if ('graphQLErrors' in error) {
    const graphqlError = error.graphQLErrors[0];
    const extensions = graphqlError?.extensions as ErrorExtensions | undefined;
    return (
      extensions?.internal?.error?.message || graphqlError?.message || null
    );
  }

  if (error instanceof Error) {
    return error.message;
  }

  return null;
};

function resolveErrorMessage(
  error: Error,
  errorMessage: string | ((error: Error) => string),
): string {
  if (typeof errorMessage === 'function') {
    return errorMessage(error);
  }

  return getInternalErrorMessage(error) || errorMessage;
}

export interface ExecuteWithToastOptions<T> {
  loadingMessage: string;
  successMessage: string | ((result: T) => string);
  errorMessage: string | ((error: Error) => string);
  onError?: (error: Error) => void;
}

export default async function executeWithToast<T>(
  call: () => Promise<T>,
  {
    loadingMessage,
    successMessage,
    errorMessage,
    onError,
  }: ExecuteWithToastOptions<T>,
  ErrorComponent: ComponentType<ErrorToastProps> = ErrorToast,
): Promise<T | null> {
  let loadingToastId: string | null = null;

  try {
    loadingToastId = toast.loading(loadingMessage);

    const result = await call();

    toast.dismiss(loadingToastId);

    const message =
      typeof successMessage === 'function'
        ? successMessage(result)
        : successMessage;
    toast.success(message);

    return result;
  } catch (caught) {
    // Anything can be thrown. A value that isn't an Error shows the fallback
    // message, as it did before.
    const error =
      caught instanceof Error
        ? caught
        : new Error(
            typeof errorMessage === 'string' ? errorMessage : String(caught),
          );

    if (loadingToastId) {
      toast.dismiss(loadingToastId);
    }

    onError?.(error);

    const resolvedErrorMessage = resolveErrorMessage(error, errorMessage);

    toast(
      ({ id }) => (
        <ErrorComponent
          toastId={id}
          errorMessage={resolvedErrorMessage}
          error={error}
        />
      ),
      {
        className: 'error-toast',
        duration: Number.POSITIVE_INFINITY,
      },
    );

    return null;
  }
}
