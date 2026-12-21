import { Plus } from 'lucide-react';
import Link from 'next/link';
import { Button } from '@/components/ui/v3/button';
import type { SqlJob } from '@/features/orgs/projects/events/sql-jobs/types';
export default function RetentionSettings({
  retentionJob,
  retentionJobHref,
  canCreateJob,
  onCreateRetentionJob,
  saving,
}: {
  retentionJob?: SqlJob;
  retentionJobHref?: string;
  canCreateJob: boolean;
  onCreateRetentionJob: VoidFunction;
  saving: boolean;
}) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 rounded-md border bg-muted/30 p-4 text-sm">
      {retentionJob && retentionJobHref ? (
        <>
          <p className="text-muted-foreground">
            Old run history is deleted by{' '}
            <span className="font-medium text-foreground">
              {retentionJob.jobname ?? `Job ${retentionJob.jobid}`}
            </span>
            .
          </p>
          <Button asChild variant="link" size="inline">
            <Link href={retentionJobHref}>View job</Link>
          </Button>
        </>
      ) : (
        <>
          <p className="text-muted-foreground">
            Run history is never deleted, so it keeps growing.
          </p>
          <Button
            type="button"
            variant="outline"
            disabled={!canCreateJob || saving}
            onClick={onCreateRetentionJob}
          >
            <Plus />
            Create cleanup job
          </Button>
        </>
      )}
    </div>
  );
}
