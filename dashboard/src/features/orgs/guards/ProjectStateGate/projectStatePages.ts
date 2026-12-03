const baseProjectPageRoute = '/orgs/[orgSlug]/projects/[appSubdomain]/';

function toRoutes(pages: string[]): Set<string> {
  return new Set(pages.map((page) => baseProjectPageRoute.concat(page)));
}

const runningProjectPages = toRoutes([
  'database/browser/[dataSourceSlug]',
  'database/console/[dataSourceSlug]',
  'database/browser/[dataSourceSlug]/[schemaSlug]/tables/[tableSlug]',
  'database/browser/[dataSourceSlug]/[schemaSlug]/functions/[functionOID]',
  'database/schema/[dataSourceSlug]',
  'database/native-queries/[dataSourceSlug]',
  'database/native-queries/[dataSourceSlug]/models/[modelSlug]',
  'database/native-queries/[dataSourceSlug]/queries/[querySlug]',
  'database/extensions/[dataSourceSlug]',
  'graphql',
  'graphql/schema',
  'graphql/remote-schemas',
  'graphql/remote-schemas/[remoteSchemaSlug]',
  'graphql/actions',
  'graphql/actions/[actionSlug]',
  'graphql/actions/custom-types',
  'graphql/metadata',
  'events/event-triggers',
  'events/event-triggers/[eventTriggerSlug]',
  'events/cron-jobs',
  'events/cron-jobs/webhook/[cronTriggerSlug]',
  'events/cron-jobs/sql/[jobId]',
  'events/cron-jobs/settings',
  'events/one-offs',
  'graphql/console',
  'auth/users',
  'auth/oauth2-clients',
  'storage/buckets',
  'storage/buckets/[...bucketId]',
  'ai/auto-embeddings',
  'ai/assistants',
  'ai/file-stores',
  'metrics',
]);

const sidebarSkeletonPages = toRoutes([
  'events/event-triggers',
  'events/event-triggers/[eventTriggerSlug]',
  'events/cron-jobs',
  'events/cron-jobs/webhook/[cronTriggerSlug]',
  'events/cron-jobs/sql/[jobId]',
  'events/cron-jobs/settings',
  'storage/buckets',
  'storage/buckets/[...bucketId]',
  'graphql/remote-schemas',
  'graphql/remote-schemas/[remoteSchemaSlug]',
  'graphql/actions',
  'graphql/actions/[actionSlug]',
  'graphql/actions/custom-types',
  'database/browser/[dataSourceSlug]',
  'database/browser/[dataSourceSlug]/[schemaSlug]/tables/[tableSlug]',
  'database/browser/[dataSourceSlug]/[schemaSlug]/functions/[functionOID]',
  'database/native-queries/[dataSourceSlug]',
  'database/native-queries/[dataSourceSlug]/models/[modelSlug]',
  'database/native-queries/[dataSourceSlug]/queries/[querySlug]',
]);

/**
 * Whether the given route only works when the project's services are running,
 * so it should be replaced with a project-state screen while the project is
 * paused/pausing/unpausing/restoring.
 */
export function requiresRunningProject(route: string): boolean {
  return runningProjectPages.has(route);
}

/**
 * Whether the project-state screen's skeleton should include a sidebar for the
 * given route. Only pages whose sidebar loads its contents from the project
 * qualify — a static link sidebar has nothing to stand in for.
 */
export function hasSidebarSkeleton(route: string): boolean {
  return sidebarSkeletonPages.has(route);
}
