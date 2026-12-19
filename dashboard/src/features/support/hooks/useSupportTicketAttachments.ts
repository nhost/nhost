import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { type RefObject, useMemo, useRef, useState } from 'react';
import {
  attachmentValidationError,
  SUPPORT_ATTACHMENT_TOKEN_PATTERN,
  type SupportAttachmentFile,
  supportAttachmentIds,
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

function useReplyFiles(ticketId: string) {
  const [localFiles, setLocalFiles] = useState(new Map<string, File>());
  const [rejected, setRejected] = useState<
    { id: string; file: File; error: string }[]
  >([]);
  const uploaded = useRef(new Map<string, string>());

  function stageFiles(files: File[]) {
    const added = new Map<string, File>();
    const tokens: SupportAttachmentFile[] = [];
    for (const file of files) {
      const id = crypto.randomUUID();
      const error = attachmentValidationError(file);
      if (error) {
        showErrorToast(error);
        setRejected((current) => [...current, { id, file, error }]);
        continue;
      }
      added.set(id, file);
      tokens.push({ id, name: file.name, mimeType: file.type });
    }
    setLocalFiles((current) => new Map([...current, ...added]));
    return tokens;
  }

  return {
    localFiles,
    stageFiles,
    rejected,
    removeRejected: (id: string) =>
      setRejected((items) => items.filter((item) => item.id !== id)),
    clearReplyFiles() {
      setLocalFiles(new Map());
      setRejected([]);
      uploaded.current.clear();
    },
    prepareReply: usePrepareReply(ticketId, localFiles, uploaded),
  };
}

function usePrepareReply(
  ticketId: string,
  localFiles: Map<string, File>,
  uploaded: RefObject<Map<string, string>>,
) {
  const client = useQueryClient();
  const { queryKey, request, uploadAttachment } = useSupportSession();
  return useMutation({
    retry: false,
    mutationFn: async (body: string) => {
      // The document is authoritative, including keyboard deletion, undo and duplicates.
      for (const id of supportAttachmentIds(body)) {
        const file = localFiles.get(id);
        if (!file || uploaded.current.has(id)) {
          continue;
        }
        const reservation =
          await request<DashboardReserveSupportAttachmentMutation>(
            DashboardReserveSupportAttachmentDocument,
            { ticketId },
          );
        const uploadId = reservation.insertSupportAttachmentUpload?.id;
        if (!uploadId) {
          throw new Error('Unable to reserve an upload ID.');
        }
        await uploadAttachment(uploadId, file);
        uploaded.current.set(id, uploadId);
      }
      return body.replace(
        SUPPORT_ATTACHMENT_TOKEN_PATTERN,
        (token: string, _image: string, _label: string, id: string) => {
          const uploadId = uploaded.current.get(id);
          return uploadId
            ? `${token.slice(0, -id.length - 1)}${uploadId})`
            : token;
        },
      );
    },
    onSettled: () => {
      if (uploaded.current.size > 0) {
        return client.invalidateQueries({
          queryKey: [...queryKey, 'attachments', ticketId],
        });
      }
      return undefined;
    },
  });
}

function useAttachmentDeletion(
  files: SupportTicketAttachment[] | undefined,
  disabled: boolean,
) {
  const { user, role } = useSupportSession();
  const [deletingId, setDeletingId] = useState<string>();
  const deleteActions = useMemo(() => {
    const actions = new Map<string, VoidFunction>();
    if (!disabled && user) {
      for (const attachment of files ?? []) {
        if (
          attachment.file &&
          attachment.uploadedByUserID === user.id &&
          attachment.uploadedByRole === role
        ) {
          actions.set(attachment.id, () => setDeletingId(attachment.id));
        }
      }
    }
    return actions;
  }, [disabled, files, role, user]);
  return {
    deleteActions,
    deleting: files?.find((file) => file.id === deletingId),
    cancelDelete: () => setDeletingId(undefined),
  };
}

export function useSupportTicketAttachments(
  ticketId: string,
  closed: boolean,
  disabled: boolean,
) {
  const { queryKey, request, downloadAttachment } = useSupportSession();
  const client = useQueryClient();
  const replyFiles = useReplyFiles(ticketId);
  const attachmentsKey = [...queryKey, 'attachments', ticketId];
  const attachments = useSupportTicketAttachmentList(ticketId);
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
    },
    onSettled: () => client.invalidateQueries({ queryKey: attachmentsKey }),
  });
  const uploading = replyFiles.prepareReply.isPending;
  const deletion = useAttachmentDeletion(
    attachments.data,
    closed || disabled || attachments.isError,
  );
  return {
    attachments,
    ...replyFiles,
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
    ...deletion,
  };
}

export type SupportTicketAttachmentsController = ReturnType<
  typeof useSupportTicketAttachments
>;
