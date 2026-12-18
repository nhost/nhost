import { useQuery } from '@tanstack/react-query';
import { CodeBlock } from '@/components/presentational/CodeBlock';
import { Spinner } from '@/components/ui/v3/spinner';
import { useAppClient } from '@/features/orgs/projects/hooks/useAppClient';
import { useProject } from '@/features/orgs/projects/hooks/useProject';

const MAX_JSON_PREVIEW_BYTES = 1024 * 1024;

export interface JsonFilePreviewProps {
  id: string;
}

export default function JsonFilePreview({ id }: JsonFilePreviewProps) {
  const appClient = useAppClient();
  const { project } = useProject();
  const {
    data: text,
    isLoading,
    isError,
  } = useQuery({
    queryKey: ['file-json-preview', project?.id, id],
    queryFn: async ({ signal }) => {
      const adminSecret = project?.config?.hasura.adminSecret;
      if (!adminSecret) {
        throw new Error('Project configuration is unavailable.');
      }

      const { body } = await appClient.storage.getFile(
        id,
        {},
        {
          signal,
          headers: {
            'x-hasura-admin-secret': adminSecret,
            // The end is inclusive. Read one extra byte to detect a truncated file.
            Range: `bytes=0-${MAX_JSON_PREVIEW_BYTES}`,
          },
        },
      );

      return body.size > MAX_JSON_PREVIEW_BYTES ? null : body.text();
    },
    retry: false,
    cacheTime: 0,
  });

  if (isLoading) {
    return <Spinner>Loading preview...</Spinner>;
  }

  if (isError) {
    return <p role="alert">Could not load the JSON preview.</p>;
  }

  if (text === null) {
    return (
      <p>
        This file is too large to preview. JSON previews are limited to 1 MiB.
      </p>
    );
  }

  return (
    <CodeBlock
      className="mt-0 h-full overflow-auto p-4 text-sm"
      copyToClipboardToastTitle="JSON"
    >
      {text}
    </CodeBlock>
  );
}
