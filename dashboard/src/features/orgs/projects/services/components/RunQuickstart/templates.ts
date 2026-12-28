import * as TOML from '@iarna/toml';
import { SiMeilisearch, SiPostgresql } from '@icons-pack/react-simple-icons';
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
  setup: ComponentType<TemplateSetupProps>;
  environment?: { name: string; value: string }[];
  storage?: { name: string; path: string; capacity: number }[];
  compute: { cpu: number; memory: number };
  slug: string;
  name: string;
  icon: ComponentType<{ className?: string }>;
  iconClassName: string;
  description: string;
  image: string;
  command?: string[];
  port: { port: number; type: PortTypes; publish: boolean };
  verify: string;
}

export const ServiceTemplates: ServiceTemplate[] = [
  {
    slug: 'pghero',
    name: 'PgHero',
    icon: SiPostgresql,
    iconClassName: 'text-[#336791] dark:text-sky-400',
    description: 'Find slow queries and missing indexes in Postgres.',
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
    slug: 'metabase',
    name: 'Metabase',
    icon: MetabaseLogo,
    iconClassName: 'object-contain',
    description: 'Build dashboards and explore your Postgres data.',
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
    slug: 'meilisearch',
    name: 'Meilisearch',
    icon: SiMeilisearch,
    iconClassName: 'text-[#E13987] dark:text-pink-400',
    description: 'Add instant search and autocomplete to your app.',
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
      'After deployment, add documents to your index. Meilisearch doesn’t automatically sync Postgres data or apply GraphQL permissions.',
  },
  {
    slug: 'valkey',
    name: 'Valkey',
    icon: ValkeyLogo,
    iconClassName: 'object-contain dark:brightness-0 dark:invert',
    description: 'Cache data, enforce rate limits and queue jobs.',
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
];

export function getServiceConfig({
  slug,
  image,
  port,
  command,
  environment,
  storage,
  compute,
}: ServiceTemplate) {
  return {
    name: slug,
    ...(command && { command }),
    image: { image },
    ...(environment && { environment }),
    ports: [port],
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
