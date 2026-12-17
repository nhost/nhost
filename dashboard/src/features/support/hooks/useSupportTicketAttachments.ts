import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useRef, useState } from 'react';
import { execPromiseWithErrorToast } from '@/features/orgs/utils/execPromiseWithErrorToast';
import {
  attachmentValidationError,
  type SupportAttachmentUploaded,
} from '@/features/support/utils/attachments';
import {
  DashboardDiscardSupportTicketAttachmentDocument,
  type DashboardDiscardSupportTicketAttachmentMutation,
  DashboardReserveSupportAttachmentDocument,
  type DashboardReserveSupportAttachmentMutation,
  DashboardSupportAttachmentsDocument,
  type DashboardSupportAttachmentsQuery,
} from '@/generated/graphql';
import { downloadBlob } from '@/utils/downloadBlob';
import { showErrorToast } from '@/utils/toast';
import { useSupportSession } from './useSupportSession';

interface AttachmentUpload {
  id: number;
  file: File;
  status: 'pending' | 'uploading' | 'uploaded' | 'failed' | 'invalid';
  error?: string;
}

export type SupportTicketAttachment = NonNullable<
  DashboardSupportAttachmentsQuery['supportTicket']
>['attachments'][number];

// Every completed attachment of the ticket, all 100-row pages. Messages resolve
// their attachment references against this list instead of querying per file.
export function useSupportTicketAttachmentList(
  ticketId: string | undefined,
  refetchOnMount = true,
) {
  const { user, queryKey, request } = useSupportSession();
  return useQuery({
    queryKey: [...queryKey, 'attachments', ticketId],
    queryFn: async ({ signal }) => {
      const attachments: SupportTicketAttachment[] = [];
      for (let offset = 0; ; offset += 100) {
        const result = await request<DashboardSupportAttachmentsQuery>(
          DashboardSupportAttachmentsDocument,
          { ticketId, offset },
          signal,
        );
        if (!result.supportTicket) {
          throw new Error('This ticket is no longer accessible.');
        }
        attachments.push(...result.supportTicket.attachments);
        if (result.supportTicket.attachments.length < 100) {
          return attachments;
        }
      }
    },
    enabled: !!user && !!ticketId,
    cacheTime: 0,
    retry: false,
    refetchOnMount,
  });
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export function useSupportTicketAttachments(
  ticketId: string,
  closed: boolean,
  disabled: boolean,
) {
  const {
    user,
    role,
    queryKey,
    request,
    uploadAttachment,
    downloadAttachment,
  } = useSupportSession();
  const client = useQueryClient();
  const nextUploadId = useRef(0);
  // Files uploaded for the reply being written. Removing one from the editor
  // discards it, since nobody has seen it yet. Sending the reply clears this.
  const replyUploads = useRef(new Set<string>());
  const [uploads, setUploads] = useState<AttachmentUpload[]>([]);
  const attachmentsKey = [...queryKey, 'attachments', ticketId];
  const attachments = useSupportTicketAttachmentList(ticketId);
  function addUploads(files: File[]) {
    const added = files.map((file): AttachmentUpload => {
      const error = attachmentValidationError(file);
      nextUploadId.current += 1;
      return {
        id: nextUploadId.current,
        file,
        status: error ? 'invalid' : 'pending',
        error,
      };
    });
    setUploads((current) => [...current, ...added]);
    return added;
  }
  function updateUpload(id: number, changes: Partial<AttachmentUpload>) {
    setUploads((current) =>
      current.map((candidate) =>
        candidate.id === id ? { ...candidate, ...changes } : candidate,
      ),
    );
  }
  const upload = useMutation({
    retry: false,
    mutationFn: async (operation: {
      files?: File[];
      onUploaded?: SupportAttachmentUploaded;
      // biome-ignore lint/complexity/noExcessiveCognitiveComplexity: existing violation; split this function when you change it. Never add new suppressions for this rule.
    }) => {
      const selected = operation.files;
      if (closed || disabled || attachments.isError || attachments.isLoading) {
        throw new Error(
          'Attachments cannot be uploaded to this ticket right now.',
        );
      }
      const candidates = selected ? addUploads(selected) : uploads;
      let failed = 0;
      // One file per request preserves per-file outcomes without multipart ambiguity.
      for (const item of candidates.filter(
        (candidate) =>
          candidate.status === 'pending' || candidate.status === 'failed',
      )) {
        updateUpload(item.id, { status: 'uploading', error: undefined });
        try {
          const reservation =
            await request<DashboardReserveSupportAttachmentMutation>(
              DashboardReserveSupportAttachmentDocument,
              { ticketId },
            );
          if (!reservation.insertSupportAttachmentUpload) {
            throw new Error('Unable to reserve an upload ID.');
          }
          await uploadAttachment(
            reservation.insertSupportAttachmentUpload.id,
            item.file,
          );
          updateUpload(item.id, { status: 'uploaded' });
          replyUploads.current.add(
            reservation.insertSupportAttachmentUpload.id,
          );
          operation.onUploaded?.(
            {
              id: reservation.insertSupportAttachmentUpload.id,
              name: item.file.name,
              mimeType: item.file.type,
            },
            item.file,
          );
        } catch (error: unknown) {
          console.error(
            'Support attachment upload failed',
            error instanceof Error ? error.message : 'Unknown error',
          );
          failed += 1;
          updateUpload(item.id, {
            status: 'failed',
            error:
              'Upload could not be confirmed. Check the attachment list before retrying.',
          });
        }
      }
      if (failed > 0) {
        throw new Error(
          `${failed} file upload(s) could not be confirmed. Successful files are kept. Check attachments before retrying the failed files.`,
        );
      }
    },
    onSettled: () => client.invalidateQueries({ queryKey: attachmentsKey }),
  });
  const download = useMutation({
    mutationFn: async ({ id, name }: { id: string; name: string }) => {
      const blob = await downloadAttachment(id);
      downloadBlob(blob, name);
    },
  });
  const discard = useMutation({
    mutationFn: async (id: string) => {
      const result =
        await request<DashboardDiscardSupportTicketAttachmentMutation>(
          DashboardDiscardSupportTicketAttachmentDocument,
          { id, at: new Date().toISOString() },
        );
      if (result.updateSupportAttachmentUploads?.affected_rows !== 1) {
        throw new Error('Unable to delete this attachment.');
      }
      replyUploads.current.delete(id);
    },
    onSettled: () => client.invalidateQueries({ queryKey: attachmentsKey }),
  });
  const uploading = upload.isPending;
  return {
    attachments,
    uploads,
    download,
    uploading,
    unavailable:
      closed ||
      disabled ||
      uploading ||
      attachments.isError ||
      attachments.isLoading,
    files: attachments.data ?? [],
    discard,
    /** Only the uploader may delete a file, while the ticket is open. */
    canDelete: (attachment: SupportTicketAttachment) =>
      !closed &&
      !disabled &&
      attachment.uploadedByUserID === user?.id &&
      attachment.uploadedByRole === role,
    /** Called when the reply is sent: its files are now part of the conversation. */
    keepReplyUploads: () => replyUploads.current.clear(),
    /** Discards a file the editor no longer shows if it was uploaded for this reply. */
    discardReplyUpload: (id: string) => {
      if (!replyUploads.current.has(id)) {
        return;
      }
      void execPromiseWithErrorToast(() => discard.mutateAsync(id), {
        loadingMessage: 'Removing attachment…',
        successMessage: 'Attachment removed',
        errorMessage: 'Unable to remove this attachment.',
      });
    },
    uploadFiles: async (
      files?: File[],
      onUploaded?: SupportAttachmentUploaded,
    ) => {
      if (files) {
        let hasValidFile = false;
        for (const file of files) {
          const error = attachmentValidationError(file);
          if (error) {
            showErrorToast(error);
          } else {
            hasValidFile = true;
          }
        }
        if (!hasValidFile) {
          addUploads(files);
          return;
        }
      }
      return execPromiseWithErrorToast(
        () => upload.mutateAsync({ files, onUploaded }),
        {
          loadingMessage: 'Uploading files…',
          successMessage: 'Files uploaded',
          errorMessage: 'Unable to upload files.',
        },
      );
    },
    removeUpload: (id: number) => {
      if (!uploading) {
        setUploads((current) =>
          current.filter((candidate) => candidate.id !== id),
        );
      }
    },
  };
}

export type SupportTicketAttachmentsController = ReturnType<
  typeof useSupportTicketAttachments
>;
