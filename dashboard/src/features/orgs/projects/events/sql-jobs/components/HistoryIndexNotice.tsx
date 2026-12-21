import { useQuery } from '@tanstack/react-query';
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/v3/alert';
import { Button } from '@/components/ui/v3/button';
import { TextLink } from '@/components/ui/v3/text-link';
import { useAdminApiTarget } from '@/features/orgs/projects/common/hooks/useAdminApiTarget';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import {
  fetchSqlJobRows,
  SQL_JOBS_QUERY_KEY,
} from '@/features/orgs/projects/events/sql-jobs/api';
import {
  HISTORY_INDEX_SQL,
  historyIndexChange,
} from '@/features/orgs/projects/events/sql-jobs/history-index';
import { useSqlJobMutation } from '@/features/orgs/projects/events/sql-jobs/use-sql-jobs';
import { useProject } from '@/features/orgs/projects/hooks/useProject';

export default function HistoryIndexNotice({
  disabled,
}: {
  disabled: boolean;
}) {
  const { project, error } = useProject();
  const target = useAdminApiTarget();
  const hosted = useIsPlatform();
  const mutation = useSqlJobMutation();
  const index = useQuery({
    queryKey: [SQL_JOBS_QUERY_KEY, project?.subdomain, 'history-index'],
    enabled: Boolean(target && project),
    queryFn: async () => {
      const [present] = await fetchSqlJobRows<boolean>(
        target!,
        HISTORY_INDEX_SQL,
      );
      return present ?? null;
    },
    staleTime: 60_000,
  });

  if (!project || error || index.isError || index.data !== false) {
    return null;
  }

  const useGit = hosted && project.githubRepository !== null;
  return (
    <Alert iconPosition="top">
      <AlertTitle>Speed up run history</AlertTitle>
      <AlertDescription className="space-y-2">
        <p>
          An index helps Postgres find each job’s recent runs without scanning
          the whole history. Creating it can briefly delay new history entries.
        </p>
        {useGit ? (
          <p>
            Open your project in the local CLI dashboard, create the migration
            in SQL scheduler settings, then commit and deploy it through Git.
          </p>
        ) : (
          <>
            <p>
              {hosted
                ? 'Add the index directly to this database.'
                : 'Apply the index locally and save it as a migration in your project.'}
            </p>
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={disabled || mutation.isPending}
              onClick={() => mutation.mutate(historyIndexChange)}
            >
              {hosted ? 'Create index' : 'Create migration'}
            </Button>
            {mutation.isError && (
              <p role="alert">
                Could not create the index. Check database permissions and
                whether the index name is already in use.
              </p>
            )}
          </>
        )}
        <p>
          <TextLink
            href="https://docs.nhost.io/products/database/extensions#pg_cron"
            external
          >
            View recommended SQL
          </TextLink>
        </p>
      </AlertDescription>
    </Alert>
  );
}
