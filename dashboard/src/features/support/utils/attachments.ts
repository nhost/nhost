import { z } from 'zod';

export interface SupportAttachmentFile {
  id: string;
  name?: string | null;
  mimeType?: string | null;
}

export type SupportAttachmentUploaded = (
  attachment: SupportAttachmentFile,
  source: File,
) => void;

export type SupportAttachmentScope =
  { ticketId: string; draftId?: never } | { draftId: string; ticketId?: never };

export const SUPPORT_ATTACHMENT_TOKEN_PATTERN =
  /(!?)\[((?:\\.|[^\]\\\n])*)\]\(attachment:([^\s)]+)\)/g;

export function supportAttachmentId(url: string): string | undefined {
  if (!url.startsWith('attachment:')) {
    return undefined;
  }
  const id = url.slice('attachment:'.length);
  return z.uuid().safeParse(id).success ? id : undefined;
}

export function supportAttachmentIds(markdown: string): Set<string> {
  const ids = new Set<string>();
  for (const match of markdown.matchAll(SUPPORT_ATTACHMENT_TOKEN_PATTERN)) {
    const id = supportAttachmentId(`attachment:${match[3]}`);
    if (id) {
      ids.add(id);
    }
  }
  return ids;
}

export function withoutSupportAttachments(markdown: string): string {
  return markdown.replace(
    SUPPORT_ATTACHMENT_TOKEN_PATTERN,
    (token: string, _image: string, _label: string, id: string) =>
      supportAttachmentId(`attachment:${id}`) ? '' : token,
  );
}

export function supportAttachmentMarkdown(file: SupportAttachmentFile): string {
  const label = (file.name || 'attachment')
    .replace(/[\r\n]/g, ' ')
    .replace(/[\\[\]`*_<>!]/g, '\\$&');
  return `${file.mimeType?.startsWith('image/') ? '!' : ''}[${label}](attachment:${file.id})`;
}

export function isSupportImage(mimeType: string): boolean {
  return [
    'image/png',
    'image/jpeg',
    'image/gif',
    'image/webp',
    'image/avif',
  ].includes(mimeType);
}

export const SUPPORT_ATTACHMENT_BUCKET = 'support_tickets_attachments';
export const MAX_SUPPORT_ATTACHMENT_SIZE = 5_000_000;

const attachmentFileSchema = z
  .file()
  .min(1, 'Empty files cannot be attached.')
  .max(MAX_SUPPORT_ATTACHMENT_SIZE, 'Files must be 5 MB or smaller.');

export function attachmentValidationError(file: File): string | undefined {
  return attachmentFileSchema.safeParse(file).error?.issues[0]?.message;
}
