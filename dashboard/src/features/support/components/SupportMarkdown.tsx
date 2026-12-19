import { memo, useMemo } from 'react';
import Markdown, { defaultUrlTransform } from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { useSupportTicketAttachmentList } from '@/features/support/hooks/useSupportTicketAttachments';
import { supportAttachmentId } from '@/features/support/utils/attachments';
import SupportEditorAttachment from './SupportEditorAttachment';

interface SupportMarkdownProps {
  children: string;
  ticketId?: string;
  deleteActions?: ReadonlyMap<string, VoidFunction>;
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
function SupportMarkdown({
  children,
  ticketId,
  deleteActions,
}: SupportMarkdownProps) {
  // Messages mount as replies arrive; the list itself stays current through
  // the ticket subscription, so mounting a message doesn't refetch it.
  const attachments = useSupportTicketAttachmentList(ticketId, false);
  const files = useMemo(
    () =>
      new Map(
        (attachments.isError ? [] : (attachments.data ?? [])).map(
          (attachment) => [attachment.id as string, attachment.file],
        ),
      ),
    [attachments.data, attachments.isError],
  );
  // A file its uploader deleted leaves the list; its message then shows nothing
  // in its place. While the list loads or fails, keep the placeholder instead.
  function deleted(id: string) {
    return !attachments.isLoading && !attachments.isError && !files.has(id);
  }
  function resolve(id: string) {
    return {
      file: files.get(id) ?? undefined,
      loading: attachments.isLoading,
    };
  }
  return (
    <div className="prose prose-sm dark:prose-invert max-w-none prose-pre:overflow-x-auto break-words prose-td:break-words [overflow-wrap:anywhere]">
      <Markdown
        remarkPlugins={[remarkGfm]}
        urlTransform={(url) =>
          supportAttachmentId(url) ? url : defaultUrlTransform(url)
        }
        components={{
          a: ({ href, children: label }) => {
            const id = href ? supportAttachmentId(href) : undefined;
            if (id) {
              if (!ticketId) {
                return <span>{label}</span>;
              }
              if (deleted(id)) {
                return null;
              }
              return (
                <SupportEditorAttachment
                  id={id}
                  scope={{ ticketId }}
                  name={typeof label === 'string' ? label : 'Attachment'}
                  resolved={resolve(id)}
                  onRemove={deleteActions?.get(id)}
                  compact
                />
              );
            }
            return href ? (
              <a href={href} target="_blank" rel="noopener noreferrer">
                {label}
              </a>
            ) : (
              <span>{label}</span>
            );
          },
          img: ({ src, alt }) => {
            const id =
              typeof src === 'string' ? supportAttachmentId(src) : undefined;
            if (id && ticketId && deleted(id)) {
              return null;
            }
            return id && ticketId ? (
              <SupportEditorAttachment
                id={id}
                scope={{ ticketId }}
                name={alt || 'Image'}
                resolved={resolve(id)}
                onRemove={deleteActions?.get(id)}
                compact
                reserveThumbnail
              />
            ) : (
              <span>[Image: {alt || 'image'}]</span>
            );
          },
          p: ({ children: content }) => (
            <p className="whitespace-pre-wrap">{content}</p>
          ),
        }}
      >
        {children}
      </Markdown>
    </div>
  );
}

export default memo(SupportMarkdown);
