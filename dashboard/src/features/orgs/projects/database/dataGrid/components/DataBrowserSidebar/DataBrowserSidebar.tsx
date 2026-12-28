import { Lock, Plus, Search } from 'lucide-react';
import { useRouter } from 'next/router';
import { useContext, useEffect, useLayoutEffect, useState } from 'react';
import { FeatureSidebar } from '@/components/layout/FeatureSidebar';
import { WorkspaceContext } from '@/components/layout/Workspace';
import { Button } from '@/components/ui/v3/button';
import { Input } from '@/components/ui/v3/input';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/v3/select';
import { Spinner } from '@/components/ui/v3/spinner';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import { useDataBrowserActions } from '@/features/orgs/projects/database/dataGrid/hooks/useDataBrowserActions';
import { useDatabaseQuery } from '@/features/orgs/projects/database/dataGrid/hooks/useDatabaseQuery';
import { useGetEnumsSet } from '@/features/orgs/projects/database/dataGrid/hooks/useGetEnumsSet';
import type {
  DataBrowserSidebarFilterType,
  DatabaseObjectViewModel,
} from '@/features/orgs/projects/database/dataGrid/types/dataBrowser';
import { isSchemaLocked } from '@/features/orgs/projects/database/dataGrid/utils/schemaHelpers';
import { sortDatabaseObjects } from '@/features/orgs/projects/database/dataGrid/utils/sortDatabaseObjects';
import { useProject } from '@/features/orgs/projects/hooks/useProject';
import { usePanelWidth } from '@/hooks/usePanelWidth';
import { isEmptyValue, isNotEmptyValue } from '@/lib/utils';
import DataBrowserPicker from './DataBrowserPicker';
import DatabaseObjectListItem from './DatabaseObjectListItem';
import DatabaseObjectTypeFilterBar from './DatabaseObjectTypeFilterBar';

function useObjectFilters() {
  const [selectedSchema, setSelectedSchema] = useState('');
  const [searchQuery, setSearchQuery] = useState('');
  const [activeFilters, setActiveFilters] = useState(
    () => new Set<DataBrowserSidebarFilterType>(),
  );
  return {
    selectedSchema,
    setSelectedSchema,
    searchQuery,
    setSearchQuery,
    activeFilters,
    setActiveFilters,
  };
}

export interface DataBrowserSidebarContentProps {
  filters: ReturnType<typeof useObjectFilters>;
  onSidebarItemClick?: (tablePath?: string) => void;
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
function DataBrowserSidebarContent({
  filters,
  onSidebarItemClick,
}: DataBrowserSidebarContentProps) {
  const router = useRouter();

  const {
    query: { dataSourceSlug, schemaSlug, tableSlug, functionOID },
  } = router;

  const { data: enumTablePaths } = useGetEnumsSet({
    dataSource: dataSourceSlug as string,
  });

  const {
    data,
    status,
    error,
    refetch: refetchDatabaseQuery,
  } = useDatabaseQuery([dataSourceSlug as string]);

  const { schemas, tableLikeObjects, functions, metadata } = data || {
    schemas: [],
  };

  const {
    selectedSchema,
    setSelectedSchema,
    searchQuery,
    setSearchQuery,
    activeFilters,
    setActiveFilters,
  } = filters;
  const isSelectedSchemaLocked = isSchemaLocked(selectedSchema);

  useEffect(() => {
    if (selectedSchema) {
      return;
    }

    if (schemaSlug) {
      setSelectedSchema(schemaSlug as string);
      return;
    }

    if (schemas && schemas.length > 0) {
      const publicSchemaIndex = schemas.findIndex(
        ({ schema_name: schemaName }) => schemaName === 'public',
      );
      const index = Math.max(0, publicSchemaIndex);
      setSelectedSchema(schemas[index].schema_name);
    }
  }, [schemaSlug, schemas, selectedSchema, setSelectedSchema]);

  const allObjectsInSelectedSchema: DatabaseObjectViewModel[] =
    sortDatabaseObjects([
      ...(tableLikeObjects || [])
        .filter(
          (tableLikeObject) => tableLikeObject.table_schema === selectedSchema,
        )
        .map((tableLikeObject) => ({
          schema: tableLikeObject.table_schema,
          name: tableLikeObject.table_name,
          objectType: tableLikeObject.table_type || 'ORDINARY TABLE',
          updatability: tableLikeObject.updatability,
        })),
      ...(functions || [])
        .filter(
          (databaseFunction) =>
            databaseFunction.function_schema === selectedSchema,
        )
        .map((databaseFunction) => ({
          schema: databaseFunction.function_schema,
          name: databaseFunction.function_name,
          objectType: 'FUNCTION' as const,
          oid: databaseFunction.function_oid,
        })),
    ]);

  const dataBrowserActions = useDataBrowserActions({
    dataSourceSlug: dataSourceSlug as string,
    schemaSlug: schemaSlug as string | undefined,
    tableSlug: tableSlug as string | undefined,
    functionOID: functionOID as string | undefined,
    selectedSchema,
    refetchDatabaseQuery,
    allObjects: allObjectsInSelectedSchema,
  });

  const searchFilteredObjects = searchQuery
    ? allObjectsInSelectedSchema.filter((obj) =>
        obj.name.toLowerCase().includes(searchQuery.toLowerCase()),
      )
    : allObjectsInSelectedSchema;

  const displayedObjects = searchFilteredObjects.filter((obj) => {
    const isFunction = obj.objectType === 'FUNCTION';
    const objKey = isFunction
      ? `FUNCTION.${obj.schema}.${obj.oid}`
      : `${obj.schema}.${obj.name}`;

    if (objKey === dataBrowserActions.optimisticlyRemovedObject) {
      return false;
    }

    if (activeFilters.size === 0) {
      return true;
    }

    const tablePath = `${obj.schema}.${obj.name}`;
    if (obj.objectType === 'ORDINARY TABLE' && enumTablePaths?.has(tablePath)) {
      return activeFilters.has('ENUM');
    }

    return activeFilters.has(obj.objectType);
  });

  function handleSchemaChange(value: string) {
    setSelectedSchema(value);
    setSearchQuery('');
    setActiveFilters(new Set());
  }

  function handleToggleFilter(type: DataBrowserSidebarFilterType) {
    setActiveFilters((prev) => {
      const next = new Set(prev);
      if (next.has(type)) {
        next.delete(type);
        if (type === 'VIEW') {
          next.delete('MATERIALIZED VIEW');
        }
      } else {
        next.add(type);
        if (type === 'VIEW') {
          next.add('MATERIALIZED VIEW');
        }
      }
      return next;
    });
  }

  if (status === 'loading') {
    return (
      <Spinner
        wrapperClassName="flex-row text-[12px] leading-[1.66] font-normal gap-1"
        className="h-4 w-4 justify-center"
      >
        Loading schemas and objects...
      </Spinner>
    );
  }

  if (status === 'error') {
    throw error || new Error('Unknown error occurred. Please try again later.');
  }

  if (metadata?.databaseNotFound) {
    return null;
  }

  return (
    <div className="flex h-full flex-col">
      <div className="flex shrink-0 flex-col gap-4 px-2">
        {schemas && schemas.length > 0 && (
          <Select value={selectedSchema} onValueChange={handleSchemaChange}>
            <SelectTrigger className="w-full min-w-[initial] max-w-full">
              <SelectValue placeholder="Is null?" />
            </SelectTrigger>
            <SelectContent>
              {schemas.map((schema) => (
                <SelectItem value={schema.schema_name} key={schema.schema_name}>
                  <div className="flex items-center gap-2">
                    <p className="text-sm">
                      <span className="text-disabled">schema.</span>
                      <span className="font-medium">{schema.schema_name}</span>
                    </p>
                    {isSchemaLocked(schema.schema_name) && (
                      <Lock className="text-muted-foreground" size={12} />
                    )}
                  </div>
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        )}
        <div className="flex flex-col gap-2">
          <div className="relative">
            <Search className="pointer-events-none absolute top-1/2 left-3 z-10 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
            <Input
              placeholder="Search objects..."
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              className="pl-8"
            />
          </div>
          <DatabaseObjectTypeFilterBar
            activeFilters={activeFilters}
            onToggleFilter={handleToggleFilter}
            onClear={() => setActiveFilters(new Set())}
          />
        </div>
        {!isSelectedSchemaLocked && (
          <Button
            variant="link"
            className="!text-sm+ flex w-full justify-between px-[0.625rem] text-primary hover:bg-accent hover:no-underline disabled:text-disabled"
            onClick={() => {
              dataBrowserActions.openCreateTableDrawer();
              onSidebarItemClick?.();
            }}
          >
            New Table <Plus className="h-4 w-4" />
          </Button>
        )}
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto px-2">
        {isNotEmptyValue(schemas) && isEmptyValue(displayedObjects) && (
          <p className="px-2 py-1.5 text-disabled text-xs">No objects found.</p>
        )}
        <nav className="mt-2" aria-label="Database navigation">
          {isNotEmptyValue(displayedObjects) && (
            <ul className="w-full max-w-full pb-6">
              {displayedObjects.map((databaseObject) => {
                const isFunction = databaseObject.objectType === 'FUNCTION';
                const keyIdentifier = isFunction
                  ? databaseObject.oid
                  : databaseObject.name;

                return (
                  <DatabaseObjectListItem
                    key={`${databaseObject.objectType}.${databaseObject.schema}.${keyIdentifier}`}
                    databaseObject={databaseObject}
                    dataBrowserActions={dataBrowserActions}
                    onSidebarItemClick={onSidebarItemClick}
                  />
                );
              })}
            </ul>
          )}
        </nav>
      </div>
    </div>
  );
}

export default function DataBrowserSidebar() {
  const isPlatform = useIsPlatform();
  const { project } = useProject();

  if (isPlatform && !project?.config?.hasura.adminSecret) {
    return null;
  }

  return <ObjectBrowser />;
}

function ObjectBrowser() {
  // The sidebar and picker remount their content when the layout changes.
  const filters = useObjectFilters();
  const { compactSidebar, setSidebarWidth, maxSidebarWidth } =
    useContext(WorkspaceContext);
  const panel = usePanelWidth({
    storageKey: 'data-browser-sidebar-width',
    defaultWidth: 240,
    min: 200,
    max: 480,
  });
  // Reporting the width mid-drag could resize the navigation, which would move
  // the sidebar away from the pointer.
  useLayoutEffect(() => {
    setSidebarWidth?.(panel.committedWidth);
    return () => setSidebarWidth?.(0);
  }, [setSidebarWidth, panel.committedWidth]);

  if (compactSidebar) {
    return (
      <DataBrowserPicker>
        {(close) => (
          <DataBrowserSidebarContent
            filters={filters}
            onSidebarItemClick={close}
          />
        )}
      </DataBrowserPicker>
    );
  }
  return (
    <FeatureSidebar
      toggleOffset="left-8"
      className="box"
      panel={{
        ...panel,
        max: Math.min(panel.max, maxSidebarWidth ?? panel.max),
      }}
    >
      {(collapse) => (
        <DataBrowserSidebarContent
          filters={filters}
          onSidebarItemClick={collapse}
        />
      )}
    </FeatureSidebar>
  );
}
