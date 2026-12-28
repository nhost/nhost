import { useDialog } from '@/components/common/DialogProvider';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/v3/table';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import type { RunService } from '@/features/orgs/projects/common/hooks/useRunServices';
import { generateAppServiceUrl } from '@/features/orgs/projects/common/utils/generateAppServiceUrl';
import { useProject } from '@/features/orgs/projects/hooks/useProject';
import { ServiceDrawerTitle } from '@/features/orgs/projects/services/components/ServiceDrawerTitle';
import { ServiceForm } from '@/features/orgs/projects/services/components/ServiceForm';
import { getServiceEndpoints } from '@/features/orgs/projects/services/utils/getServiceEndpoints';
import { getServiceFormInitialData } from '@/features/orgs/projects/services/utils/getServiceFormInitialData';
import ServiceActions from './ServiceActions';
import {
  Compute,
  Replicas,
  ServiceIdentity,
  Storage,
  Updated,
} from './ServiceDetails';
import ServiceEndpoints from './ServiceEndpoints';
import ServiceLinks from './ServiceLinks';

interface ServicesListProps {
  services: RunService[];
  onChange: () => Promise<unknown>;
}

interface ColumnsProps {
  isPlatform: boolean;
}

function Columns({ isPlatform }: ColumnsProps) {
  return (
    <TableHeader className="hidden bg-muted/50 lg:table-header-group">
      <TableRow className="[&>th]:h-10 [&>th]:px-3 [&>th]:text-sm-">
        <TableHead className="w-[26%] !pl-4 min-[1400px]:w-[27%]">
          Service
        </TableHead>
        <TableHead>Endpoint</TableHead>
        <TableHead className="w-[10.75rem]">
          <span className="min-[1400px]:hidden">Resources</span>
          <span className="hidden min-[1400px]:inline">Compute</span>
        </TableHead>
        <TableHead className="hidden w-20 min-[1400px]:table-cell">
          Storage
        </TableHead>
        <TableHead className="w-[6.25rem]">Replicas</TableHead>
        {isPlatform && (
          <TableHead className="hidden w-[7.5rem] xl:table-cell">
            Updated
          </TableHead>
        )}
        <TableHead className={isPlatform ? 'w-28' : 'w-20'}>
          <span className="sr-only">Actions</span>
        </TableHead>
      </TableRow>
    </TableHeader>
  );
}

interface ServiceRowProps extends ColumnsProps {
  service: RunService;
  region?: { name: string; domain: string };
  grafanaUrl?: string;
  onEdit: () => void;
  onDelete?: () => Promise<unknown>;
}

function ServiceRow({
  service,
  region,
  grafanaUrl,
  isPlatform,
  onEdit,
  onDelete,
}: ServiceRowProps) {
  const { config } = service;
  const name = config?.name ?? 'Unknown service';
  const resources = config?.resources;
  const endpoints = getServiceEndpoints(service, { region, isPlatform });
  return (
    <TableRow className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1.5 px-4 py-2.5 text-sm- sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] lg:table-row">
      <TableCell className="min-w-0 p-0 lg:py-2 lg:pr-3 lg:pl-4">
        <ServiceIdentity
          name={name}
          image={config?.image?.image}
          onEdit={onEdit}
          disabled={!config}
        />
      </TableCell>
      <TableCell className="col-span-2 min-w-0 p-0 sm:col-span-1 sm:col-start-2 sm:row-start-1 lg:px-3">
        {config ? <ServiceEndpoints name={name} endpoints={endpoints} /> : '—'}
      </TableCell>
      <TableCell className="p-0 text-muted-foreground sm:col-span-2 lg:px-3 lg:text-foreground">
        <Compute resources={resources} />
        {resources?.storage?.length ? (
          <span className="inline-block text-muted-foreground max-[370px]:block lg:block lg:text-xs min-[1400px]:hidden">
            <span className="px-1.5 max-[370px]:hidden lg:hidden">·</span>
            <Storage resources={resources} />
          </span>
        ) : null}
      </TableCell>
      <TableCell className="hidden px-3 py-0 min-[1400px]:table-cell">
        <Storage resources={resources} />
      </TableCell>
      <TableCell className="p-0 text-right lg:px-3 lg:text-left">
        <Replicas resources={resources} />
      </TableCell>
      {isPlatform && (
        <TableCell className="hidden px-3 py-0 xl:table-cell">
          <Updated updatedAt={service.updatedAt} />
        </TableCell>
      )}
      <TableCell className="col-start-2 row-start-1 p-0 text-right sm:col-start-3 lg:pr-3">
        <div className="flex items-center justify-end">
          {config?.name && <ServiceLinks name={name} grafanaUrl={grafanaUrl} />}
          <ServiceActions
            service={service}
            onEdit={onEdit}
            onDelete={onDelete}
          />
        </div>
      </TableCell>
    </TableRow>
  );
}

export default function ServicesList({
  services,
  onChange,
}: ServicesListProps) {
  const isPlatform = useIsPlatform();
  const { project } = useProject();
  const { openDrawer } = useDialog();
  const grafanaUrl =
    isPlatform && project
      ? generateAppServiceUrl(project.subdomain, project.region, 'grafana')
      : undefined;

  function editService(service: RunService) {
    openDrawer({
      title: (
        <ServiceDrawerTitle>Edit {service.config?.name}</ServiceDrawerTitle>
      ),
      component: (
        <ServiceForm
          serviceID={service.id ?? service.serviceID}
          initialData={getServiceFormInitialData(service)}
          onSubmit={onChange}
        />
      ),
    });
  }

  return (
    <Table
      aria-label="Services"
      containerClassName="rounded-xl border shadow-sm"
      className="table-fixed"
    >
      <Columns isPlatform={isPlatform} />
      <TableBody>
        {services.map((service) => (
          <ServiceRow
            key={service.id ?? service.serviceID}
            service={service}
            region={project?.region}
            grafanaUrl={grafanaUrl}
            isPlatform={isPlatform}
            onEdit={() => editService(service)}
            onDelete={isPlatform ? onChange : undefined}
          />
        ))}
      </TableBody>
    </Table>
  );
}
