import { ArrowRight, ChevronDown, Lock, Search } from 'lucide-react';
import { useRef, useState } from 'react';
import { badgeVariants } from '@/components/ui/v3/badge';
import { Button } from '@/components/ui/v3/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/v3/dialog';
import { Input } from '@/components/ui/v3/input';
import { TextLink } from '@/components/ui/v3/text-link';
import { isPublishablePortType } from '@/features/orgs/projects/services/components/ServiceForm/components/PortsFormSection/PortsFormSectionTypes';
import type { ServiceFormInitialData } from '@/features/orgs/projects/services/components/ServiceForm/ServiceFormTypes';
import { useTemplateDialog } from '@/features/orgs/projects/services/hooks/useTemplateDialog';
import { cn } from '@/lib/utils';
import ServicePreview from './ServicePreview';
import type { ServiceTemplate } from './templates';

const BATCH_SIZE = 8;

interface TemplateGalleryProps {
  inDialog?: boolean;
  templates: ServiceTemplate[];
  onCreate?: (initialData: ServiceFormInitialData) => void;
}

interface TemplateCardProps extends Pick<TemplateGalleryProps, 'onCreate'> {
  template: ServiceTemplate;
}

function TemplateCard({ template, onCreate }: TemplateCardProps) {
  const { open, setOpen, handleCloseAutoFocus, selectTemplate } =
    useTemplateDialog(onCreate);
  const titleRef = useRef<HTMLHeadingElement>(null);
  const Icon = template.icon;
  const Setup = template.setup;
  const privateOnly = !isPublishablePortType(template.port.type);

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <button
          type="button"
          className="group flex flex-col gap-3 rounded-xl border bg-background p-4 text-left shadow-sm lg:p-5 transition-colors hover:border-primary/60 hover:bg-primary/[0.025] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          <span className="flex w-full items-center justify-between gap-2">
            <Icon
              aria-hidden
              className={cn('size-6', template.iconClassName)}
            />
            {privateOnly && (
              <span
                className={cn(
                  badgeVariants({ variant: 'outline' }),
                  'mr-auto gap-1 whitespace-nowrap bg-muted/50 px-2 font-medium text-muted-foreground',
                )}
              >
                <Lock aria-hidden className="size-3" />
                Private only
              </span>
            )}
            <ArrowRight
              aria-hidden
              className="size-4 text-muted-foreground group-hover:text-primary"
            />
          </span>
          <span className="space-y-1">
            <span className="block font-semibold text-sm+">
              {template.name}
            </span>
            <span className="block text-muted-foreground text-sm leading-5">
              {template.description}
            </span>
          </span>
        </button>
      </DialogTrigger>
      <DialogContent
        className="max-w-2xl p-4 sm:max-w-[45rem] sm:p-6"
        onOpenAutoFocus={(event) => {
          event.preventDefault();
          titleRef.current?.focus();
        }}
        onCloseAutoFocus={handleCloseAutoFocus}
      >
        <DialogTitle
          ref={titleRef}
          tabIndex={-1}
          className="pr-6 leading-6 outline-none"
        >
          {template.name}
        </DialogTitle>
        <DialogDescription className="-mt-2">
          {template.description}
          {privateOnly &&
            ' Only services on this project’s private network can connect.'}
          {!onCreate && (
            <>
              {' '}
              Download <code>{template.slug}.toml</code> to your project root
              and run the command below with the{' '}
              <TextLink
                href="https://docs.nhost.io/products/run/local-development"
                external
              >
                Nhost CLI
              </TextLink>
              .
            </>
          )}
        </DialogDescription>
        <Setup canDeploy={Boolean(onCreate)} />
        <ServicePreview template={template} onCreate={selectTemplate} />
        <p className="text-muted-foreground text-sm">{template.verify}</p>
      </DialogContent>
    </Dialog>
  );
}

function searchTemplates(templates: ServiceTemplate[], query: string) {
  const search = query.trim().toLowerCase();
  return templates.filter(({ slug, name, description, image }) =>
    [slug, name, description, image].some((text) =>
      text.toLowerCase().includes(search),
    ),
  );
}

export default function TemplateGallery({
  inDialog,
  templates,
  onCreate,
}: TemplateGalleryProps) {
  const Heading = inDialog ? DialogTitle : 'h2';
  const [query, setQuery] = useState('');
  const [limit, setLimit] = useState(BATCH_SIZE);
  const searchInput = useRef<HTMLInputElement>(null);
  const matches = searchTemplates(templates, query);

  return (
    <section
      aria-label="Run templates"
      className={cn('space-y-4', !inDialog && 'border-t pt-6')}
    >
      <div className="flex flex-wrap items-center justify-between gap-3">
        <Heading className="font-semibold text-lg tracking-tight">
          Service templates
        </Heading>
        {templates.length > BATCH_SIZE && (
          <Input
            ref={searchInput}
            type="search"
            aria-label="Search templates"
            placeholder="Search templates"
            prefix={<Search className="size-4" aria-hidden />}
            wrapperClassName={cn('w-full sm:w-56', inDialog && 'sm:mr-9')}
            className="pl-9"
            value={query}
            onChange={(event) => {
              setQuery(event.target.value);
              setLimit(BATCH_SIZE);
            }}
          />
        )}
      </div>
      <div className="grid gap-3 sm:grid-cols-2 min-[1140px]:grid-cols-4 xl:gap-4">
        {matches.slice(0, limit).map((template) => (
          <TemplateCard
            key={template.slug}
            template={template}
            onCreate={onCreate}
          />
        ))}
      </div>
      {!matches.length && (
        <div className="flex flex-wrap items-center justify-center gap-3 py-6 text-muted-foreground text-sm">
          <span role="status">No templates found.</span>
          <Button
            variant="link"
            size="inline"
            onClick={() => {
              setQuery('');
              searchInput.current?.focus();
            }}
          >
            Clear search
          </Button>
        </div>
      )}
      {matches.length > limit && (
        <Button
          className="mx-auto flex"
          variant="outline"
          onClick={() => setLimit(limit + BATCH_SIZE)}
        >
          Show more templates{' '}
          <ChevronDown aria-hidden className="ml-1.5 size-4" />
        </Button>
      )}
    </section>
  );
}
