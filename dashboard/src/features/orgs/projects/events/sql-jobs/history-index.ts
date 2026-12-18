import { withPostgresRole } from '@/features/orgs/projects/common/extensions/utils/withPostgresRole';
import type { SqlJobChange } from './types';

// Match the keys and their ordering, not the name chosen by the installer.
// jobid is fixed by the history filter; runid is never null. A backward
// scan is equally useful if both ordering keys are reversed.
export const HISTORY_INDEX_SQL = `SELECT to_json(EXISTS (
  SELECT 1 FROM pg_catalog.pg_index i
  JOIN pg_catalog.pg_class idx ON idx.oid = i.indexrelid
  JOIN pg_catalog.pg_am am ON am.oid = idx.relam
  JOIN pg_catalog.pg_attribute job ON job.attrelid = i.indrelid AND job.attnum = i.indkey[0]
  JOIN pg_catalog.pg_attribute started ON started.attrelid = i.indrelid AND started.attnum = i.indkey[1]
  JOIN pg_catalog.pg_attribute run ON run.attrelid = i.indrelid AND run.attnum = i.indkey[2]
  WHERE i.indrelid = pg_catalog.to_regclass('cron.job_run_details')
    AND am.amname = 'btree' AND i.indisvalid AND i.indisready
    AND i.indpred IS NULL AND i.indnkeyatts >= 3
    AND job.attname = 'jobid' AND started.attname = 'start_time' AND run.attname = 'runid'
    AND ((i.indoption[1] = 1 AND (i.indoption[2] & 1) = 1)
      OR (i.indoption[1] = 2 AND (i.indoption[2] & 1) = 0))
)) AS data WHERE pg_catalog.to_regclass('cron.job_run_details') IS NOT NULL`;

export const historyIndexChange: SqlJobChange = {
  name: 'add_cron_run_history_index',
  up: withPostgresRole(`CREATE INDEX job_run_details_jobid_start_time_idx
  ON cron.job_run_details (jobid, start_time DESC NULLS LAST, runid DESC)`),
  down: withPostgresRole(
    'DROP INDEX cron.job_run_details_jobid_start_time_idx',
  ),
};
