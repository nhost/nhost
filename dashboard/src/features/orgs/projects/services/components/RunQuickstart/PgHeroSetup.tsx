import { TextLink } from '@/components/ui/v3/text-link';
import { useProjectPath } from '@/features/orgs/projects/services/hooks/useProjectPath';
import {
  SecretRow,
  SecretsLocation,
  SetupStep,
  SetupSteps,
  type TemplateSetupProps,
} from './TemplateSetup';

export default function PgHeroSetup({ canDeploy }: TemplateSetupProps) {
  const { subdomain, projectPath } = useProjectPath();
  const dbName = canDeploy ? subdomain : 'local';

  return (
    <SetupSteps
      service="PgHero"
      localNote={
        canDeploy && (
          <>
            For local testing, set both secrets in <code>.secrets</code> and use{' '}
            <code>local</code> as the database name.
          </>
        )
      }
    >
      <SetupStep number={1}>
        Preload and enable{' '}
        <TextLink
          href={
            canDeploy
              ? `${projectPath}/database/extensions/default`
              : 'https://docs.nhost.io/products/database/extensions#pg_stat_statements'
          }
          target="_blank"
          rel="noopener noreferrer"
        >
          pg_stat_statements
        </TextLink>
        .
      </SetupStep>
      <SetupStep number={2}>
        Add these two secrets in <SecretsLocation canDeploy={canDeploy} />.
        <dl className="mt-3.5 space-y-4 text-sm- leading-5">
          <SecretRow
            name="PGHERO_DATABASE_URL"
            example={{
              title: 'example database URL',
              value: `postgres://pghero:<password>@postgres-service:5432/${dbName}?sslmode=disable`,
            }}
          >
            Postgres URL for a{' '}
            <TextLink
              href="https://github.com/ankane/pghero/blob/master/guides/Permissions.md"
              target="_blank"
              rel="noopener noreferrer"
            >
              dedicated monitoring role
            </TextLink>
            .
          </SecretRow>
          <SecretRow name="PGHERO_PASSWORD">
            A unique password for the public dashboard’s <code>pghero</code>{' '}
            login.
          </SecretRow>
        </dl>
      </SetupStep>
    </SetupSteps>
  );
}
