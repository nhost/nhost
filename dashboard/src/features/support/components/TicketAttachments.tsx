import { Download, FilePlus2, Trash2, X } from 'lucide-react';
import { useRef, useState } from 'react';
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/v3/alert-dialog';
import { Button, ButtonWithLoading } from '@/components/ui/v3/button';
import { Spinner } from '@/components/ui/v3/spinner';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/v3/tooltip';
import { execPromiseWithErrorToast } from '@/features/orgs/utils/execPromiseWithErrorToast';
import { useSupportSession } from '@/features/support/hooks/useSupportSession';
import type { SupportTicketAttachmentsController } from '@/features/support/hooks/useSupportTicketAttachments';
import {
  isSupportImage,
  type SupportAttachmentFile,
  type SupportAttachmentScope,
} from '@/features/support/utils/attachments';
import { SupportError } from './SupportArea';
import SupportAttachmentPreview from './SupportAttachmentPreview';
import SupportImageViewer from './SupportImageViewer';

function DeleteAttachmentButton({
  name,
  disabled,
  onDelete,
}: {
  name?: string | null;
  disabled: boolean;
  onDelete?: VoidFunction;
}) {
  if (!onDelete) {
    return null;
  }
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Button
          type="button"
          variant="subtle"
          className="hover:text-destructive dark:hover:text-destructive"
          disabled={disabled}
          aria-label={`Delete ${name ?? 'attachment'}`}
          onClick={onDelete}
        >
          <Trash2 className="size-4" />
        </Button>
      </TooltipTrigger>
      <TooltipContent>Delete</TooltipContent>
    </Tooltip>
  );
}

interface TicketAttachmentsProps {
  controller: SupportTicketAttachmentsController;
  closed: boolean;
  scope?: SupportAttachmentScope;
  onInsert?: (file: SupportAttachmentFile) => void;
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function TicketAttachments({
  controller,
  closed,
  scope,
  onInsert,
}: TicketAttachmentsProps) {
  const { role } = useSupportSession();
  const previewTrigger = useRef<HTMLButtonElement>(null);
  const [previewID, setPreviewID] = useState<string>();
  const [previewOpen, setPreviewOpen] = useState(false);
  const {
    attachments,
    files,
    rejected,
    download,
    uploading,
    unavailable,
    removeRejected,
    discard,
    deleteActions,
    deleting,
    cancelDelete,
  } = controller;
  const previewFile = attachments.isError
    ? undefined
    : files.find((attachment) => attachment.file?.id === previewID)?.file;
  function downloadFile(file: SupportAttachmentFile) {
    void execPromiseWithErrorToast(
      () =>
        download.mutateAsync({ id: file.id, name: file.name ?? 'attachment' }),
      {
        loadingMessage: 'Downloading attachment…',
        successMessage: 'Attachment downloaded',
        errorMessage:
          'Unable to download this attachment. Your access may have changed.',
      },
    );
  }
  async function deleteFile() {
    if (!deleting || !deleteActions.has(deleting.id)) {
      return;
    }
    const result = await execPromiseWithErrorToast(
      () => discard.mutateAsync(deleting.id),
      {
        loadingMessage: 'Deleting attachment…',
        successMessage: 'Attachment deleted',
        errorMessage: 'Unable to delete this attachment.',
      },
    );
    if (result !== null) {
      cancelDelete();
    }
  }
  if (
    !attachments.isError &&
    !attachments.isLoading &&
    files.length === 0 &&
    rejected.length === 0
  ) {
    return null;
  }
  return (
    <section
      aria-label="Ticket attachments"
      className="space-y-4 rounded-lg border p-4"
    >
      <h2 className="flex items-center gap-2 font-semibold text-sm">
        Attachments
        {!attachments.isError && !attachments.isLoading && ` · ${files.length}`}
      </h2>
      {attachments.isError ? (
        <SupportError
          message="Unable to load attachments. Your access may have changed."
          retry={() => {
            void attachments.refetch();
          }}
        />
      ) : attachments.isLoading ? (
        <Spinner>Loading attachments…</Spinner>
      ) : (
        <>
          {files.length === 0 && (
            <p className="text-muted-foreground text-sm">No attachments yet.</p>
          )}
          <ul className="space-y-3">
            {files.map((attachment) => (
              <li
                key={attachment.id}
                className="flex items-center justify-between gap-3 text-sm"
              >
                <div className="flex min-w-0 items-center gap-3">
                  {scope &&
                  attachment.file &&
                  isSupportImage(attachment.file.mimeType ?? '') ? (
                    <button
                      type="button"
                      aria-label={`View ${attachment.file.name ?? 'attachment'} full size`}
                      className="shrink-0 cursor-pointer rounded-md border hover:border-primary/50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                      onClick={(event) => {
                        previewTrigger.current = event.currentTarget;
                        setPreviewID(attachment.file?.id);
                        setPreviewOpen(true);
                      }}
                    >
                      <SupportAttachmentPreview
                        file={attachment.file}
                        className="size-8 border-0"
                      />
                    </button>
                  ) : (
                    <SupportAttachmentPreview
                      file={attachment.file}
                      className="size-8"
                    />
                  )}
                  <div className="min-w-0">
                    <p className="truncate text-muted-foreground text-xs">
                      {attachment.file?.name ?? 'Attachment unavailable'}
                    </p>
                  </div>
                </div>
                {attachment.file && (
                  <div className="flex shrink-0 gap-1">
                    <Tooltip>
                      <TooltipTrigger asChild>
                        <Button
                          type="button"
                          variant="subtle"
                          disabled={download.isPending}
                          aria-label={`Download ${attachment.file.name ?? 'attachment'}`}
                          onClick={() => {
                            const file = attachment.file;
                            if (!file) {
                              return;
                            }
                            downloadFile(file);
                          }}
                        >
                          <Download className="size-4" />
                        </Button>
                      </TooltipTrigger>
                      <TooltipContent>Download</TooltipContent>
                    </Tooltip>
                    {!closed && onInsert && (
                      <Tooltip>
                        <TooltipTrigger asChild>
                          <Button
                            type="button"
                            variant="subtle"
                            disabled={unavailable}
                            aria-label={`Insert ${attachment.file.name ?? 'attachment'} into reply`}
                            onClick={() =>
                              attachment.file && onInsert(attachment.file)
                            }
                          >
                            <FilePlus2 className="size-4" />
                          </Button>
                        </TooltipTrigger>
                        <TooltipContent>Add to reply</TooltipContent>
                      </Tooltip>
                    )}
                    <DeleteAttachmentButton
                      name={attachment.file.name}
                      disabled={discard.isPending}
                      onDelete={deleteActions.get(attachment.id)}
                    />
                  </div>
                )}
              </li>
            ))}
          </ul>
        </>
      )}
      {!closed && rejected.length > 0 && (
        <div className="space-y-3 border-t pt-4">
          <ul className="space-y-2" aria-live="polite">
            {rejected.map((item) => (
              <li
                key={item.id}
                className="flex items-center justify-between gap-3 text-sm"
              >
                <div className="min-w-0 break-words">
                  <span>{item.file.name}</span>
                  <p className="text-muted-foreground text-xs">{item.error}</p>
                </div>
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  aria-label={`Remove ${item.file.name}`}
                  disabled={uploading}
                  onClick={() => removeRejected(item.id)}
                >
                  <X className="size-4" />
                </Button>
              </li>
            ))}
          </ul>
        </div>
      )}
      <AlertDialog
        open={!!deleting && deleteActions.has(deleting.id)}
        onOpenChange={(open) => {
          if (!open && !discard.isPending) {
            cancelDelete();
          }
        }}
      >
        <AlertDialogContent className="flex w-full max-w-lg flex-col gap-6 p-12 text-left text-foreground">
          <AlertDialogHeader className="gap-2">
            <AlertDialogTitle className="text-xl">
              Delete attachment
            </AlertDialogTitle>
            <AlertDialogDescription className="break-words">
              {deleting?.file?.name ?? 'This attachment'} will be removed from
              this ticket for everyone. This can't be undone.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter className="mt-6 gap-2 sm:space-x-0">
            <AlertDialogCancel disabled={discard.isPending}>
              Cancel
            </AlertDialogCancel>
            <ButtonWithLoading
              type="button"
              variant="destructive"
              loading={discard.isPending}
              onClick={() => {
                void deleteFile();
              }}
            >
              Delete
            </ButtonWithLoading>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
      {scope && previewFile && (
        <SupportImageViewer
          open={previewOpen}
          onOpenChange={setPreviewOpen}
          trigger={previewTrigger}
          file={previewFile}
          filename={previewFile.name ?? 'Attachment'}
          scope={scope}
          requestRole={role}
          onDownload={() => downloadFile(previewFile)}
          downloading={download.isPending}
        />
      )}
    </section>
  );
}
