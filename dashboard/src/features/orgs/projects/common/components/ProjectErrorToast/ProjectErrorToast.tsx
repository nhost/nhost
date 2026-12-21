import {
  ErrorToast,
  type ErrorToastProps,
} from '@/components/common/ErrorToast';
import { isMetadataConflictError } from '@/features/orgs/projects/common/utils/isMetadataConflictError';
import { useProject } from '@/features/orgs/projects/hooks/useProject';
import MetadataConflictToast from './MetadataConflictToast';

export default function ProjectErrorToast({
  toastId,
  error,
  errorMessage,
}: ErrorToastProps) {
  const { project } = useProject();
  const info = { projectId: project?.id };

  if (isMetadataConflictError(error)) {
    return (
      <MetadataConflictToast
        toastId={toastId}
        error={error}
        additionalInfo={info}
      />
    );
  }

  return (
    <ErrorToast
      toastId={toastId}
      error={error}
      errorMessage={errorMessage}
      additionalInfo={info}
    />
  );
}
