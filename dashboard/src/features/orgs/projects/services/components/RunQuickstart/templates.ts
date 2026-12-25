import * as TOML from '@iarna/toml';
import {
  SiMeilisearch,
  SiNginx,
  SiNodedotjs,
  SiPostgresql,
} from '@icons-pack/react-simple-icons';
import { Database } from 'lucide-react';
import type { ComponentType } from 'react';
import { PortTypes } from '@/features/orgs/projects/services/components/ServiceForm/components/PortsFormSection/PortsFormSectionTypes';
import { defaultServiceFormValues } from '@/features/orgs/projects/services/components/ServiceForm/ServiceFormTypes';
import {
  MeilisearchSetup,
  MetabaseSetup,
  ValkeySetup,
} from './DataServiceSetup';
import PgHeroSetup from './PgHeroSetup';
import { MetabaseLogo, ValkeyLogo } from './TemplateLogos';
import type { TemplateSetupProps } from './TemplateSetup';

export interface ServiceTemplate {
  category: 'Data tools' | 'Caching' | 'Web' | 'Workers';
  setup?: ComponentType<TemplateSetupProps>;
  environment?: { name: string; value: string }[];
  storage?: { name: string; path: string; capacity: number }[];
  compute?: { cpu: number; memory: number };
  slug: string;
  name: string;
  icon: ComponentType<{ className?: string }>;
  iconClassName: string;
  description: string;
  image: string;
  runtime: string;
  command?: string[];
  schedule?: string;
  port?: { port: number; type: PortTypes; publish: boolean };
  verify: string;
}

export const ServiceTemplates: ServiceTemplate[] = [
  {
    slug: 'pghero',
    name: 'PgHero',
    category: 'Data tools',
    icon: SiPostgresql,
    iconClassName: 'text-[#336791] dark:text-sky-400',
    description: 'Find slow queries and missing indexes in Postgres.',
    runtime: 'PgHero',
    image: 'ankane/pghero:v4.1.1',
    compute: { cpu: 125, memory: 256 },
    port: { port: 8080, type: PortTypes.HTTP, publish: true },
    environment: [
      { name: 'DATABASE_URL', value: '{{ secrets.PGHERO_DATABASE_URL }}' },
      { name: 'PGHERO_USERNAME', value: 'pghero' },
      { name: 'PGHERO_PASSWORD', value: '{{ secrets.PGHERO_PASSWORD }}' },
    ],
    setup: PgHeroSetup,
    verify:
      'Open the service URL and sign in as pghero to review query performance.',
  },
  {
    slug: 'valkey',
    name: 'Valkey',
    category: 'Caching',
    icon: ValkeyLogo,
    iconClassName: 'object-contain dark:brightness-0 dark:invert',
    description: 'Cache sessions and track counters.',
    runtime: 'Valkey',
    image: 'valkey/valkey:9.2.2-alpine',
    compute: { cpu: 250, memory: 512 },
    storage: [{ name: 'data', path: '/data', capacity: 1 }],
    port: { port: 6379, type: PortTypes.TCP, publish: false },
    command: [
      'valkey-server',
      '--requirepass',
      '{{ secrets.VALKEY_PASSWORD }}',
      '--appendonly',
      'yes',
      '--maxmemory',
      '256mb',
    ],
    setup: ValkeySetup,
    verify: 'Send PING from your Valkey client and check for a PONG response.',
  },
  {
    slug: 'meilisearch',
    name: 'Meilisearch',
    category: 'Data tools',
    icon: SiMeilisearch,
    iconClassName: 'text-[#E13987] dark:text-pink-400',
    description: 'Add typo-tolerant search to your app.',
    runtime: 'Meilisearch',
    image: 'getmeili/meilisearch:v1.60.2',
    compute: { cpu: 500, memory: 1024 },
    storage: [{ name: 'indexes', path: '/meili_data', capacity: 1 }],
    port: { port: 7700, type: PortTypes.HTTP, publish: false },
    environment: [
      { name: 'MEILI_ENV', value: 'production' },
      { name: 'MEILI_MASTER_KEY', value: '{{ secrets.MEILI_MASTER_KEY }}' },
      { name: 'MEILI_NO_ANALYTICS', value: 'true' },
    ],
    setup: MeilisearchSetup,
    verify:
      'From another service, send GET /health to check that Meilisearch is available.',
  },
  {
    slug: 'metabase',
    name: 'Metabase',
    category: 'Data tools',
    icon: MetabaseLogo,
    iconClassName: 'object-contain',
    description: 'Build charts and dashboards from your data.',
    runtime: 'Metabase',
    image: 'metabase/metabase:v0.66.3.3',
    compute: { cpu: 1000, memory: 2048 },
    port: { port: 3000, type: PortTypes.HTTP, publish: false },
    environment: [
      { name: 'MB_DB_TYPE', value: 'postgres' },
      {
        name: 'MB_DB_CONNECTION_URI',
        value: '{{ secrets.MB_DB_CONNECTION_URI }}',
      },
      {
        name: 'MB_ENCRYPTION_SECRET_KEY',
        value: '{{ secrets.MB_ENCRYPTION_SECRET_KEY }}',
      },
      { name: 'MB_ANON_TRACKING_ENABLED', value: 'false' },
    ],
    setup: MetabaseSetup,
    verify:
      'Sign in and connect your Nhost database with a read-only role to start building charts.',
  },
  {
    slug: 'web',
    category: 'Web',
    name: 'NGINX web server',
    icon: SiNginx,
    iconClassName: 'text-[#009639] dark:text-green-400',
    description: 'Serve a static page at a public URL.',
    runtime: 'NGINX',
    image: 'nginxinc/nginx-unprivileged:stable-alpine',
    port: { port: 8080, type: PortTypes.HTTP, publish: true },
    verify:
      'Open the service URL in your browser to see the NGINX welcome page.',
  },
  {
    slug: 'cache',
    category: 'Caching',
    name: 'Memcached',
    icon: Database,
    iconClassName: 'text-teal-600 dark:text-teal-400',
    description: 'Cache frequent database queries in memory.',
    runtime: 'Memcached',
    image: 'memcached:1.6-alpine',
    port: { port: 11211, type: PortTypes.TCP, publish: false },
    verify:
      'From another service in this project, connect to run-cache:11211 with a Memcached client.',
  },
  {
    slug: 'worker',
    category: 'Workers',
    name: 'Node.js worker',
    icon: SiNodedotjs,
    iconClassName: 'text-[#539E43] dark:text-green-400',
    description: 'Run a task once per minute.',
    runtime: 'Node.js',
    image: 'node:24-alpine',
    schedule: 'Every 60s',
    command: ['node', '-e', "setInterval(()=>console.log('heartbeat'),60000)"],
    verify: 'Check the worker logs for a new “heartbeat” message every minute.',
  },
];

export function getServiceConfig({
  slug,
  image,
  port,
  command,
  environment,
  storage,
  compute = defaultServiceFormValues.compute,
}: ServiceTemplate) {
  return {
    name: slug,
    ...(command && { command }),
    image: { image },
    ...(environment && { environment }),
    ...(port && { ports: [port] }),
    resources: {
      replicas: defaultServiceFormValues.replicas,
      compute,
      ...(storage && { storage }),
    },
  };
}

export function formatServiceToml({
  resources,
  ...service
}: ReturnType<typeof getServiceConfig>) {
  // Only flatten nested resource tables. Command arrays keep their indentation.
  const body = TOML.stringify(service).replace(
    /^(port = \d+)_(\d+)$/gm,
    '$1$2',
  );
  const limits = TOML.stringify({ resources }).replace(/^ {2}/gm, '');
  return `${body.trimEnd()}\n\n${limits.trimEnd()}`;
}
