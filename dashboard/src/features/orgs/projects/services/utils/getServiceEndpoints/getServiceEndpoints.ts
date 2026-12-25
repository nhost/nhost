import type { RunService } from '@/features/orgs/projects/common/hooks/useRunServices';
import type { ConfigRunServicePort } from '@/generated/graphql';
import { getRunServicePortURL } from '@/utils/helpers';

export interface ServiceEndpoint {
  address: string;
  protocol: string;
  port: number;
  access: 'Public' | 'Private' | 'Local';
}

interface EndpointOptions {
  isPlatform: boolean;
  region?: { name: string; domain: string };
}

function publicAddress(
  port: ConfigRunServicePort,
  region?: EndpointOptions['region'],
  subdomain?: string,
) {
  const domain = port.ingresses?.[0]?.fqdn?.[0];
  if (domain) {
    return `https://${domain}`;
  }
  if (port.type === 'http' && port.publish && subdomain && region) {
    return getRunServicePortURL(subdomain, region.name, region.domain, port);
  }
  return null;
}

export default function getServiceEndpoints(
  { config, subdomain }: RunService,
  { isPlatform, region }: EndpointOptions,
): ServiceEndpoint[] {
  if (!config?.ports) {
    return [];
  }
  return config.ports.map((port) => {
    const protocol = port.type.toLowerCase();
    const info = { protocol, port: port.port };
    const prefix = protocol === 'http' ? 'http://' : '';
    if (!isPlatform && port.publish) {
      return {
        ...info,
        access: 'Local',
        address: `${prefix}localhost:${port.port}`,
      };
    }
    const url = isPlatform && publicAddress(port, region, subdomain);
    if (url) {
      return {
        ...info,
        access: 'Public',
        address: protocol === 'http' ? url : url.replace(/^https:\/\//, ''),
      };
    }
    return {
      ...info,
      access: 'Private',
      address: `${prefix}run-${config.name}:${port.port}`,
    };
  });
}
