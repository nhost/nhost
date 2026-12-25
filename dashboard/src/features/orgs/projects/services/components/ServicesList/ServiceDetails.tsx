import { SiDocker } from '@icons-pack/react-simple-icons';
import { formatDistanceToNowStrict, isValid } from 'date-fns';
import { Layers, Pause } from 'lucide-react';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/v3/tooltip';
import type { RunServiceConfig } from '@/features/orgs/projects/common/hooks/useRunServices';
import { ServiceTemplates } from '@/features/orgs/projects/services/components/RunQuickstart/templates';
import { cn } from '@/lib/utils';
import { RESOURCE_VCPU_MULTIPLIER } from '@/utils/constants/common';

interface ServiceIdentityProps {
  name: string;
  image?: string;
  onEdit: () => void;
  disabled: boolean;
}

function repository(image: string) {
  return image
    .replace(/^(?:docker\.io\/)?(?:library\/)?/, '')
    .split('@')[0]
    .replace(/:[^/]+$/, '');
}

export function ServiceIdentity({
  name,
  image,
  onEdit,
  disabled,
}: ServiceIdentityProps) {
  const repo = repository(image ?? '');
  const template = ServiceTemplates.find(
    (item) => repository(item.image) === repo,
  );
  const Icon = template?.icon ?? SiDocker;
  return (
    <button
      type="button"
      onClick={onEdit}
      disabled={disabled}
      aria-label={`Edit ${name}`}
      className="flex w-full min-w-0 items-center gap-3 rounded-sm text-left hover:text-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
    >
      <span className="flex size-8 shrink-0 items-center justify-center rounded-lg border bg-background shadow-sm">
        <Icon
          aria-hidden
          className={cn(
            'size-[18px]',
            template?.iconClassName ?? 'text-primary',
          )}
        />
      </span>
      <span className="min-w-0">
        <span
          className="block truncate font-semibold text-sm leading-5"
          title={name}
        >
          {name}
        </span>
        {image && (
          <span
            dir="rtl"
            className="block truncate text-left font-mono text-[11px] text-muted-foreground leading-4 min-[1400px]:text-xs"
            title={image}
          >
            <bdi dir="ltr">{image}</bdi>
          </span>
        )}
      </span>
    </button>
  );
}

interface ResourcesProps {
  resources?: RunServiceConfig['resources'];
}

export function Compute({ resources }: ResourcesProps) {
  const cpu = resources?.compute?.cpu;
  const memory = resources?.compute?.memory;
  if (cpu == null || memory == null) {
    return <span className="text-muted-foreground">—</span>;
  }
  return (
    <span className="whitespace-nowrap tabular-nums">
      {cpu / RESOURCE_VCPU_MULTIPLIER} vCPU
      <span className="px-1.5 text-muted-foreground">·</span>
      {memory % 1024 === 0 ? `${memory / 1024} GiB` : `${memory} MiB`}
    </span>
  );
}

export function Storage({ resources }: ResourcesProps) {
  const disks = resources?.storage;
  if (!disks?.length) {
    return (
      <span className="hidden text-muted-foreground min-[1400px]:inline">
        —
      </span>
    );
  }
  const total = disks.reduce((sum, disk) => sum + Number(disk.capacity), 0);
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <span className="whitespace-nowrap tabular-nums">
          {total} GiB<span className="min-[1400px]:hidden"> SSD</span>
        </span>
      </TooltipTrigger>
      <TooltipContent>
        {disks.map(({ name, path, capacity }) => (
          <div key={name}>
            {path} · {capacity} GiB
          </div>
        ))}
      </TooltipContent>
    </Tooltip>
  );
}

export function Replicas({ resources }: ResourcesProps) {
  const count = resources?.replicas;
  const max = resources?.autoscaler?.maxReplicas;
  if (count == null) {
    return <span className="text-muted-foreground">—</span>;
  }
  if (count === 0) {
    return (
      <span className="inline-flex items-center gap-1 rounded-full border bg-muted/50 px-2 py-0.5 font-medium text-muted-foreground text-xs">
        <Pause aria-hidden className="size-3" />
        Paused
      </span>
    );
  }
  return (
    <span className="inline-flex items-center gap-1.5 whitespace-nowrap tabular-nums">
      <Layers aria-hidden className="size-3.5 text-muted-foreground" />
      {max ? `${count}–${max}` : count}
      <span className="sr-only">
        {max ? 'autoscaled replicas' : 'replicas'}
      </span>
    </span>
  );
}

interface UpdatedProps {
  updatedAt?: string;
}

export function Updated({ updatedAt }: UpdatedProps) {
  if (!updatedAt || !isValid(new Date(updatedAt))) {
    return <span className="text-muted-foreground">—</span>;
  }
  const date = new Date(updatedAt);
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <time dateTime={updatedAt} className="text-muted-foreground">
          {formatDistanceToNowStrict(date, { addSuffix: true })}
        </time>
      </TooltipTrigger>
      <TooltipContent>{date.toLocaleString()}</TooltipContent>
    </Tooltip>
  );
}
