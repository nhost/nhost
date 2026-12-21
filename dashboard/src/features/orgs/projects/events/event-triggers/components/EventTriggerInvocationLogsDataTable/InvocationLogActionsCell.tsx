import type { UseQueryResult } from '@tanstack/react-query';
import type { Table as TanStackTable } from '@tanstack/react-table';
import { CalendarSync, Eye } from 'lucide-react';
import { useRef, useState } from 'react';
import { Button, ButtonWithLoading } from '@/components/ui/v3/button';
import { Dialog, DialogTrigger } from '@/components/ui/v3/dialog';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/v3/tooltip';
import { executeWithProjectToast } from '@/features/orgs/projects/common/utils/executeWithProjectToast';
import { DEFAULT_RETRY_TIMEOUT_SECONDS } from '@/features/orgs/projects/events/common/constants';
import { InvocationLogDetailsDialogContent } from '@/features/orgs/projects/events/event-triggers/components/InvocationLogDetailsDialogContent';
import useRedeliverEventMutation from '@/features/orgs/projects/events/event-triggers/hooks/useRedeliverEventMutation/useRedeliverEventMutation';
import { getCaughtErrorMessage } from '@/utils/getCaughtErrorMessage';
import type { GetEventAndInvocationLogsByIdResponse } from '@/utils/hasura-api/generated/schemas';
import type { EventInvocationLogEntry } from '@/utils/hasura-api/generated/schemas/eventInvocationLogEntry';
import { showErrorToast } from '@/utils/toast';
import type { EventTriggerInvocationLogsDataTableMeta } from './types';

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function InvocationLogActionsCell({
  row,
  table,
}: {
  row: EventInvocationLogEntry;
  table: TanStackTable<EventInvocationLogEntry>;
}) {
  const meta = table.options.meta as EventTriggerInvocationLogsDataTableMeta;

  const { mutateAsync: redeliverEvent, isPending: isRedelivering } =
    useRedeliverEventMutation();

  const [open, setOpen] = useState(false);

  const intervalRef = useRef<NodeJS.Timeout | null>(null);
  const [isThisRedeliverActionLoading, setIsThisRedeliverActionLoading] =
    useState(false);

  const tableRows = table.getCoreRowModel().rows;

  const isRedeliverDisabled = isRedelivering || meta.isRedeliverPending;

  const resetState = () => {
    if (intervalRef.current) {
      clearInterval(intervalRef.current);
      intervalRef.current = null;
    }
    setIsThisRedeliverActionLoading(false);
    meta.setIsRedeliverPending(false);
  };

  const handleOpenChange = (newOpen: boolean) => {
    setOpen(newOpen);
    if (!newOpen) {
      setTimeout(() => {
        meta.setSelectedLog(null);
      }, 100);
    }
  };

  // Stops waiting once the redelivered event's invocation shows up.
  const checkForNewInvocation = async () => {
    try {
      const { data, error } =
        (await meta.refetchInvocations()) as UseQueryResult<GetEventAndInvocationLogsByIdResponse>;
      if (error) {
        throw new Error('Failed to fetch invocation logs');
      }

      const originalIds = tableRows.map((tableRow) => tableRow.original.id);
      const newIds = data?.invocations?.map((invocation) => invocation.id);
      if (newIds?.some((id) => !originalIds.includes(id))) {
        resetState();
      }
    } catch (error) {
      showErrorToast(
        getCaughtErrorMessage(error, 'Failed to fetch invocation logs'),
      );
      resetState();
    }
  };

  const handleRedeliver = async () => {
    meta.setIsRedeliverPending(true);
    setIsThisRedeliverActionLoading(true);

    const redelivered = await executeWithProjectToast(
      async () => {
        await redeliverEvent({
          args: {
            event_id: row.event_id,
          },
        });
        return true;
      },
      {
        loadingMessage: 'Redelivering event...',
        successMessage: 'Event redelivered, waiting for its invocation log...',
        errorMessage: 'Failed to redeliver event. Please try again.',
      },
    );
    if (!redelivered) {
      resetState();
      return;
    }

    const start = Date.now();
    const timeoutMs =
      (meta.retryTimeoutSeconds ?? DEFAULT_RETRY_TIMEOUT_SECONDS) * 1000;

    intervalRef.current = setInterval(async () => {
      const elapsed = Date.now() - start;
      if (elapsed >= timeoutMs) {
        resetState();
        return;
      }
      await checkForNewInvocation();
    }, 1000);
  };

  return (
    <div className="flex items-center gap-1">
      <Tooltip>
        <TooltipTrigger asChild>
          <ButtonWithLoading
            variant="subtle"
            size="icon-sm"
            onClick={handleRedeliver}
            className="-ml-1"
            disabled={isRedeliverDisabled}
            loading={isThisRedeliverActionLoading}
            loaderClassName="mr-0 size-5"
          >
            {!isThisRedeliverActionLoading && (
              <CalendarSync className="size-4" />
            )}
          </ButtonWithLoading>
        </TooltipTrigger>
        <TooltipContent>
          <p>Redeliver Event Invocation</p>
        </TooltipContent>
      </Tooltip>
      <Dialog open={open} onOpenChange={handleOpenChange}>
        <DialogTrigger asChild>
          <Button
            variant="subtle"
            size="icon-sm"
            onClick={() => meta.setSelectedLog(row)}
          >
            <Eye className="h-4 w-4" />
          </Button>
        </DialogTrigger>
        <InvocationLogDetailsDialogContent log={meta.selectedLog} />
      </Dialog>
    </div>
  );
}
