import { ArrowRight, ChevronDown, Lock, Search } from 'lucide-react';
import { type Ref, useRef, useState } from 'react';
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
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/v3/toggle-group';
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
  const privateOnly =
    template.port && !isPublishablePortType(template.port.type);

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
        className={cn('max-w-2xl p-4 sm:p-6', Setup && 'sm:max-w-[45rem]')}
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
        {Setup && <Setup canDeploy={Boolean(onCreate)} />}
        <ServicePreview template={template} onCreate={selectTemplate} />
        <p className="text-muted-foreground text-sm">{template.verify}</p>
      </DialogContent>
    </Dialog>
  );
}

interface CategoriesProps {
  templates: ServiceTemplate[];
  results: ServiceTemplate[];
  selected: string;
  onSelect: (name: string) => void;
}

function Categories({
  templates,
  results,
  selected,
  onSelect,
}: CategoriesProps) {
  const categories = Array.from(
    new Set(templates.map(({ category }) => category)),
  );
  if (categories.length < 2) {
    return null;
  }

  return (
    <ToggleGroup
      type="single"
      aria-label="Template category"
      value={selected}
      onValueChange={(value) => {
        if (value) {
          onSelect(value);
        }
      }}
      className="flex-wrap justify-start gap-1 sm:gap-1.5"
    >
      {['All', ...categories].map((name) => {
        const count =
          name === 'All'
            ? results.length
            : results.filter((template) => template.category === name).length;
        return (
          <ToggleGroupItem
            key={name}
            value={name}
            aria-label={name}
            className="h-8 gap-1 rounded-full border border-transparent px-1.5 text-muted-foreground text-xs sm:gap-1.5 sm:px-2.5 sm:text-sm- data-[state=on]:border-primary/20 data-[state=on]:bg-primary/[0.06] data-[state=on]:text-primary"
          >
            {name}
            <span className="text-xs tabular-nums opacity-75">{count}</span>
          </ToggleGroupItem>
        );
      })}
    </ToggleGroup>
  );
}

interface GalleryHeaderProps {
  inDialog?: boolean;
  ref: Ref<HTMLInputElement>;
  query: string;
  onQueryChange: (value: string) => void;
}

function GalleryHeader({
  ref,
  query,
  onQueryChange,
  inDialog,
}: GalleryHeaderProps) {
  const Heading = inDialog ? DialogTitle : 'h2';
  return (
    <div className="flex flex-wrap items-center justify-between gap-3">
      <Heading className="font-semibold text-lg tracking-tight">
        Service templates
      </Heading>
      <Input
        ref={ref}
        type="search"
        aria-label="Search templates"
        placeholder="Search templates"
        prefix={<Search className="size-4" aria-hidden />}
        wrapperClassName={cn('w-full sm:w-56', inDialog && 'sm:mr-9')}
        className="pl-9"
        value={query}
        onChange={(event) => onQueryChange(event.target.value)}
      />
    </div>
  );
}

function searchTemplates(templates: ServiceTemplate[], query: string) {
  const search = query.trim().toLowerCase();
  return templates.filter(
    ({ slug, name, description, runtime, image, category }) =>
      [slug, name, description, runtime, image, category].some((text) =>
        text.toLowerCase().includes(search),
      ),
  );
}

export default function TemplateGallery({
  inDialog,
  templates,
  onCreate,
}: TemplateGalleryProps) {
  const [selected, setSelected] = useState('All');
  const [query, setQuery] = useState('');
  const [limit, setLimit] = useState(BATCH_SIZE);
  const searchInput = useRef<HTMLInputElement>(null);
  const results = searchTemplates(templates, query);
  const matches =
    selected === 'All'
      ? results
      : results.filter((template) => template.category === selected);
  return (
    <section
      aria-label="Run templates"
      className={cn('space-y-4', !inDialog && 'border-t pt-6')}
    >
      <GalleryHeader
        inDialog={inDialog}
        ref={searchInput}
        query={query}
        onQueryChange={(value) => {
          setQuery(value);
          setLimit(BATCH_SIZE);
        }}
      />
      <Categories
        templates={templates}
        results={results}
        selected={selected}
        onSelect={(value) => {
          setSelected(value);
          setLimit(BATCH_SIZE);
        }}
      />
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
