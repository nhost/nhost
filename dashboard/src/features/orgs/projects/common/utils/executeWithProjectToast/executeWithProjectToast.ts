import { ProjectErrorToast } from '@/features/orgs/projects/common/components/ProjectErrorToast';
import {
  type ExecuteWithToastOptions,
  executeWithToast,
} from '@/utils/executeWithToast';

export default function executeWithProjectToast<T>(
  call: () => Promise<T>,
  options: ExecuteWithToastOptions<T>,
) {
  return executeWithToast(call, options, ProjectErrorToast);
}
