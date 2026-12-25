import {
  ArrowUpRight,
  BookOpen,
  Globe,
  Network,
  Plus,
  Workflow,
} from 'lucide-react';
import type { ReactNode } from 'react';
import { Button } from '@/components/ui/v3/button';
import { Quickstart } from '@/features/orgs/projects/common/components/Quickstart';
import type { ServiceFormInitialData } from '@/features/orgs/projects/services/components/ServiceForm/ServiceFormTypes';
import RuntimeShowcase from './RuntimeShowcase';
import TemplateGallery from './TemplateGallery';
import { ServiceTemplates } from './templates';

interface RunQuickstartProps {
  banner?: ReactNode;
  onCreate?: (initialData?: ServiceFormInitialData) => void;
}

const UseCases = [
  {
    icon: Globe,
    title: 'Web apps and APIs',
    description:
      'Serve a Next.js app or a Python API over HTTPS on your own domain.',
  },
  {
    icon: Network,
    title: 'Private services',
    description:
      'Keep Valkey or a search engine on your project’s internal network.',
  },
  {
    icon: Workflow,
    title: 'Background workers',
    description:
      'Generate thumbnails, send emails, or process jobs from a queue.',
  },
];

function Introduction({ onCreate }: Pick<RunQuickstartProps, 'onCreate'>) {
  return (
    <header className="grid items-center gap-5 min-[900px]:grid-cols-[1.12fr_1fr] lg:gap-6">
      <div className="max-w-xl">
        <h1 className="font-semibold text-2xl tracking-tight sm:text-2.5xl">
          {onCreate ? 'Deploy your first service' : 'Explore Nhost Run'}
        </h1>
        <p className="mt-2 text-muted-foreground text-sm+ leading-6">
          Bring your own Docker image and run it alongside your Nhost database.
          Use any language, framework, or runtime.
          {!onCreate && ' Try the templates below locally with the Nhost CLI.'}
        </p>
        <div className="mt-5 flex flex-wrap items-center gap-5">
          {onCreate && (
            <Button onClick={() => onCreate()}>
              <Plus className="mr-2 size-4" aria-hidden />
              Add service
            </Button>
          )}
          <a
            href="https://docs.nhost.io/products/run"
            target="_blank"
            rel="noopener noreferrer"
            className="inline-flex items-center gap-2 rounded-sm font-medium text-muted-foreground text-sm hover:text-primary focus-visible:ring-2 focus-visible:ring-ring"
          >
            <BookOpen className="size-4" aria-hidden />
            Run docs
            <ArrowUpRight className="size-3.5" aria-hidden />
          </a>
        </div>
      </div>
      <RuntimeShowcase />
    </header>
  );
}

function ServiceTypes() {
  return (
    <ul className="grid gap-5 min-[900px]:grid-cols-3 lg:gap-8">
      {UseCases.map(({ icon: Icon, title, description }) => (
        <li key={title}>
          <div className="flex items-center gap-2">
            <Icon className="size-[18px] text-primary" aria-hidden />
            <h2 className="font-semibold text-sm+">{title}</h2>
          </div>
          <p className="mt-2 text-muted-foreground text-sm leading-[1.4rem]">
            {description}
          </p>
        </li>
      ))}
    </ul>
  );
}

export default function RunQuickstart({
  banner,
  onCreate,
}: RunQuickstartProps) {
  return (
    <Quickstart>
      {banner}
      <Introduction onCreate={onCreate} />
      <ServiceTypes />
      <TemplateGallery templates={ServiceTemplates} onCreate={onCreate} />
    </Quickstart>
  );
}
