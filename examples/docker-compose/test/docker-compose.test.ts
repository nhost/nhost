import { execFileSync, spawnSync } from 'node:child_process';
import { beforeAll, describe, expect, it } from 'vitest';

type ComposeConfig = {
  services: Record<
    string,
    {
      command?: string[];
      environment: Record<string, string>;
      healthcheck?: {
        test: string[];
        interval: string;
        retries: number;
        start_period: string;
      };
      labels: Record<string, string>;
      stop_grace_period?: string;
    }
  >;
};

const project = 'engine-check';
const authHost = 'local.auth.local.nhost.run';
const dashboardHost = 'local.dashboard.local.nhost.run';
const storageHost = 'local.storage.local.nhost.run';
const graphqlHost = 'local.graphql.local.nhost.run';
const graphqlRule = `Host(\`${graphqlHost}\`)`;
const consoleRule = `${graphqlRule} && !Path(\`/v1/version\`) && !Path(\`/graphql/v1/version\`)`;
const routerPrefix = 'traefik.http.routers.';

function composeConfig(
  overrides: Record<string, string> = {},
  extraFiles: string[] = [],
): ComposeConfig {
  const output = execFileSync(
    'docker',
    [
      'compose',
      '--env-file',
      '.env.example',
      '-p',
      project,
      '-f',
      'docker-compose.yaml',
      ...extraFiles.flatMap((file) => ['-f', file]),
      'config',
      '--format',
      'json',
    ],
    {
      cwd: new URL('../', import.meta.url),
      encoding: 'utf8',
      env: {
        PATH: process.env.PATH,
        HOME: process.env.HOME,
        DOCKER_CONFIG: process.env.DOCKER_CONFIG,
        ...overrides,
      },
    },
  );
  return JSON.parse(output);
}

let config: ComposeConfig;

beforeAll(() => {
  config = composeConfig();
});

// Compose can re-escape dollars when rendering config for reuse as input.
function unescapeDollars(value: string): string {
  return value.replaceAll('$$', '$');
}

function routerRule(config: ComposeConfig, service: string, router: string) {
  return unescapeDollars(
    config.services[service].labels[`${routerPrefix}${router}.rule`],
  );
}

function priority(rule: string, configured?: string): number {
  return Number(configured) || Buffer.byteLength(rule);
}

// These rules use conjunctions of predicates or parenthesized alternatives.
function matchesRule(rule: string, host: string, path: string): boolean {
  return rule.split(' && ').every((part) => {
    const alternatives = part.startsWith('(') ? part.slice(1, -1) : part;
    return alternatives.split(' || ').some((predicate) => {
      const match = /^(!?)(Host|Path|PathPrefix|PathRegexp)\(`([^`]+)`\)$/.exec(
        predicate,
      );
      if (!match) {
        throw new Error(`Unsupported Traefik predicate: ${predicate}`);
      }
      const [, not, kind, value] = match;
      const matches =
        kind === 'Host'
          ? value === host
          : kind === 'Path'
            ? value === path
            : kind === 'PathPrefix'
              ? path.startsWith(value)
              : new RegExp(value).test(path);
      return not ? !matches : matches;
    });
  });
}

function route(
  config: ComposeConfig,
  host: string,
  path: string,
  excludedServices: string[] = [],
): string {
  const candidates = Object.entries(config.services).flatMap(
    ([service, { labels }]) =>
      excludedServices.includes(service) ||
      labels?.['traefik.enable'] !== 'true'
        ? []
        : Object.entries(labels).flatMap(([key, value]) => {
            if (!key.startsWith(routerPrefix) || !key.endsWith('.rule')) {
              return [];
            }
            const rule = unescapeDollars(value);
            if (!matchesRule(rule, host, path)) {
              return [];
            }
            const base = key.slice(0, -'.rule'.length);
            return [
              {
                backend: labels[`${base}.service`],
                priority: priority(rule, labels[`${base}.priority`]),
              },
            ];
          }),
  );
  candidates.sort((a, b) => b.priority - a.priority);
  return candidates[0]?.backend ?? 'Traefik 404';
}

describe('Compose routing', () => {
  it('scopes Traefik to the selected project', () => {
    expect(config.services.traefik.command).toContain(
      `--providers.docker.constraints=Label(\`com.docker.compose.project\`,\`${project}\`)`,
    );
  });

  it('adds a service path for each public host on the same listener', () => {
    const { labels } = config.services.engine;
    expect(
      Object.keys(labels)
        .filter((key) => key.endsWith('.rule'))
        .sort(),
    ).toEqual(
      ['auth', 'graphql', 'storage'].map(
        (router) => `${routerPrefix}${router}.rule`,
      ),
    );
    expect(labels).toMatchObject({
      'traefik.http.middlewares.engine-ingress.headers.customrequestheaders.X-Nhost-Engine-Ingress':
        '1',
      'traefik.http.middlewares.auth-prefix.addprefix.prefix': '/auth',
      'traefik.http.middlewares.storage-prefix.addprefix.prefix': '/storage',
      'traefik.http.middlewares.graphql-prefix.addprefix.prefix': '/graphql',
      [`${routerPrefix}auth.middlewares`]: 'auth-prefix,engine-ingress',
      [`${routerPrefix}storage.middlewares`]: 'storage-prefix,engine-ingress',
      [`${routerPrefix}graphql.middlewares`]: 'graphql-prefix,engine-ingress',
      [`${routerPrefix}auth.rule`]: `Host(\`${authHost}\`)`,
      [`${routerPrefix}auth.service`]: 'auth',
      [`${routerPrefix}storage.rule`]: `Host(\`${storageHost}\`) && PathPrefix(\`/v1\`)`,
      [`${routerPrefix}storage.service`]: 'storage',
      [`${routerPrefix}graphql.rule`]: `${graphqlRule} && (PathPrefix(\`/v1\`) || PathPrefix(\`/v2\`)) && !Path(\`/v1/version\`)`,
      [`${routerPrefix}graphql.service`]: 'constellation',
      'traefik.http.services.auth.loadbalancer.server.port': '8000',
      'traefik.http.services.storage.loadbalancer.server.port': '8000',
      'traefik.http.services.constellation.loadbalancer.server.port': '8000',
    });
  });

  it.each([
    [authHost, '/healthz', 'auth'],
    [authHost, '/v1/version', 'auth'],
    [authHost, '/auth/v1/version', 'auth'],
    [storageHost, '/v1', 'storage'],
    [storageHost, '/v1/version', 'storage'],
    [storageHost, '/v1foo', 'storage'],
    [storageHost, '/healthz', 'Traefik 404'],
    [storageHost, '/storage/v1/version', 'Traefik 404'],
    [graphqlHost, '/v1', 'constellation'],
    [graphqlHost, '/v1/graphql', 'constellation'],
    [graphqlHost, '/v2/query', 'constellation'],
    [graphqlHost, '/v1foo', 'constellation'],
    [graphqlHost, '/v1alpha1', 'hasura'],
    [graphqlHost, '/v1alpha1/config', 'hasura'],
    [graphqlHost, '/v1beta1', 'hasura'],
    [graphqlHost, '/v1beta1/relay', 'hasura'],
    [graphqlHost, '/api/', 'hasura'],
    [graphqlHost, '/console/assets/versioned/management.svg', 'hasura'],
    [graphqlHost, '/v1/version', 'hasura'],
    [graphqlHost, '/graphql/v1/version', 'hasura'],
    [graphqlHost, '/v1/version/', 'constellation'],
    [graphqlHost, '/graphql/v1/version/', 'console'],
    [graphqlHost, '/graphql/v1/graphql', 'console'],
    [graphqlHost, '/graphql/v1alpha1/config', 'console'],
    [graphqlHost, '/graphql/v1beta1/relay', 'console'],
    [graphqlHost, '/console', 'console'],
    [graphqlHost, '/apis/migrate', 'migrate'],
  ])('routes %s%s to %s', (host, path, expected) => {
    expect(route(config, host, path)).toBe(expected);
  });

  it('keeps the CLI console as the priority-1 fallback, except for Hasura versions', () => {
    expect(routerRule(config, 'console', 'console')).toBe(consoleRule);
    expect(
      config.services.console.labels[`${routerPrefix}console.priority`],
    ).toBe('1');
    const { labels } = config.services.graphql;
    expect(labels).toMatchObject({
      [`${routerPrefix}hasura-console-api.priority`]: '1000',
      [`${routerPrefix}hasura-version-alias.middlewares`]:
        'hasura-version-alias',
      'traefik.http.middlewares.hasura-version-alias.replacepath.path':
        '/v1/version',
      'traefik.http.services.hasura.loadbalancer.server.port': '8080',
    });
    for (const [router, path] of [
      ['hasura-version', '/v1/version'],
      ['hasura-version-alias', '/graphql/v1/version'],
    ]) {
      expect(routerRule(config, 'graphql', router)).toBe(
        `${graphqlRule} && Path(\`${path}\`)`,
      );
      expect(route(config, graphqlHost, path, ['graphql'])).toBe('Traefik 404');
    }
  });
});

describe('Compose environment', () => {
  it('uses public link and presign hosts without any internal mount', () => {
    expect(config.services.engine.environment).toMatchObject({
      AUTH_SERVER_URL: `http://${authHost}/v1`,
      PUBLIC_URL: `http://${storageHost}`,
    });
  });

  it('bootstraps Auth and Storage directly against Hasura', () => {
    expect(config.services.engine.environment).toMatchObject({
      HASURA_GRAPHQL_GRAPHQL_URL: 'http://graphql:8080/v1/graphql',
      HASURA_ENDPOINT: 'http://graphql:8080/v1',
      HASURA_METADATA: '1',
      CONSTELLATION_HASURA_UPSTREAM_URL: 'http://graphql:8080/',
    });
  });

  it('defaults to the dashboard and local client origins and the service limits', () => {
    expect(config.services.engine.environment).toMatchObject({
      CONSTELLATION_CORS_ALLOWED_ORIGINS: `http://${dashboardHost},http://localhost:3000`,
      CONSTELLATION_HTTP_READ_TIMEOUT: '30s',
      CONSTELLATION_HTTP_IDLE_TIMEOUT: '120s',
      CONSTELLATION_HTTP_WRITE_TIMEOUT: '5m',
      IMAGE_TRANSFORMER_WORKERS: '0',
    });
    expect(config.services.traefik.command).toContain(
      '--entrypoints.web.transport.respondingTimeouts.readTimeout=60s',
    );
    expect(
      composeConfig({ DASHBOARD_URL: 'dashboard.example.test' }).services.engine
        .environment.CONSTELLATION_CORS_ALLOWED_ORIGINS,
    ).toBe('http://dashboard.example.test,http://localhost:3000');
  });

  it('passes configured origins, timeouts and worker count through', () => {
    const origins = 'https://dashboard.example.test,https://app.example.test';
    const customized = composeConfig({
      GRAPHQL_CORS_ALLOWED_ORIGINS: origins,
      CONSTELLATION_HTTP_READ_TIMEOUT: '45s',
      CONSTELLATION_HTTP_IDLE_TIMEOUT: '55s',
      CONSTELLATION_HTTP_WRITE_TIMEOUT: '6m',
      IMAGE_TRANSFORMER_WORKERS: '3',
      TRAEFIK_READ_TIMEOUT: '90s',
    });
    expect(customized.services.engine.environment).toMatchObject({
      CONSTELLATION_CORS_ALLOWED_ORIGINS: origins,
      CONSTELLATION_HTTP_READ_TIMEOUT: '45s',
      CONSTELLATION_HTTP_IDLE_TIMEOUT: '55s',
      CONSTELLATION_HTTP_WRITE_TIMEOUT: '6m',
      IMAGE_TRANSFORMER_WORKERS: '3',
    });
    expect(customized.services.traefik.command).toContain(
      '--entrypoints.web.transport.respondingTimeouts.readTimeout=90s',
    );
  });
});

describe('Readiness and shutdown', () => {
  it('probes Auth on the shared port and leaves time for shutdown', () => {
    expect(config.services.engine.healthcheck?.test).toEqual([
      'CMD',
      'wget',
      '-q',
      '-O',
      '/dev/null',
      'http://127.0.0.1:8000/auth/healthz',
    ]);
    expect(config.services.engine.stop_grace_period).toBe('40s');
  });

  it('probes Auth, Storage and a POST to the Constellation GraphQL endpoint through Traefik', () => {
    const health = config.services.traefik.healthcheck;
    expect(health).toMatchObject({
      interval: '5s',
      retries: 12,
      start_period: '2m0s',
    });
    expect(health?.test[0]).toBe('CMD-SHELL');
    const script = unescapeDollars(health?.test[1] ?? '');
    expect(script).toContain(
      `probe --header 'Host: ${authHost}' \\\n  http://127.0.0.1:80/healthz`,
    );
    expect(script).toContain(
      `probe --header 'Host: ${storageHost}' \\\n  http://127.0.0.1:80/v1/version`,
    );
    expect(script).toContain(`probe -S --header 'Host: ${graphqlHost}'`);
    expect(script).toContain(
      `--post-data '{"query":"{ __typename }"}' \\\n  http://127.0.0.1:80/v1/graphql`,
    );
    expect(script).toContain('--header "X-B3-TraceId: $trace"');
    expect(script).toContain(
      'grep -Eiq \\\n  "^[[:space:]]*X-B3-TraceId: $trace[[:space:]]*$"',
    );
    expect(script).toContain('no schema available for role: public');
  });

  it.each([
    ['public schema', '{"data":{"__typename":"query_root"}}', 'yes', 0],
    [
      'fresh metadata',
      '{"errors":[{"message":"no schema available for role: public"}]}',
      'yes',
      0,
    ],
    ['no trace echo', '{"data":{"__typename":"query_root"}}', 'no', 1],
    [
      'unexpected GraphQL error',
      '{"errors":[{"message":"unavailable"}]}',
      'yes',
      1,
    ],
  ])('returns the expected status for %s', (_, body, echoTrace, status) => {
    const command = unescapeDollars(
      config.services.traefik.healthcheck?.test[1] ?? '',
    );
    const mockWget = `
      wget() {
        case "$*" in
          *'Host: ${authHost} http://127.0.0.1:80/healthz')
            printf '%s\\n' '{"status":"ok"}' ;;
          *'Host: ${storageHost} http://127.0.0.1:80/v1/version')
            printf '%s\\n' '{"buildVersion":"test"}' ;;
          *'Host: ${graphqlHost} '*"X-B3-TraceId: $trace "*'http://127.0.0.1:80/v1/graphql')
            if [ "$PROBE_ECHO_TRACE" = yes ]; then
              printf '  X-B3-TraceId: %s\\r\\n' "$trace" >&2
            fi
            printf '%s\\n' "$PROBE_BODY" ;;
          *) return 1 ;;
        esac
      }
    `;
    const result = spawnSync(
      '/bin/sh',
      ['-c', `${mockWget}\n${command}`, 'probe'],
      {
        encoding: 'utf8',
        env: { ...process.env, PROBE_BODY: body, PROBE_ECHO_TRACE: echoTrace },
      },
    );
    expect(result.stderr).toBe('');
    expect(result.status).toBe(status);
  });

  it('can force just the public GraphQL probe to Hasura for the negative control', () => {
    const negative = composeConfig({}, [
      'test/graphql-readiness-negative.yaml',
    ]);
    expect(negative.services.traefik.healthcheck).toEqual(
      config.services.traefik.healthcheck,
    );
    expect(routerRule(negative, 'graphql', 'readiness-negative')).toBe(
      `${graphqlRule} && Path(\`/v1/graphql\`)`,
    );
    expect(
      negative.services.graphql.labels[
        `${routerPrefix}readiness-negative.service`
      ],
    ).toBe('hasura');
    expect(route(negative, graphqlHost, '/v1/graphql')).toBe('hasura');
    expect(route(negative, graphqlHost, '/v2/query')).toBe('constellation');
    expect(route(negative, authHost, '/healthz')).toBe('auth');
    expect(route(negative, storageHost, '/v1/version')).toBe('storage');
  });
});
