import { ArrowUpRight, Globe, Laptop, Lock } from 'lucide-react';
import { useRef } from 'react';
import { CopyToClipboardButton } from '@/components/presentational/CopyToClipboardButton';
import { Button } from '@/components/ui/v3/button';
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/v3/popover';
import type { ServiceEndpoint } from '@/features/orgs/projects/services/utils/getServiceEndpoints';

interface EndpointProps {
  endpoint: ServiceEndpoint;
}

const AccessIcon = { Public: Globe, Private: Lock, Local: Laptop };

function Endpoint({ endpoint }: EndpointProps) {
  const { address, access, protocol, port } = endpoint;
  const Icon = AccessIcon[access];
  const label = address.replace(/^https?:\/\//, '');
  const title = `${access} · ${protocol.toUpperCase()} :${port} · ${address}`;
  return (
    <div className="flex min-w-0 items-center gap-1" title={title}>
      <Icon
        aria-hidden
        className="mr-0.5 size-3.5 shrink-0 text-muted-foreground"
      />
      <span className="sr-only">
        {access} {protocol.toUpperCase()} port {port}
      </span>
      {protocol === 'http' && access !== 'Private' ? (
        <a
          className="inline-flex min-w-0 items-center gap-1 text-primary hover:underline"
          href={address}
          target="_blank"
          rel="noopener noreferrer"
        >
          <span className="truncate">{label}</span>
          <ArrowUpRight aria-hidden className="size-3.5 shrink-0" />
        </a>
      ) : (
        <span className="truncate">{label}</span>
      )}
      <CopyToClipboardButton
        className="size-6 [&_svg]:size-3.5"
        textToCopy={address}
        title={`endpoint ${label}`}
      />
    </div>
  );
}

interface ServiceEndpointsProps {
  endpoints: ServiceEndpoint[];
  name: string;
}

export default function ServiceEndpoints({
  endpoints,
  name,
}: ServiceEndpointsProps) {
  const heading = useRef<HTMLHeadingElement>(null);
  const [first] = endpoints;
  if (!first) {
    return <span className="text-muted-foreground">No ports</span>;
  }
  return (
    <div className="flex items-center gap-1 text-sm-">
      <Endpoint endpoint={first} />
      {endpoints.length > 1 && (
        <Popover>
          <PopoverTrigger asChild>
            <Button
              variant="outline"
              size="xs"
              className="h-6 px-1.5 text-xs"
              aria-label={`All endpoints for ${name}`}
            >
              +{endpoints.length - 1}
            </Button>
          </PopoverTrigger>
          <PopoverContent
            aria-label={`${name} endpoints`}
            className="max-h-[var(--radix-popover-content-available-height)] w-80 max-w-[calc(100vw-2rem)] space-y-3 overflow-y-auto p-4 text-sm"
            onOpenAutoFocus={(event) => {
              event.preventDefault();
              heading.current?.focus();
            }}
          >
            <h3
              ref={heading}
              tabIndex={-1}
              className="truncate font-semibold outline-none"
            >
              {name} endpoints
            </h3>
            {endpoints.map((endpoint) => (
              <div key={`${endpoint.protocol}-${endpoint.port}`}>
                <p className="text-muted-foreground text-xs">
                  {endpoint.access} · {endpoint.protocol.toUpperCase()} :
                  {endpoint.port}
                </p>
                <Endpoint endpoint={endpoint} />
              </div>
            ))}
          </PopoverContent>
        </Popover>
      )}
    </div>
  );
}
