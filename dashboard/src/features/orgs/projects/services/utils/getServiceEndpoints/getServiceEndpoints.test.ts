import type { RunService } from '@/features/orgs/projects/common/hooks/useRunServices';
import getServiceEndpoints from './getServiceEndpoints';

const region = { name: 'us-east-1', domain: 'nhost.run' };
const config = {
  name: 'api',
  image: { image: 'example/api:v1' },
  resources: { compute: { cpu: 125, memory: 256 }, replicas: 1 },
};
const service: RunService = {
  subdomain: 'abc',
  config: {
    ...config,
    ports: [
      { port: 3000, type: 'http', publish: true },
      { port: 4000, type: 'http', publish: null },
      { port: 6379, type: 'tcp', publish: false },
      {
        port: 8080,
        type: 'http',
        publish: true,
        ingresses: [{ fqdn: ['api.example.com'] }],
      },
      {
        port: 5000,
        type: 'grpc',
        publish: false,
        ingresses: [{ fqdn: ['grpc.example.com'] }],
      },
    ],
  },
};

describe('getServiceEndpoints', () => {
  it('distinguishes generated, private and custom addresses in port order', () => {
    expect(getServiceEndpoints(service, { isPlatform: true, region })).toEqual([
      {
        port: 3000,
        protocol: 'http',
        access: 'Public',
        address: 'https://abc-3000.svc.us-east-1.nhost.run',
      },
      {
        port: 4000,
        protocol: 'http',
        access: 'Private',
        address: 'http://run-api:4000',
      },
      {
        port: 6379,
        protocol: 'tcp',
        access: 'Private',
        address: 'run-api:6379',
      },
      {
        port: 8080,
        protocol: 'http',
        access: 'Public',
        address: 'https://api.example.com',
      },
      {
        port: 5000,
        protocol: 'grpc',
        access: 'Public',
        address: 'grpc.example.com',
      },
    ]);
  });

  it('uses localhost only for ports published by the CLI and ignores cloud domains', () => {
    expect(
      getServiceEndpoints(service, { isPlatform: false }).map(
        ({ address }) => address,
      ),
    ).toEqual([
      'http://localhost:3000',
      'http://run-api:4000',
      'run-api:6379',
      'http://localhost:8080',
      'run-api:5000',
    ]);
  });

  it('does not invent endpoints for missing configurations or workers', () => {
    expect(
      getServiceEndpoints({ config: null }, { isPlatform: true, region }),
    ).toEqual([]);
    expect(
      getServiceEndpoints({ config }, { isPlatform: true, region }),
    ).toEqual([]);
  });
});
