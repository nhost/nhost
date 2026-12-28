import { useRouter } from 'next/router';
import type { PropsWithChildren, ReactNode } from 'react';
import { InlineCode } from '@/components/ui/v3/inline-code';
import { TextLink } from '@/components/ui/v3/text-link';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import { useProject } from '@/features/orgs/projects/hooks/useProject';

interface DeploymentStepsProps {
  filename: string;
}

function Steps({ children }: PropsWithChildren) {
  return (
    <ol className="grid gap-6 border-t pt-6 lg:grid-cols-3 lg:pr-24 xl:pr-16 min-[1400px]:pr-0">
      {children}
    </ol>
  );
}

interface StepProps {
  number: number;
  title: string;
  children: ReactNode;
}

function Step({ number, title, children }: StepProps) {
  return (
    <li className="flex items-start gap-3">
      <span className="flex size-6 shrink-0 items-center justify-center rounded-full border bg-muted font-medium text-xs">
        {number}
      </span>
      <div className="min-w-0 space-y-1">
        <h2 className="font-semibold text-sm+ leading-6">{title}</h2>
        <div className="text-muted-foreground text-sm leading-5">
          {children}
        </div>
      </div>
    </li>
  );
}

function DeployInstructions() {
  const { project } = useProject();
  const { query } = useRouter();
  const settings = `/orgs/${query.orgSlug}/projects/${query.appSubdomain}/deployments/settings`;

  if (!project?.githubRepository) {
    return (
      <>
        <TextLink href={settings}>Connect a GitHub repository</TextLink>, then
        push your code to the deployment branch.
      </>
    );
  }

  if (!project.automaticDeploys) {
    return (
      <>
        Deploy with the Nhost CLI or{' '}
        <TextLink href={settings}>enable automatic deploys</TextLink> for this
        repository.
      </>
    );
  }

  return (
    <>
      Push to{' '}
      <InlineCode className="whitespace-normal break-all">
        {project.repositoryProductionBranch || 'the deployment branch'}
      </InlineCode>{' '}
      in{' '}
      <span className="break-all font-medium">
        {project.githubRepository.fullName}
      </span>{' '}
      to deploy automatically.
    </>
  );
}

export default function DeploymentSteps({ filename }: DeploymentStepsProps) {
  const isPlatform = useIsPlatform();

  return (
    <Steps>
      <Step number={1} title="Create the file">
        Save the code as{' '}
        <InlineCode className="text-xs">functions/{filename}</InlineCode>.
        {filename.endsWith('.ts') && (
          <>
            {' '}
            Install <InlineCode className="text-xs">@types/express</InlineCode>{' '}
            for editor support.
          </>
        )}
      </Step>
      <Step number={2} title="Test locally">
        Run <InlineCode className="text-xs">nhost up</InlineCode> with the{' '}
        <TextLink
          href="https://docs.nhost.io/products/functions/local-development"
          target="_blank"
          rel="noopener noreferrer"
        >
          Nhost CLI
        </TextLink>
        . Try the cURL command in another terminal.
      </Step>
      {isPlatform ? (
        <Step number={3} title="Deploy to Nhost">
          <DeployInstructions />
        </Step>
      ) : (
        <Step number={3} title="Inspect your function">
          Refresh this page and select your function to send requests and view
          logs.
        </Step>
      )}
    </Steps>
  );
}
