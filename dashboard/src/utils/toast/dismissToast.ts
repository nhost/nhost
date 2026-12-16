import { toast } from 'react-hot-toast';

export default function dismissToast(toastId: string) {
  toast.dismiss(toastId);
}
