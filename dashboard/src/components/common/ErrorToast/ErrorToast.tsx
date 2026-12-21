import BaseErrorToast, { type BaseErrorToastProps } from './BaseErrorToast';

export interface ErrorToastProps
  extends Pick<BaseErrorToastProps, 'toastId' | 'error' | 'additionalInfo'> {
  errorMessage: string;
}

export default function ErrorToast({
  errorMessage,
  ...props
}: ErrorToastProps) {
  return (
    <BaseErrorToast {...props}>
      <span className="flex-grow overflow-hidden whitespace-normal break-words">
        {errorMessage ||
          'An unknown error has occurred, please try again later!'}
      </span>
    </BaseErrorToast>
  );
}
