import { CheckIcon, XIcon } from 'lucide-react';
import type { DefaultToastOptions } from 'react-hot-toast';

export function getToastBackgroundColor() {
  return 'hsl(var(--error-toast-bg))';
}

/**
 * The default options of every toast, set once on the app's `<Toaster>`.
 * @see {@link https://react-hot-toast.com/docs/toast}
 */
export const getToastStyleProps: () => DefaultToastOptions = () => ({
  style: {
    minWidth: '400px',
    backgroundColor: getToastBackgroundColor(),
    color: '#fff',
  },
  success: {
    duration: 5000,
    icon: <CheckIcon className="h-4 w-4" />,
  },
  error: {
    duration: 5000,
    icon: <XIcon className="h-4 w-4" />,
  },
});
