import type { ReactNode } from 'react';
import { useState } from 'react';
import { executeWithProjectToast } from '@/features/orgs/projects/common/utils/executeWithProjectToast';
import { useAppClient } from '@/features/orgs/projects/hooks/useAppClient';
import { useProject } from '@/features/orgs/projects/hooks/useProject';
import { downloadBlob } from '@/utils/downloadBlob';
import { showErrorToast } from '@/utils/toast';
import { previewableFileTypes } from './constants';
import FilePreviewDialog from './FilePreviewDialog';
import { getFileSource } from './utils';
import ViewFileButton from './ViewFileButton';

export interface PreviewProps {
  fetchBlob: (
    init: RequestInit,
    size?: { width?: number; height?: number },
  ) => Promise<Blob | null>;
  mimeType?: string;
  alt?: string;
  blob?: Blob;
  id: string;
}

export type DataGridPreviewCellProps = PreviewProps & {
  fallbackPreview?: ReactNode;
  isDisabled: boolean;
  downloadExpiration: number;
  presignedUrlsEnabled?: boolean;
};

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function DataGridPreviewCell({
  fetchBlob,
  blob,
  mimeType,
  id,
  alt,
  fallbackPreview,
  isDisabled,
  downloadExpiration,
  presignedUrlsEnabled,
}: DataGridPreviewCellProps) {
  const [isDialogOpen, setIsDialogOpen] = useState(false);
  const appClient = useAppClient();
  const { project } = useProject();

  const isPreviewable = previewableFileTypes.some(
    (type) => mimeType?.startsWith(type) || mimeType === type,
  );

  async function handleOpenPreview() {
    if (!mimeType) {
      showErrorToast('File preview unavailable: unknown file type.');
      return;
    }

    if (isPreviewable) {
      setIsDialogOpen(true);
      return;
    }

    await executeWithProjectToast(
      async () => {
        try {
          const source = await getFileSource({
            appClient,
            id,
            adminSecret: project!.config!.hasura.adminSecret,
            presignedUrlsEnabled,
          });

          if (source instanceof URL) {
            window.open(source.href, '_blank', 'noopener noreferrer');
            return 'open';
          }

          downloadBlob(source, alt || id);
          return 'download';
        } catch (err) {
          throw new Error(
            `Could not open file. ${err instanceof Error ? err.message : 'Unknown error'}`,
          );
        }
      },
      {
        loadingMessage: 'Opening file...',
        successMessage: (action) =>
          action === 'download'
            ? 'Download started.'
            : 'File opened in a new tab.',
        errorMessage: 'Could not open file.',
      },
    );
  }

  return (
    <>
      <ViewFileButton
        fetchBlob={fetchBlob}
        blob={blob}
        mimeType={mimeType}
        id={id}
        alt={alt}
        fallbackPreview={fallbackPreview}
        isDisabled={isDisabled}
        onClick={handleOpenPreview}
      />
      <FilePreviewDialog
        open={isDialogOpen}
        onOpenChange={setIsDialogOpen}
        id={id}
        mimeType={mimeType}
        alt={alt}
        downloadExpiration={downloadExpiration}
        presignedUrlsEnabled={presignedUrlsEnabled}
      />
    </>
  );
}
