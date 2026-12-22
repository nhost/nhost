import type { Table as TanStackTable } from '@tanstack/react-table';
import { Eye } from 'lucide-react';
import { useState } from 'react';
import { Button } from '@/components/ui/v3/button';
import { Dialog, DialogTrigger } from '@/components/ui/v3/dialog';
import { ScheduledEventInvocationDialogContent } from '@/features/orgs/projects/events/common/components/ScheduledEventInvocationDialogContent';
import type { InvocationLogEntry } from '@/utils/hasura-api/generated/schemas';
import type { OneOffInvocationLogsDataTableMeta } from './types';

export default function InvocationLogActionsCell({
  row,
  table,
}: {
  row: InvocationLogEntry;
  table: TanStackTable<InvocationLogEntry>;
}) {
  const meta = table.options.meta as OneOffInvocationLogsDataTableMeta;

  const [open, setOpen] = useState(false);

  const handleOpenChange = (newOpen: boolean) => {
    setOpen(newOpen);
    if (!newOpen) {
      setTimeout(() => {
        meta.setSelectedLog(null);
      }, 100);
    }
  };

  return (
    <div className="flex items-center gap-1">
      <Dialog open={open} onOpenChange={handleOpenChange}>
        <DialogTrigger asChild>
          <Button
            variant="subtle"
            size="icon-sm"
            aria-label="View invocation details"
            onClick={() => meta.setSelectedLog(row)}
          >
            <Eye className="h-4 w-4" />
          </Button>
        </DialogTrigger>
        <ScheduledEventInvocationDialogContent log={meta.selectedLog} />
      </Dialog>
    </div>
  );
}
