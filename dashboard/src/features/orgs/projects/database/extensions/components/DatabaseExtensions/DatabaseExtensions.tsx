import { Search } from 'lucide-react';
import { useRouter } from 'next/router';
import { useRef, useState } from 'react';
import { Input } from '@/components/ui/v3/input';
import { Spinner } from '@/components/ui/v3/spinner';
import { TextLink } from '@/components/ui/v3/text-link';
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/v3/toggle-group';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import type { ExtensionAction } from '@/features/orgs/projects/database/extensions/components/ExtensionActionControl';
import { ExtensionsGrid } from '@/features/orgs/projects/database/extensions/components/ExtensionsGrid';
import { ExtensionsTable } from '@/features/orgs/projects/database/extensions/components/ExtensionsTable';
import { InstallExtensionDialog } from '@/features/orgs/projects/database/extensions/components/InstallExtensionDialog';
import { MissingPreloadAlert } from '@/features/orgs/projects/database/extensions/components/MissingPreloadAlert';
import { PreloadExtensionDialog } from '@/features/orgs/projects/database/extensions/components/PreloadExtensionDialog';
import { UninstallExtensionDialog } from '@/features/orgs/projects/database/extensions/components/UninstallExtensionDialog';
import {
  EXTENSIONS_DOCS_URL,
  POPULAR_EXTENSIONS,
} from '@/features/orgs/projects/database/extensions/constants';
import type { PostgresExtension } from '@/features/orgs/projects/database/extensions/hooks/usePostgresExtensionsQuery';
import { usePostgresExtensionsQuery } from '@/features/orgs/projects/database/extensions/hooks/usePostgresExtensionsQuery';
import { usePreloadedLibrariesQuery } from '@/features/orgs/projects/database/extensions/hooks/usePreloadedLibrariesQuery';
import { getExtensionDisplayName } from '@/features/orgs/projects/database/extensions/utils/getExtensionDisplayName';
import { isExtensionPreloadMissing } from '@/features/orgs/projects/database/extensions/utils/isExtensionPreloadMissing';

type InstallFilter = 'all' | 'installed' | 'available';

const INSTALL_FILTERS: Array<{ value: InstallFilter; label: string }> = [
  { value: 'all', label: 'All' },
  { value: 'installed', label: 'Installed' },
  { value: 'available', label: 'Available' },
];

function matchesInstallFilter(
  extension: PostgresExtension,
  filter: InstallFilter,
): boolean {
  if (filter === 'all') {
    return true;
  }

  return (extension.installed_version !== null) === (filter === 'installed');
}

interface DialogState {
  action: ExtensionAction;
  extension: PostgresExtension;
  key: number;
  opener: HTMLElement | null;
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function DatabaseExtensions() {
  const {
    query: { dataSourceSlug },
  } = useRouter();
  const isPlatform = useIsPlatform();
  const [search, setSearch] = useState('');
  const [installFilter, setInstallFilter] = useState<InstallFilter>('all');
  const [dialog, setDialog] = useState<DialogState | null>(null);
  const [isDialogOpen, setIsDialogOpen] = useState(false);
  const allExtensionsHeadingRef = useRef<HTMLHeadingElement>(null);
  const dataSource = typeof dataSourceSlug === 'string' ? dataSourceSlug : '';
  const {
    data: extensions = [],
    error,
    isLoading,
    isLoadingError,
  } = usePostgresExtensionsQuery(dataSource);
  const { data: preloadedLibraries } = usePreloadedLibrariesQuery(dataSource);

  if (isLoading) {
    return (
      <div className="flex h-full items-center justify-center">
        <Spinner />
      </div>
    );
  }

  if (isLoadingError) {
    throw error;
  }

  const normalizedSearch = search.trim().toLowerCase();
  const searchedExtensions = extensions.filter((extension) =>
    [extension.name, extension.comment, getExtensionDisplayName(extension.name)]
      .join(' ')
      .toLowerCase()
      .includes(normalizedSearch),
  );
  const filteredExtensions = searchedExtensions.filter((extension) =>
    matchesInstallFilter(extension, installFilter),
  );
  const popularExtensions = POPULAR_EXTENSIONS.flatMap((name) =>
    extensions.filter((extension) => extension.name === name),
  );
  const missingPreloadExtensions = extensions.filter((extension) =>
    isExtensionPreloadMissing(extension, preloadedLibraries),
  );

  function openDialog(action: ExtensionAction, extension: PostgresExtension) {
    const opener =
      document.activeElement instanceof HTMLElement
        ? document.activeElement
        : null;

    setDialog((current) => ({
      action,
      extension,
      key: (current?.key ?? 0) + 1,
      opener,
    }));
    setIsDialogOpen(true);
  }

  function restoreFocus(event: Event) {
    event.preventDefault();
    const opener = dialog?.opener;

    (opener?.isConnected ? opener : allExtensionsHeadingRef.current)?.focus();
  }

  const dialogProps = {
    dataSource,
    open: isDialogOpen,
    onOpenChange: setIsDialogOpen,
    onCloseAutoFocus: restoreFocus,
  };

  return (
    <div className="mx-auto flex w-full max-w-7xl flex-col gap-8 p-6 md:p-10">
      <header className="space-y-2">
        <h1 className="font-semibold text-2xl">Database extensions</h1>
        <p className="text-muted-foreground">
          Install and manage the PostgreSQL extensions available to this
          database.{' '}
          <TextLink href={EXTENSIONS_DOCS_URL} external>
            Learn more
          </TextLink>
        </p>
        {!isPlatform && (
          <p className="text-muted-foreground text-sm">
            Installing or uninstalling an extension creates a migration in your
            project.
          </p>
        )}
      </header>

      {missingPreloadExtensions.length > 0 && (
        <MissingPreloadAlert extensions={missingPreloadExtensions} />
      )}

      {popularExtensions.length > 0 && (
        <section aria-label="Popular extensions" className="space-y-3">
          <h2 className="font-semibold text-lg">Popular extensions</h2>
          <ExtensionsGrid
            extensions={popularExtensions}
            preloadedLibraries={preloadedLibraries}
            onAction={openDialog}
          />
        </section>
      )}

      <section aria-label="All extensions" className="space-y-3">
        <h2
          ref={allExtensionsHeadingRef}
          tabIndex={-1}
          className="font-semibold text-lg outline-none"
        >
          All extensions
        </h2>

        <div className="flex flex-wrap items-center gap-3">
          <div className="relative w-full max-w-md">
            <Search className="pointer-events-none absolute top-1/2 left-3 z-10 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
            <Input
              aria-label="Search extensions"
              placeholder="Search extensions..."
              value={search}
              onChange={(event) => setSearch(event.target.value)}
              className="pl-8"
            />
          </div>
          <ToggleGroup
            type="single"
            aria-label="Filter extensions"
            value={installFilter}
            onValueChange={(value) => {
              if (value) {
                setInstallFilter(value as InstallFilter);
              }
            }}
          >
            {INSTALL_FILTERS.map(({ value, label }) => (
              <ToggleGroupItem key={value} value={value}>
                {label}
                <span className="text-muted-foreground tabular-nums">
                  {
                    searchedExtensions.filter((extension) =>
                      matchesInstallFilter(extension, value),
                    ).length
                  }
                </span>
              </ToggleGroupItem>
            ))}
          </ToggleGroup>
        </div>

        {filteredExtensions.length > 0 ? (
          <ExtensionsTable
            extensions={filteredExtensions}
            preloadedLibraries={preloadedLibraries}
            onAction={openDialog}
          />
        ) : (
          <div className="py-10 text-center">
            <p className="font-medium">No matching extensions</p>
            <p className="text-muted-foreground text-sm">
              Try a different search term or filter.
            </p>
          </div>
        )}
      </section>

      {dialog?.action === 'install' && (
        <InstallExtensionDialog
          key={dialog.key}
          extension={dialog.extension}
          catalog={extensions}
          {...dialogProps}
        />
      )}
      {dialog?.action === 'preload' && (
        <PreloadExtensionDialog
          key={dialog.key}
          extension={dialog.extension}
          {...dialogProps}
        />
      )}
      {dialog?.action === 'uninstall' && (
        <UninstallExtensionDialog
          key={dialog.key}
          extension={dialog.extension}
          {...dialogProps}
        />
      )}
    </div>
  );
}
