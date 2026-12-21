import type { Row } from '@tanstack/react-table';
import { Maximize, Minimize, X } from 'lucide-react';
import { useState } from 'react';
import { Button, ButtonWithLoading } from '@/components/ui/v3/button';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/v3/tooltip';
import { executeWithProjectToast } from '@/features/orgs/projects/common/utils/executeWithProjectToast';
import { useDeleteScheduledEventMutation } from '@/features/orgs/projects/events/common/hooks/useDeleteScheduledEventMutation';
import type { ScheduledEventLogEntry } from '@/utils/hasura-api/generated/schemas';

interface OneOffEventsLogActionsCellProps {
  row: Row<ScheduledEventLogEntry>;
}

export default function OneOffEventsLogActionsCell({
  row,
}: OneOffEventsLogActionsCellProps) {
  const { status, id: scheduledEventId } = row.original;
  const [
    isThisDeleteScheduledEventActionLoading,
    setIsThisDeleteScheduledEventActionLoading,
  ] = useState(false);
  const {
    mutateAsync: deleteScheduledEvent,
    isPending: isDeleteScheduledEventLoading,
  } = useDeleteScheduledEventMutation();

  const handleDeleteScheduledEvent = async () => {
    setIsThisDeleteScheduledEventActionLoading(true);
    await executeWithProjectToast(
      async () => {
        await deleteScheduledEvent({
          type: 'one_off',
          eventId: scheduledEventId,
        });
      },
      {
        loadingMessage: 'Deleting scheduled event...',
        successMessage: 'Scheduled event deleted successfully.',
        errorMessage: 'An error occurred while deleting the scheduled event.',
      },
    );
    setIsThisDeleteScheduledEventActionLoading(false);
  };

  return (
    <div className="inline-flex w-fit items-center gap-0.5">
      <Button
        variant="subtle"
        size="icon-sm"
        aria-label="Invocation logs"
        aria-expanded={row.getIsExpanded()}
        onClick={row.getToggleExpandedHandler()}
      >
        {row.getIsExpanded() ? (
          <Minimize className="size-4" />
        ) : (
          <Maximize className="size-4" />
        )}
      </Button>
      {status === 'scheduled' && (
        <Tooltip>
          <TooltipTrigger asChild>
            <ButtonWithLoading
              variant="subtle"
              size="icon-sm"
              onClick={handleDeleteScheduledEvent}
              disabled={isDeleteScheduledEventLoading}
              loading={isThisDeleteScheduledEventActionLoading}
              loaderClassName="mr-0 size-5"
              data-testid="delete-scheduled-event"
            >
              {!isThisDeleteScheduledEventActionLoading && (
                <X className="size-4" />
              )}
            </ButtonWithLoading>
          </TooltipTrigger>
          <TooltipContent>
            <p>Delete Scheduled Event</p>
          </TooltipContent>
        </Tooltip>
      )}
    </div>
  );
}
