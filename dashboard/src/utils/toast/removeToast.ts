import { toast } from 'react-hot-toast';

/** Removes a toast at once, without its exit animation. */
export default function removeToast(toastId?: string) {
  toast.remove(toastId);
}
