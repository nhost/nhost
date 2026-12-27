import { Globe, Lock } from 'lucide-react';
import { TextLink } from '@/components/ui/v3/text-link';
import {
  SecretRow,
  SecretsLocation,
  SetupExample,
  SetupStep,
  SetupSteps,
  type TemplateSetupProps,
} from './TemplateSetup';

export function ValkeySetup({ canDeploy }: TemplateSetupProps) {
  return (
    <SetupSteps
      service="Valkey"
      localNote={
        canDeploy && (
          <>
            For local testing, add <code>VALKEY_PASSWORD</code> to{' '}
            <code>.secrets</code>.
          </>
        )
      }
    >
      <SetupStep number={1}>
        Add <code>VALKEY_PASSWORD</code> in{' '}
        <SecretsLocation canDeploy={canDeploy} />.
        <p className="mt-1 text-muted-foreground text-sm- leading-5">
          Use a long, random password for the default Valkey user.
        </p>
      </SetupStep>
      <SetupStep number={2}>
        Connect from another service in this project using the same password.
        <SetupExample
          title="example Valkey URL"
          value="valkey://default:<password>@run-valkey:6379"
        />
      </SetupStep>
    </SetupSteps>
  );
}

export function MeilisearchSetup({ canDeploy }: TemplateSetupProps) {
  return (
    <SetupSteps service="Meilisearch">
      <SetupStep number={1}>
        Add <code>MEILI_MASTER_KEY</code> in{' '}
        <SecretsLocation canDeploy={canDeploy} />
        {canDeploy && (
          <>
            {' '}
            or in <code>.secrets</code> for local testing
          </>
        )}
        .
        <p className="mt-1 text-muted-foreground text-sm- leading-5">
          Use at least 16 random bytes. Keep master and admin keys on the
          server.
        </p>
      </SetupStep>
      <SetupStep number={2}>
        Choose how your app connects.
        <dl className="mt-3 grid gap-4 text-sm- leading-5 sm:grid-cols-2 sm:gap-5">
          <div className="min-w-0">
            <dt className="flex items-center gap-1.5 font-medium">
              <Lock aria-hidden className="size-4 text-primary" />
              Private by default
            </dt>
            <dd className="mt-1.5 text-muted-foreground">
              Use a search key to query this URL from a Run service or through
              GraphQL with a{' '}
              <TextLink
                className="whitespace-nowrap"
                href="https://docs.nhost.io/products/graphql/actions"
                target="_blank"
                rel="noopener noreferrer"
              >
                Hasura Action
              </TextLink>
              .
              <SetupExample
                title="Meilisearch URL"
                value="http://run-meilisearch:7700"
              />
            </dd>
          </div>
          <div className="min-w-0 border-t pt-4 sm:border-t-0 sm:border-l sm:pt-0 sm:pl-5">
            <dt className="flex items-center gap-1.5 font-medium">
              <Globe aria-hidden className="size-4 text-primary" />
              Directly from the browser
            </dt>
            <dd className="mt-1.5 text-muted-foreground">
              {canDeploy ? (
                <>
                  Enable <strong>Publish</strong> on port <code>7700</code>. Use
                  the public HTTPS URL
                </>
              ) : (
                <>
                  Set <code>publish = true</code> in{' '}
                  <code>meilisearch.toml</code> and use{' '}
                  <code>http://localhost:7700</code>
                </>
              )}{' '}
              with a{' '}
              <TextLink
                href="https://www.meilisearch.com/docs/resources/self_hosting/security/master_api_keys"
                target="_blank"
                rel="noopener noreferrer"
              >
                search-only key
              </TextLink>{' '}
              restricted to an index containing only public data.
            </dd>
          </div>
        </dl>
      </SetupStep>
    </SetupSteps>
  );
}

export function MetabaseSetup({ canDeploy }: TemplateSetupProps) {
  return (
    <SetupSteps service="Metabase">
      <SetupStep number={1}>
        Create a dedicated{' '}
        <TextLink
          href="https://www.metabase.com/docs/latest/installation-and-operation/configuring-application-database"
          target="_blank"
          rel="noopener noreferrer"
        >
          Postgres database
        </TextLink>{' '}
        for Metabase users and dashboards.
      </SetupStep>
      <SetupStep number={2}>
        Add these two secrets in <SecretsLocation canDeploy={canDeploy} />.
        <dl className="mt-3.5 space-y-4 text-sm- leading-5">
          <SecretRow
            name="MB_DB_CONNECTION_URI"
            example={{
              title: 'example JDBC URL',
              value:
                'jdbc:postgresql://<host>:5432/metabase?user=<user>&password=<password>',
            }}
          >
            JDBC URL with URL-encoded credentials.
          </SecretRow>
          <SecretRow name="MB_ENCRYPTION_SECRET_KEY">
            Generate once with <code>openssl rand -base64 32</code>.
          </SecretRow>
        </dl>
      </SetupStep>
      <SetupStep number={3}>
        Create the first admin locally before publishing.
        <p className="mt-1 text-muted-foreground text-sm- leading-5">
          {canDeploy && (
            <>
              Use the same secrets in <code>.secrets</code>.{' '}
            </>
          )}
          On a trusted network, set <code>publish = true</code> in your local
          copy of <code>metabase.toml</code>. Run the command below and open{' '}
          <code>localhost:3000</code>.
          {canDeploy && (
            <>
              {' '}
              Once setup is complete, enable <strong>Publish</strong> in the
              service form.
            </>
          )}
        </p>
      </SetupStep>
    </SetupSteps>
  );
}
