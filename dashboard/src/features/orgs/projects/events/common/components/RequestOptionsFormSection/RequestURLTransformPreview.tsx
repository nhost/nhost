import debounce from 'lodash.debounce';
import { useEffect, useMemo, useState } from 'react';
import { useFormContext } from 'react-hook-form';
import { Skeleton } from '@/components/ui/v3/skeleton';
import { useTestWebhookTransformQuery } from '@/features/orgs/projects/events/common/hooks/useTestWebhookTransformQuery';
import {
  buildTestWebhookTransformDTO,
  type WebhookTransformFormValues,
} from '@/features/orgs/projects/events/common/utils/buildTestWebhookTransformDTO';
import { isEmptyValue } from '@/lib/utils';
import type { TestWebhookTransformArgs } from '@/utils/hasura-api/generated/schemas';

function getPreviewArgs(formValues: WebhookTransformFormValues) {
  try {
    return {
      args: buildTestWebhookTransformDTO({ formValues }),
      argsError: null,
    };
  } catch (err) {
    return {
      args: {
        webhook_url: '',
        body: {},
        env: {},
        request_transform: {},
        session_variables: {},
      } satisfies TestWebhookTransformArgs,
      argsError:
        err instanceof Error
          ? err
          : new Error('Failed to build test webhook transform arguments.'),
    };
  }
}

export default function RequestURLTransformPreview() {
  const form = useFormContext();
  const formValues = form.watch() as WebhookTransformFormValues;
  const { args, argsError } = useMemo(
    () => getPreviewArgs(formValues),
    [formValues],
  );

  const [debouncedArgs, setDebouncedArgs] =
    useState<TestWebhookTransformArgs>(args);

  const debouncedSetArgs = useMemo(
    () =>
      debounce((nextArgs: TestWebhookTransformArgs) => {
        setDebouncedArgs(nextArgs);
      }, 500),
    [],
  );

  useEffect(() => {
    debouncedSetArgs(args);
    return () => debouncedSetArgs.cancel();
  }, [args, debouncedSetArgs]);

  const { data, isLoading, error } = useTestWebhookTransformQuery(
    debouncedArgs,
    {
      queryOptions: {
        enabled: !argsError,
      },
    },
  );

  const url = data?.webhook_url;
  const canRun = !argsError && !isEmptyValue(formValues.webhook);
  const showLoading = canRun && isLoading && !error;

  let errorMessage: string | null = null;
  if (argsError) {
    errorMessage = argsError.message;
  } else if (error) {
    errorMessage = error.message || 'Validation failed';
  }
  const missingWebhook = !errorMessage && isEmptyValue(formValues.webhook);

  return (
    <div className="flex flex-col gap-2">
      <h3 className="font-medium text-foreground text-sm">
        URL transform preview
        {showLoading ? ' (loading...)' : ''}
      </h3>
      <div className="relative">
        <p className="rounded-md bg-muted-foreground/10 p-2 font-mono text-muted-foreground text-sm dark:bg-muted">
          {missingWebhook ? (
            <span className="font-sans">
              Add a webhook URL in General to see the preview.
            </span>
          ) : (
            url || '\u00A0'
          )}
        </p>
        {showLoading && (
          <Skeleton className="pointer-events-none absolute inset-px h-full w-full rounded-[5px] opacity-50" />
        )}
        {errorMessage && (
          <div className="absolute inset-px flex items-center rounded-[5px] bg-background/90 px-2 backdrop-blur-sm">
            <p className="text-destructive text-sm">{errorMessage}</p>
          </div>
        )}
      </div>
    </div>
  );
}
