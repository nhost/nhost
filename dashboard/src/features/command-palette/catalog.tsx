// biome-ignore lint/style/noExcessiveLinesPerFile: existing violation; split this file when you change it. Never add new suppressions for this rule.
import {
  SiGraphql as GraphQLIcon,
  SiDocker as ServicesIcon,
} from '@icons-pack/react-simple-icons';
import {
  Sparkles as AIIcon,
  ChartLineIcon,
  Code,
  DatabaseIcon,
  FileTextIcon,
  HomeIcon,
  RocketIcon,
  HardDrive as StorageIcon,
  UserIcon,
  Zap,
} from 'lucide-react';
import type { ReactElement } from 'react';

export type PaletteGate = 'platform' | 'settings';

interface PageEntry<Slug extends string = string> {
  name: string;
  slug: Slug;
  route: string;
  icon?: ReactElement;
  gate?: PaletteGate;
}

const definePages = <Slugs extends string>(
  pages: ReadonlyArray<PageEntry<Slugs>>,
): ReadonlyArray<PageEntry<Slugs>> => pages;

export const projectPages = definePages([
  {
    name: 'Overview',
    icon: <HomeIcon className="h-4 w-4" />,
    route: '',
    slug: 'overview',
  },
  {
    name: 'Database',
    icon: <DatabaseIcon className="h-4 w-4" />,
    route: 'database/browser/default',
    slug: 'database',
  },
  {
    name: 'GraphQL',
    icon: <GraphQLIcon className="h-4 w-4" />,
    route: 'graphql',
    slug: 'graphql',
  },
  {
    name: 'Events',
    icon: <Zap className="h-4 w-4" />,
    route: 'events/event-triggers',
    slug: 'events',
  },
  {
    name: 'Auth',
    icon: <UserIcon className="h-4 w-4" />,
    route: 'auth/users',
    slug: 'auth',
  },
  {
    name: 'Storage',
    icon: <StorageIcon className="h-4 w-4" />,
    route: 'storage/buckets',
    slug: 'storage',
  },
  {
    name: 'AI',
    icon: <AIIcon className="h-4 w-4" />,
    route: 'ai/assistants',
    slug: 'ai',
    gate: 'settings',
  },
  {
    name: 'Functions',
    icon: <Code className="h-4 w-4" />,
    route: 'functions/browser',
    slug: 'functions',
  },
  {
    name: 'Run',
    icon: <ServicesIcon className="h-4 w-4" />,
    route: 'run',
    slug: 'run',
  },
  {
    name: 'Deployments',
    icon: <RocketIcon className="h-4 w-4" />,
    route: 'deployments',
    slug: 'deployments',
    gate: 'platform',
  },
  {
    name: 'Logs',
    icon: <FileTextIcon className="h-4 w-4" />,
    route: 'logs',
    slug: 'logs',
  },
  {
    name: 'Metrics',
    icon: <ChartLineIcon className="h-4 w-4" />,
    route: 'metrics',
    slug: 'metrics',
    gate: 'platform',
  },
  {
    name: 'Settings',
    route: 'settings',
    slug: 'settings',
    gate: 'settings',
  },
]);

export const projectSettingsPages = definePages([
  { name: 'General', slug: 'general', route: '' },
]);

export const projectGraphQLPages = definePages([
  {
    name: 'Playground',
    slug: 'playground',
    route: 'graphql',
  },
  {
    name: 'Schema',
    slug: 'schema',
    route: 'graphql/schema',
  },
  {
    name: 'Remote Schemas',
    slug: 'remote-schemas',
    route: 'graphql/remote-schemas',
  },
  {
    name: 'Actions',
    slug: 'actions',
    route: 'graphql/actions',
  },
  {
    name: 'Metadata',
    slug: 'metadata',
    route: 'graphql/metadata',
  },
  {
    name: 'Console',
    slug: 'console',
    route: 'graphql/console',
  },
  {
    name: 'Settings',
    slug: 'settings',
    route: 'graphql/settings',
    gate: 'settings',
  },
]);

const projectEventsPages = definePages([
  {
    name: 'Event Triggers',
    slug: 'event-triggers',
    route: 'events/event-triggers',
  },
  {
    name: 'Cron Triggers',
    slug: 'cron-triggers',
    route: 'events/cron-triggers',
  },
  {
    name: 'One-Off Scheduled Events',
    slug: 'one-offs',
    route: 'events/one-offs',
  },
]);

export const projectAuthPages = definePages([
  {
    name: 'Users',
    slug: 'users',
    route: 'auth/users',
  },
  {
    name: 'OAuth2 Clients',
    slug: 'oauth2-clients',
    route: 'auth/oauth2-clients',
  },
  {
    name: 'Settings',
    slug: 'settings',
    route: 'auth/settings',
    gate: 'settings',
  },
]);

export const projectMetricsPages = definePages([
  {
    name: 'Metrics',
    slug: 'metrics',
    route: 'metrics',
    gate: 'platform',
  },
  {
    name: 'Settings',
    slug: 'settings',
    route: 'metrics/settings',
    gate: 'settings',
  },
]);

export const projectDeploymentsPages = definePages([
  {
    name: 'Deployments',
    slug: 'deployments',
    route: 'deployments',
    gate: 'platform',
  },
  {
    name: 'Settings',
    slug: 'settings',
    route: 'deployments/settings',
    gate: 'settings',
  },
]);

export const projectRunPages = definePages([
  {
    name: 'Services',
    slug: 'services',
    route: 'run',
  },
  {
    name: 'Settings',
    slug: 'settings',
    route: 'run/settings',
    gate: 'settings',
  },
]);

export const projectFunctionsPages = definePages([
  {
    name: 'Functions',
    slug: 'functions',
    route: 'functions/browser',
  },
  {
    name: 'Settings',
    slug: 'settings',
    route: 'functions/settings',
    gate: 'settings',
  },
]);

export const projectStoragePages = definePages([
  {
    name: 'Storage',
    slug: 'storage',
    route: 'storage/buckets',
  },
  {
    name: 'Settings',
    slug: 'settings',
    route: 'storage/settings',
    gate: 'settings',
  },
]);

export const projectDatabasePages = definePages([
  {
    name: 'Table Editor & Browser',
    slug: 'browser',
    route: 'database/browser/default',
  },
  {
    name: 'Schema Navigator',
    slug: 'schema',
    route: 'database/schema/default',
  },
  {
    name: 'Native Queries',
    slug: 'native-queries',
    route: 'database/native-queries/default',
  },
  {
    name: 'SQL Console',
    slug: 'sql-console',
    route: 'database/console/default',
  },
  {
    name: 'Extensions',
    slug: 'extensions',
    route: 'database/extensions/default',
  },
  {
    name: 'Backups',
    slug: 'backups',
    route: 'database/backups',
    gate: 'platform',
  },
  {
    name: 'Settings',
    slug: 'settings',
    route: 'database/settings',
    gate: 'settings',
  },
]);

export const projectAIPages = definePages([
  { name: 'Agents', slug: 'assistants', route: 'ai/assistants' },
  { name: 'File Stores', slug: 'file-stores', route: 'ai/file-stores' },
  {
    name: 'Auto-Embeddings',
    slug: 'auto-embeddings',
    route: 'ai/auto-embeddings',
  },
  {
    name: 'Settings',
    slug: 'settings',
    route: 'ai/settings',
    gate: 'settings',
  },
]);

export const orgPages = definePages([
  { name: 'Projects', slug: 'projects', route: 'projects', gate: 'platform' },
  { name: 'Settings', slug: 'settings', route: 'settings', gate: 'platform' },
  { name: 'Members', slug: 'members', route: 'members', gate: 'platform' },
  { name: 'Billing', slug: 'billing', route: 'billing', gate: 'platform' },
  {
    name: 'Billing usage',
    slug: 'billing-usage',
    route: 'billing/usage',
    gate: 'platform',
  },
]);

export interface PaletteGating {
  isNotPlatform: boolean;
  shouldDisableSettings: boolean;
}

export const isHiddenFromPalette = (
  gate: PaletteGate | undefined,
  gating: PaletteGating,
): boolean =>
  (gate === 'platform' && gating.isNotPlatform) ||
  (gate === 'settings' && gating.shouldDisableSettings);

type ProjectPage = (typeof projectPages)[number];

export const getOrgUrl = (orgSlug: string) => `/orgs/${orgSlug}`;

export const getProjectUrl = (orgSlug: string, appSubdomain: string) =>
  `${getOrgUrl(orgSlug)}/projects/${appSubdomain}`;

export const getSettingsPageRoute = (page: { route: string }) =>
  page.route ? `settings/${page.route}` : 'settings';

export const projectSubPagesBySlug = {
  database: projectDatabasePages,
  graphql: projectGraphQLPages,
  events: projectEventsPages,
  auth: projectAuthPages,
  storage: projectStoragePages,
  functions: projectFunctionsPages,
  run: projectRunPages,
  deployments: projectDeploymentsPages,
  metrics: projectMetricsPages,
  ai: projectAIPages,
} satisfies Partial<Record<ProjectPage['slug'], ReadonlyArray<PageEntry>>>;
