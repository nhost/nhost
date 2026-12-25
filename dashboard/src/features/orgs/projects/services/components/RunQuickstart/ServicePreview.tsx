import { StreamLanguage } from '@codemirror/language';
import { toml } from '@codemirror/legacy-modes/mode/toml';
import { SiDocker } from '@icons-pack/react-simple-icons';
import {
  ArrowRight,
  Box,
  Clock,
  Cpu,
  FileCode,
  Globe,
  HardDrive,
  Lock,
  Terminal,
} from 'lucide-react';
import { useState } from 'react';
import { CopyToClipboardButton } from '@/components/presentational/CopyToClipboardButton';
import { Button } from '@/components/ui/v3/button';
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/v3/toggle-group';
import {
  ExampleCode,
  ExampleHeader,
} from '@/features/orgs/projects/common/components/Quickstart';
import type { ServiceFormInitialData } from '@/features/orgs/projects/services/components/ServiceForm/ServiceFormTypes';
import { getServiceFormInitialData } from '@/features/orgs/projects/services/utils/getServiceFormInitialData';
import { RESOURCE_VCPU_MULTIPLIER } from '@/utils/constants/common';
import {
  formatServiceToml,
  getServiceConfig,
  type ServiceTemplate,
} from './templates';

const TOMLLanguage = StreamLanguage.define(toml);

interface ServicePreviewProps {
  onCreate?: (values: ServiceFormInitialData) => void;
  template: ServiceTemplate;
}

function ServiceDiagram({ port, runtime, schedule }: ServiceTemplate) {
  const Icon = !port ? Clock : port.publish ? Globe : Lock;
  const source = !port ? 'Worker' : port.publish ? 'Public' : 'Private';
  return (
    <div className="relative flex items-center justify-center gap-1 py-6 sm:py-8 sm:gap-3 sm:[@media(max-height:50rem)]:py-5">
      <div
        aria-hidden
        className="absolute inset-0 bg-[radial-gradient(hsl(var(--primary)/0.28)_1px,transparent_1px)] [background-size:12px_12px] [mask-image:radial-gradient(ellipse,black_30%,transparent_75%)]"
      />
      <div className="relative flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded-lg border bg-background px-2 py-2 font-medium text-xs shadow-sm sm:px-4 sm:text-sm">
        <Icon
          aria-hidden
          className="hidden size-4 shrink-0 text-primary min-[375px]:block sm:size-5"
        />
        <span>
          {source}
          {port && (
            <span className="hidden sm:inline">
              {port.publish ? ' URL' : ' network'}
            </span>
          )}
        </span>
      </div>
      <div className="relative flex h-10 w-36 min-w-[4.5rem] items-center">
        <span className="absolute inset-x-0 bottom-6 whitespace-nowrap text-center font-mono text-2xs text-muted-foreground sm:text-xs">
          {port
            ? `${port.type.toUpperCase()} :${port.port}`
            : (schedule ?? 'No ports')}
        </span>
        <div className="w-full border-primary/60 border-t border-dashed" />
        <ArrowRight
          aria-hidden
          className="-ml-2 size-4 shrink-0 text-primary"
        />
      </div>
      <div className="btn-emboss btn-emboss-primary relative flex shrink-0 items-center gap-1.5 rounded-lg px-2 py-2 font-semibold text-xs sm:px-4 sm:text-sm">
        <SiDocker
          className="hidden size-5 shrink-0 min-[375px]:block sm:size-6"
          aria-hidden
        />
        {runtime}
      </div>
    </div>
  );
}

interface ServiceSummaryProps {
  template: ServiceTemplate;
  resources: ReturnType<typeof getServiceConfig>['resources'];
}

function ServiceSummary({
  template,
  resources: { compute, replicas, storage },
}: ServiceSummaryProps) {
  return (
    <div className="flex-1 px-4 pb-4 sm:px-5">
      <ServiceDiagram {...template} />
      <dl className="divide-y border-t text-sm-">
        <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 py-3">
          <dt className="flex items-center gap-2 text-muted-foreground">
            <Box aria-hidden className="size-4" />
            Docker image
          </dt>
          <dd className="font-mono text-xs [overflow-wrap:anywhere] sm:text-sm-">
            {template.image}
          </dd>
        </div>
        {storage?.map(({ name, capacity, path }) => (
          <div
            key={name}
            className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 py-3"
          >
            <dt className="flex items-center gap-2 text-muted-foreground">
              <HardDrive aria-hidden className="size-4" />
              Persistent storage
            </dt>
            <dd>
              {capacity} GiB SSD at <code>{path}</code>
            </dd>
          </div>
        ))}
        <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 pt-3">
          <dt className="flex items-center gap-2 text-muted-foreground">
            <Cpu aria-hidden className="size-4" />
            Resources
          </dt>
          <dd>
            {compute.cpu / RESOURCE_VCPU_MULTIPLIER} vCPU · {compute.memory} MiB
            RAM · {replicas} replica
          </dd>
        </div>
      </dl>
    </div>
  );
}

interface PreviewFooterProps {
  filename: string;
  onUseTemplate?: () => void;
}

function PreviewFooter({ filename, onUseTemplate }: PreviewFooterProps) {
  const command = `nhost up --run-service ${filename}`;
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 border-t bg-muted/40 px-4 py-4 sm:px-5">
      <div className="min-w-0 space-y-1">
        <p className="font-medium text-muted-foreground text-sm-">
          Run locally
        </p>
        <div className="flex items-center gap-2">
          <Terminal
            aria-hidden
            className="size-4 shrink-0 text-muted-foreground"
          />
          <code className="text-sm-">{command}</code>
          <CopyToClipboardButton
            title="local command"
            textToCopy={command}
            className="h-7 w-7 md:h-7 md:w-7 [&_svg]:size-3.5"
          />
        </div>
      </div>
      {onUseTemplate && (
        <Button onClick={onUseTemplate}>
          Use template <ArrowRight aria-hidden className="ml-2 size-4" />
        </Button>
      )}
    </div>
  );
}

export default function ServicePreview({
  template,
  onCreate,
}: ServicePreviewProps) {
  const [view, setView] = useState('Summary');
  const filename = `${template.slug}.toml`;
  const config = getServiceConfig(template);
  const code = formatServiceToml(config);
  return (
    <div className="flex min-w-0 flex-col overflow-hidden rounded-xl border shadow-sm">
      <ExampleHeader
        filename={filename}
        code={code}
        copyTitle="TOML"
        icon={
          <FileCode
            aria-hidden
            className="hidden size-4 text-primary min-[375px]:block"
          />
        }
      >
        <ToggleGroup
          type="single"
          aria-label="Template view"
          value={view}
          onValueChange={(value) => {
            if (value) {
              setView(value);
            }
          }}
          className="gap-0 rounded-md bg-foreground/5 p-0.5"
        >
          {['Summary', 'TOML'].map((option) => (
            <ToggleGroupItem
              key={option}
              value={option}
              aria-label={option}
              className="h-7 min-w-8 rounded px-1 xs:px-2 text-muted-foreground text-xs data-[state=on]:bg-background data-[state=on]:shadow-raised"
            >
              {option}
            </ToggleGroupItem>
          ))}
        </ToggleGroup>
      </ExampleHeader>
      {view === 'Summary' ? (
        <ServiceSummary template={template} resources={config.resources} />
      ) : (
        <div className="max-h-80 overflow-y-auto">
          <ExampleCode
            filename={filename}
            code={code}
            language={TOMLLanguage}
          />
        </div>
      )}
      <PreviewFooter
        filename={filename}
        onUseTemplate={
          onCreate && (() => onCreate(getServiceFormInitialData({ config })))
        }
      />
    </div>
  );
}
