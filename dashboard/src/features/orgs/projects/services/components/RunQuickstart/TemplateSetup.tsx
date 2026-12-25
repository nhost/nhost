import { Terminal } from 'lucide-react';
import type { ReactNode } from 'react';
import { CopyToClipboardButton } from '@/components/presentational/CopyToClipboardButton';
import { TextLink } from '@/components/ui/v3/text-link';
import { useProjectPath } from '@/features/orgs/projects/services/hooks/useProjectPath';

export interface TemplateSetupProps {
  canDeploy: boolean;
}

interface SetupStepsProps {
  service: string;
  children: ReactNode;
  localNote?: ReactNode;
}

export function SetupSteps({ service, children, localNote }: SetupStepsProps) {
  return (
    <section className="min-w-0 space-y-4 rounded-xl border bg-muted/40 p-4 text-sm sm:px-5">
      <h3 className="font-semibold text-sm+">Before you start</h3>
      <ol aria-label={`${service} setup`} className="space-y-4">
        {children}
      </ol>
      {localNote && (
        <p className="flex items-start gap-2 border-t pt-4 text-muted-foreground text-sm- leading-5">
          <Terminal aria-hidden className="mt-0.5 size-4 shrink-0" />
          <span>{localNote}</span>
        </p>
      )}
    </section>
  );
}

interface SetupStepProps {
  number: number;
  children: ReactNode;
}

export function SetupStep({ number, children }: SetupStepProps) {
  return (
    <li className="flex items-start gap-2.5">
      <span
        aria-hidden
        className="flex size-6 shrink-0 items-center justify-center rounded-full border border-primary/15 bg-primary/[0.06] font-semibold text-primary text-xs"
      >
        {number}
      </span>
      <div className="min-w-0 flex-1 leading-6">{children}</div>
    </li>
  );
}

export function SecretsLocation({ canDeploy }: TemplateSetupProps) {
  const { projectPath } = useProjectPath();
  return canDeploy ? (
    <TextLink
      className="whitespace-nowrap"
      href={`${projectPath}/settings?tab=secrets`}
      target="_blank"
      rel="noopener noreferrer"
    >
      Settings → Secrets
    </TextLink>
  ) : (
    <>
      your project's{' '}
      <TextLink
        href="https://docs.nhost.io/platform/cloud/secrets"
        target="_blank"
        rel="noopener noreferrer"
      >
        .secrets
      </TextLink>{' '}
      file
    </>
  );
}

interface SetupExampleProps {
  title: string;
  value: string;
}

export function SetupExample({ title, value }: SetupExampleProps) {
  return (
    <div className="mt-2 flex items-center justify-between gap-2 rounded-md border bg-background py-1 pr-1 pl-3 text-muted-foreground">
      <code className="break-all text-xs leading-4 tracking-tight md:break-normal md:[overflow-wrap:anywhere]">
        {value}
      </code>
      <CopyToClipboardButton
        title={title}
        textToCopy={value}
        className="size-7 [&_svg]:size-3.5"
      />
    </div>
  );
}

interface SecretRowProps {
  name: string;
  children: ReactNode;
  example?: SetupExampleProps;
}

export function SecretRow({ name, children, example }: SecretRowProps) {
  return (
    <div className="grid gap-x-4 gap-y-1 md:grid-cols-[12rem_1fr]">
      <dt className="font-mono font-medium">{name}</dt>
      <dd className="text-muted-foreground">{children}</dd>
      {example && (
        <dd className="-mt-1 md:col-span-2">
          <SetupExample {...example} />
        </dd>
      )}
    </div>
  );
}
