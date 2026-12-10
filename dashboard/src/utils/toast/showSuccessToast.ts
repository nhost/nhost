import {
  type Renderable,
  type Toast,
  type ToastOptions,
  toast,
  type ValueOrFunction,
} from 'react-hot-toast';

/**
 * Shows a success the screen doesn't show itself. An action that waits for a
 * request uses `execPromiseWithErrorToast` instead.
 */
export default function showSuccessToast(
  message: ValueOrFunction<Renderable, Toast>,
  options?: ToastOptions,
) {
  return toast.success(message, options);
}
