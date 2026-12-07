import { execFileSync } from 'node:child_process';
import { createHash, randomBytes, randomUUID } from 'node:crypto';
import { readFile, writeFile } from 'node:fs/promises';
import { setTimeout as delay } from 'node:timers/promises';
import { fileURLToPath } from 'node:url';
import { parseEnv } from 'node:util';
import { beforeAll, describe, expect, it } from 'vitest';

const MODES = ['fresh', 'seed', 'upgrade', 'restart', 'issuer'] as const;
type Mode = (typeof MODES)[number];
type Permission = 'select' | 'insert' | 'update' | 'delete';
interface Account {
  email: string;
  password: string;
}
interface Session {
  accessToken: string;
  refreshToken: string;
  user: { id: string };
}
type PresignedSuffix = 'content' | 'contents';
interface PresignedLink {
  presignedUrl: string;
  presignedSuffix: PresignedSuffix;
}
interface Seed extends Account, PresignedLink {
  accessToken: string;
  refreshToken: string;
  fileId: string;
  bytesBase64: string;
}
interface ServiceOrigins {
  auth: string;
  graphql: string;
  storage: string;
}
interface Config extends ServiceOrigins {
  mode: Mode;
  direct?: ServiceOrigins;
  publicStorage: string;
  mail: string;
  issuer: string;
  origin: string;
  seedPath: string;
  admin: Record<string, string>;
}
interface TrackedTable {
  table: { schema: string; name: string };
  select_permissions?: { role: string }[];
  insert_permissions?: { role: string }[];
  update_permissions?: { role: string }[];
  delete_permissions?: { role: string }[];
}
interface Metadata {
  metadata: { sources: { name: string; tables: TrackedTable[] }[] };
}
interface GraphQLResult<T> {
  data?: T;
  errors?: unknown[];
}
interface MailPart {
  Headers: Record<string, string[]>;
  Body: string;
  MIME?: { Parts?: MailPart[] };
}
interface MailMessage {
  Content: MailPart;
  MIME?: { Parts?: MailPart[] };
}

const EXAMPLE = new URL('../', import.meta.url);
const EXPORT_METADATA = { type: 'export_metadata', version: 2, args: {} };
const FILES_QUERY = `query OwnedFiles($ids: [uuid!]!) {
  files(where: {id: {_in: $ids}}, order_by: {id: asc}) { id uploadedByUserId }
}`;
const TRACE_HEADER = 'X-B3-TraceId';
const TEST_TIMEOUT = 120_000;
const SEED_DOWNLOAD_EXPIRY = 86_400;

function required(value: string | undefined, name: string): string {
  if (!value) throw new Error(`Set ${name} for the live Compose suite`);
  return value;
}

async function loadConfig(): Promise<Config> {
  const env = {
    ...parseEnv(
      await readFile(
        process.env.NHOST_COMPOSE_ENV_FILE ?? new URL('.env', EXAMPLE),
        'utf8',
      ),
    ),
    ...process.env,
  };
  const mode = MODES.find((item) => item === env.NHOST_COMPOSE_LIVE_MODE);
  if (!mode)
    throw new Error(`Set NHOST_COMPOSE_LIVE_MODE to ${MODES.join(', ')}`);

  function origin(name: string): string {
    const host = required(env[name], name);
    if (!/^[a-z0-9.-]+$/i.test(host)) {
      throw new Error(
        `${name} must be a public hostname without a port or path`,
      );
    }
    return `http://${host}`;
  }

  const auth = origin('AUTH_URL');
  const graphql = origin('GRAPHQL_URL');
  const storage = origin('STORAGE_URL');
  const directPort = env.NHOST_COMPOSE_DIRECT_PORT;
  if (
    directPort &&
    (!/^[1-9]\d{0,4}$/.test(directPort) || Number(directPort) > 65535)
  ) {
    throw new Error('NHOST_COMPOSE_DIRECT_PORT must be a valid TCP port');
  }
  const direct =
    mode !== 'seed' && directPort
      ? {
          auth: `http://127.0.0.1:${directPort}/auth`,
          graphql: `http://127.0.0.1:${directPort}/graphql`,
          storage: `http://127.0.0.1:${directPort}/storage`,
        }
      : undefined;
  return {
    mode,
    auth,
    graphql,
    storage,
    publicStorage: storage,
    direct,
    mail: origin('MAILHOG_URL'),
    issuer: env.NHOST_COMPOSE_ISSUER || `${auth}/v1`,
    origin:
      env.GRAPHQL_CORS_ALLOWED_ORIGINS?.split(',')[0]?.trim() ||
      origin('DASHBOARD_URL'),
    seedPath: required(env.NHOST_COMPOSE_SEED, 'NHOST_COMPOSE_SEED'),
    admin: {
      'x-hasura-admin-secret': required(
        env.GRAPHQL_ADMIN_SECRET,
        'GRAPHQL_ADMIN_SECRET',
      ),
    },
  };
}

async function readSeed(path: string): Promise<Seed> {
  try {
    const seed: Seed = JSON.parse(await readFile(path, 'utf8'));
    if (
      [
        seed.email,
        seed.password,
        seed.accessToken,
        seed.presignedUrl,
        seed.refreshToken,
        seed.fileId,
        seed.bytesBase64,
      ].some((value) => typeof value !== 'string' || !value) ||
      (seed.presignedSuffix !== 'content' &&
        seed.presignedSuffix !== 'contents') ||
      Buffer.from(seed.bytesBase64, 'base64').toString('base64') !==
        seed.bytesBase64
    ) {
      throw new Error('Invalid seed');
    }
    return seed;
  } catch {
    throw new Error(
      'NHOST_COMPOSE_SEED must contain a valid live seed manifest',
    );
  }
}

async function request(
  label: string,
  url: string | URL,
  init: RequestInit = {},
  status = 200,
): Promise<Response> {
  let response: Response;
  try {
    response = await fetch(url, {
      ...init,
      redirect: 'manual',
      signal: AbortSignal.timeout(5_000),
    });
  } catch {
    // Mail links and presigned URLs carry credentials in their query strings.
    throw new Error(`${label}: request failed or timed out`);
  }
  if (response.status !== status) {
    await response.body?.cancel();
    throw new Error(
      `${label}: expected HTTP ${status}, got ${response.status}`,
    );
  }
  return response;
}

async function json<T>(response: Response, label: string): Promise<T> {
  try {
    return await response.json();
  } catch {
    throw new Error(`${label}: response was not valid JSON`);
  }
}

function post(
  body: unknown,
  headers: Record<string, string> = {},
): RequestInit {
  return {
    method: 'POST',
    body: JSON.stringify(body),
    headers: { 'Content-Type': 'application/json', ...headers },
  };
}

function bearer(session: Pick<Session, 'accessToken'>) {
  return { Authorization: `Bearer ${session.accessToken}` };
}

async function eventually<T>(
  label: string,
  probe: () => Promise<T | undefined>,
): Promise<T> {
  const deadline = performance.now() + 25_000;
  do {
    const result = await probe();
    if (result !== undefined) return result;
    await delay(250);
  } while (performance.now() < deadline);
  throw new Error(`Timed out waiting for ${label}`);
}

function tracked(metadata: Metadata, schema: string, name: string) {
  for (const source of metadata.metadata.sources) {
    const table = source.tables.find(
      (entry) => entry.table.schema === schema && entry.table.name === name,
    );
    if (table) return { table, source: source.name };
  }
  throw new Error(`Hasura metadata does not track ${schema}.${name}`);
}

function composeOutput(...args: string[]): string {
  const project = required(
    process.env.COMPOSE_PROJECT_NAME,
    'COMPOSE_PROJECT_NAME',
  );
  try {
    return execFileSync('docker', ['compose', '-p', project, ...args], {
      cwd: fileURLToPath(EXAMPLE),
      encoding: 'utf8',
      stdio: ['ignore', 'pipe', 'ignore'],
      timeout: 15_000,
    });
  } catch {
    throw new Error(
      `Could not collect the ${args[0]} bootstrap evidence from Compose`,
    );
  }
}

function checkFreshBootstrap() {
  const direct: Metadata = JSON.parse(
    composeOutput(
      'exec',
      '-T',
      'graphql',
      'sh',
      '-ec',
      'curl -fsS -H "X-Hasura-Admin-Secret: $HASURA_GRAPHQL_ADMIN_SECRET" -H "Content-Type: application/json" --data "$1" http://graphql:8080/v1/metadata',
      'metadata-export',
      JSON.stringify(EXPORT_METADATA),
    ),
  );
  tracked(direct, 'auth', 'users');
  for (const name of ['buckets', 'files']) {
    const { table } = tracked(direct, 'storage', name);
    for (const action of ['select', 'insert', 'update', 'delete'] as const) {
      expect(
        table[`${action}_permissions`]?.some(({ role }) => role === 'user') ??
          false,
        `fresh Storage ${name} has no user ${action} permission`,
      ).toBe(false);
    }
  }

  const logs = composeOutput('logs', '--no-color', '--no-log-prefix', 'engine');
  const starts = [
    ...logs.matchAll(/"msg":"starting server","address":"([^"]+)"/g),
  ];
  expect(
    starts.at(-1)?.[1],
    'the engine logged its shared listener address',
  ).toBeTruthy();
  const startup = logs.slice(starts.at(-2)?.index ?? 0, starts.at(-1)?.index);
  expect(
    startup.includes(
      '"msg":"inserting default roles into the database if needed"',
    ),
    'Auth bootstrap reached role seeding before startup',
  ).toBe(true);
  expect(
    startup.includes('"msg":"applying hasura metadata"'),
    'Storage bootstrapped Hasura before startup',
  ).toBe(true);
}

async function metadata<T>(cfg: Config, body: unknown): Promise<T> {
  return json(
    await request(
      'metadata',
      `${cfg.graphql}/v1/metadata`,
      post(body, cfg.admin),
    ),
    'metadata',
  );
}

async function installStorageOwnershipFixture(cfg: Config) {
  const exported = await metadata<Metadata>(cfg, EXPORT_METADATA);
  const files = tracked(exported, 'storage', 'files');
  const buckets = tracked(exported, 'storage', 'buckets');
  const owner = { uploaded_by_user_id: { _eq: 'X-Hasura-User-Id' } };
  const operations = [];
  for (const [target, action, permission] of [
    [
      files,
      'insert',
      {
        columns: '*',
        check: owner,
        set: { uploaded_by_user_id: 'X-Hasura-User-Id' },
      },
    ],
    [files, 'select', { columns: '*', filter: owner }],
    [files, 'update', { columns: '*', filter: owner, check: owner }],
    [files, 'delete', { filter: owner }],
    [buckets, 'select', { columns: '*', filter: {} }],
  ] satisfies [{ table: TrackedTable; source: string }, Permission, object][]) {
    const args = {
      table: target.table.table,
      source: target.source,
      role: 'user',
    };
    if (
      target.table[`${action}_permissions`]?.some(
        ({ role }) => role === args.role,
      )
    ) {
      operations.push({ type: `pg_drop_${action}_permission`, args });
    }
    operations.push({
      type: `pg_create_${action}_permission`,
      args: { ...args, permission },
    });
  }
  await metadata(cfg, { type: 'bulk', args: operations });

  const headers = {
    ...cfg.admin,
    'x-hasura-role': 'user',
    'x-hasura-user-id': randomUUID(),
  };
  await eventually(
    'GraphQL to serve the user Storage permissions',
    async () => {
      const { result, traced } = await graphql<{
        files: unknown[];
        buckets: unknown[];
      }>(
        cfg,
        '{ files(limit: 1) { id uploadedByUserId } buckets(limit: 1) { id } }',
        headers,
      );
      return (cfg.mode === 'seed' || traced) &&
        !result.errors &&
        Array.isArray(result.data?.files) &&
        Array.isArray(result.data?.buckets)
        ? true
        : undefined;
    },
  );
}

async function graphql<T>(
  cfg: Config,
  query: string,
  headers: Record<string, string>,
  path = '/v1/graphql',
  variables?: object,
) {
  const trace =
    cfg.mode === 'seed' ? undefined : randomBytes(16).toString('hex');
  const response = await request(
    'GraphQL',
    `${cfg.graphql}${path}`,
    post(
      { query, variables },
      trace ? { ...headers, [TRACE_HEADER]: trace } : headers,
    ),
  );
  return {
    result: await json<GraphQLResult<T>>(response, 'GraphQL'),
    traced: trace !== undefined && response.headers.get(TRACE_HEADER) === trace,
  };
}

function tokenClaims(accessToken: string): { iss?: string; exp?: number } {
  const payload = accessToken?.split('.')[1];
  if (!payload) throw new Error('Auth did not issue a JWT');
  try {
    return JSON.parse(Buffer.from(payload, 'base64url').toString('utf8'));
  } catch {
    throw new Error('Auth JWT payload was not valid JSON');
  }
}

function checkIssuer(cfg: Config, session: Session) {
  if (cfg.mode !== 'seed') {
    expect(tokenClaims(session.accessToken).iss).toBe(cfg.issuer);
  }
}

async function authPost<T>(
  cfg: Config,
  path: string,
  body: unknown,
  headers?: Record<string, string>,
  status = 200,
): Promise<T> {
  return json(
    await request(
      `Auth ${path}`,
      `${cfg.auth}/v1${path}`,
      post(body, headers),
      status,
    ),
    `Auth ${path}`,
  );
}

async function signIn(
  cfg: Config,
  { email, password }: Account,
): Promise<Session> {
  const { session } = await authPost<{ session: Session }>(
    cfg,
    '/signin/email-password',
    { email, password },
  );
  checkIssuer(cfg, session);
  return session;
}

async function refresh(cfg: Config, refreshToken: string): Promise<Session> {
  const session = await authPost<Session>(cfg, '/token', { refreshToken });
  checkIssuer(cfg, session);
  expect(
    Boolean(session.refreshToken) && session.refreshToken !== refreshToken,
    'refresh token rotated',
  ).toBe(true);
  return session;
}

async function createAccount(cfg: Config) {
  const account = {
    email: `compose-${randomUUID()}@example.com`,
    password: randomBytes(24).toString('hex'),
  };
  const { session } = await authPost<{ session: Session }>(
    cfg,
    '/signup/email-password',
    account,
  );
  checkIssuer(cfg, session);
  const signedIn = await signIn(cfg, account);
  const refreshed = await refresh(cfg, signedIn.refreshToken);
  expect(refreshed.user.id).toBe(session.user.id);
  return { account, session: refreshed };
}

async function ownedFiles(
  cfg: Config,
  session: Pick<Session, 'accessToken' | 'user'>,
  ids: string[],
  ownId?: string,
) {
  const { result, traced } = await graphql<{
    files: { id: string; uploadedByUserId: string }[];
  }>(cfg, FILES_QUERY, bearer(session), '/v1/graphql', { ids });
  if (cfg.mode !== 'seed') {
    expect(traced, 'Constellation echoed this request’s trace ID').toBe(true);
  }
  expect(result.errors === undefined, 'authorized file query succeeded').toBe(
    true,
  );
  expect(result.data?.files).toEqual(
    ownId ? [{ id: ownId, uploadedByUserId: session.user.id }] : [],
  );
}

function filePath(id: string) {
  return `/v1/files/${encodeURIComponent(id)}`;
}

function credentialUrl(value: string, label: string): URL {
  try {
    return new URL(value);
  } catch {
    throw new Error(`${label} did not contain a valid absolute URL`);
  }
}

async function upload(
  cfg: Config,
  session: Session,
  bytes: Uint8Array<ArrayBuffer>,
  mime: string,
  name: string,
) {
  const form = new FormData();
  form.append('bucket-id', 'default');
  form.append('file[]', new Blob([bytes], { type: mime }), name);
  const response = await request(
    'Storage upload',
    `${cfg.storage}/v1/files`,
    { method: 'POST', body: form, headers: bearer(session) },
    201,
  );
  const { processedFiles } = await json<{ processedFiles: { id: string }[] }>(
    response,
    'Storage upload',
  );
  expect(processedFiles).toHaveLength(1);
  return required(processedFiles[0]?.id, 'uploaded file ID');
}

function signedDownload(
  cfg: Config,
  url: string,
  id: string,
  allowLegacy: boolean,
) {
  const signed = credentialUrl(url, 'Storage presign');
  expect(
    signed.origin === cfg.publicStorage,
    'signed URL names the public Storage host',
  ).toBe(true);
  expect(signed.searchParams.has('X-Amz-Signature')).toBe(true);
  const path = `${filePath(id)}/presignedurl`;
  if (allowLegacy && signed.pathname === `${path}/content`) {
    return { signed, suffix: 'content' } as const;
  }
  expect(
    signed.pathname === `${path}/contents`,
    'signed URL names the file contents',
  ).toBe(true);
  return { signed, suffix: 'contents' } as const;
}

function checkSeedExpiry(seed: Seed, signed: URL) {
  const { exp } = tokenClaims(seed.accessToken);
  if (typeof exp !== 'number' || !Number.isFinite(exp)) {
    throw new Error('Seed access token has no valid expiry');
  }
  if (Date.now() >= exp * 1_000) {
    throw new Error(
      'Seed access token expired; seed the old stack again before upgrading',
    );
  }

  const date = signed.searchParams
    .get('X-Amz-Date')
    ?.match(/^(\d{4})(\d{2})(\d{2})T(\d{2})(\d{2})(\d{2})Z$/);
  const seconds = Number(signed.searchParams.get('X-Amz-Expires'));
  const signedAt =
    date &&
    Date.parse(
      `${date[1]}-${date[2]}-${date[3]}T${date[4]}:${date[5]}:${date[6]}Z`,
    );
  if (
    typeof signedAt !== 'number' ||
    !Number.isFinite(signedAt) ||
    !Number.isFinite(seconds) ||
    seconds <= 0
  ) {
    throw new Error('Seed presigned URL has no valid expiry');
  }
  if (Date.now() >= signedAt + seconds * 1_000) {
    throw new Error(
      'Seed presigned URL expired; seed the old stack again before upgrading',
    );
  }
}

async function checkBytes(
  label: string,
  response: Response,
  bytes: Uint8Array,
) {
  expect(Buffer.from(await response.arrayBuffer()).equals(bytes), label).toBe(
    true,
  );
}

async function checkPresigned(
  cfg: Config,
  session: Session,
  id: string,
  bytes: Uint8Array,
): Promise<PresignedLink> {
  const path = `${filePath(id)}/presignedurl`;
  const response = await request('Storage presign', `${cfg.storage}${path}`, {
    headers: bearer(session),
  });
  const { url } = await json<{ url: string }>(response, 'Storage presign');
  const { signed, suffix } = signedDownload(cfg, url, id, cfg.mode === 'seed');
  const target =
    cfg.storage === cfg.publicStorage
      ? url
      : `${cfg.storage}${signed.pathname}${signed.search}`;
  await checkBytes(
    'presigned bytes match the original',
    await request('Storage presigned download', target),
    bytes,
  );
  return { presignedUrl: url, presignedSuffix: suffix };
}

async function checkOriginalArtifacts(cfg: Config, seed: Seed) {
  const { signed, suffix } = signedDownload(
    cfg,
    seed.presignedUrl,
    seed.fileId,
    true,
  );
  expect(
    suffix === seed.presignedSuffix,
    'saved URL keeps its original path shape',
  ).toBe(true);
  checkSeedExpiry(seed, signed);
  const headers = bearer(seed);
  const user = await json<{ id: string; email: string }>(
    await request('Auth user with original token', `${cfg.auth}/v1/user`, {
      headers,
    }),
    'Auth user',
  );
  expect(
    Boolean(user.id) && user.email === seed.email,
    'original access token identifies the seeded user',
  ).toBe(true);
  await ownedFiles(
    cfg,
    { accessToken: seed.accessToken, user },
    [seed.fileId],
    seed.fileId,
  );
  const bytes = Buffer.from(seed.bytesBase64, 'base64');
  await checkBytes(
    'original authenticated download matches the seed',
    await request(
      'Storage download with original token',
      `${cfg.storage}${filePath(seed.fileId)}`,
      { headers },
    ),
    bytes,
  );
  await checkBytes(
    'original presigned download matches the seed',
    await request('Storage original presigned download', seed.presignedUrl),
    bytes,
  );
}

async function deleteAndVerify(cfg: Config, session: Session, id: string) {
  const url = `${cfg.storage}${filePath(id)}`;
  const headers = bearer(session);
  await request('Storage delete', url, { method: 'DELETE', headers }, 204);
  const missing = await request('Storage deleted file', url, { headers }, 404);
  await missing.body?.cancel();
  await ownedFiles(cfg, session, [id]);
}

function* mailBodies(part: MailPart): Generator<string> {
  for (const child of part.MIME?.Parts ?? []) yield* mailBodies(child);
  const encoding =
    part.Headers['Content-Transfer-Encoding']?.[0]?.toLowerCase();
  switch (encoding) {
    case 'base64':
      yield Buffer.from(part.Body, 'base64').toString('utf8');
      break;
    case 'quoted-printable':
      yield part.Body.replace(/=\r?\n/g, '').replace(
        /=([\da-f]{2})/gi,
        (_, hex: string) => String.fromCharCode(Number.parseInt(hex, 16)),
      );
      break;
    default:
      yield part.Body;
  }
}

async function checkPasswordReset(
  cfg: Config,
  account: Account,
  userId: string,
) {
  const redirectTo = 'http://localhost:3000';
  await authPost(cfg, '/user/password/reset', {
    email: account.email,
    options: { redirectTo },
  });
  const link = await eventually('the Auth reset email in Mailhog', async () => {
    const response = await request(
      'Mailhog search',
      `${cfg.mail}/api/v2/search?kind=to&query=${encodeURIComponent(account.email)}`,
    );
    const { items } = await json<{ items: MailMessage[] | null }>(
      response,
      'Mailhog search',
    );
    for (const message of items ?? []) {
      for (const part of [...(message.MIME?.Parts ?? []), message.Content]) {
        for (const body of mailBodies(part)) {
          for (const match of body.matchAll(/href="(https?:\/\/[^"<>]+)"/g)) {
            const candidate = credentialUrl(
              match[1].replaceAll('&amp;', '&'),
              'Mailhog link',
            );
            if (candidate.searchParams.get('type') === 'passwordReset')
              return candidate;
          }
        }
      }
    }
    return undefined;
  });
  expect(link.origin).toBe(cfg.auth);
  expect(link.pathname).toBe('/v1/verify');
  expect(link.searchParams.get('redirectTo')).toBe(redirectTo);
  const verification = await request('Auth reset verification', link, {}, 302);
  const location = credentialUrl(
    verification.headers.get('Location') ?? '',
    'Auth reset Location',
  );
  await verification.body?.cancel();
  expect(location.origin).toBe(redirectTo);
  expect(location.pathname).toBe('/');
  expect(location.searchParams.get('type')).toBe('passwordReset');
  const resetSession = await refresh(
    cfg,
    required(
      location.searchParams.get('refreshToken') ?? undefined,
      'reset refresh token',
    ),
  );
  expect(resetSession.user.id).toBe(userId);
  const password = randomBytes(24).toString('hex');
  await authPost(
    cfg,
    '/user/password',
    { newPassword: password },
    bearer(resetSession),
  );
  expect((await signIn(cfg, { ...account, password })).user.id).toBe(userId);
  return password;
}

async function checkRoutes(cfg: Config) {
  for (const path of ['/v1', '/v1/graphql']) {
    const { result, traced } = await graphql(
      cfg,
      '{ __typename }',
      cfg.admin,
      path,
    );
    expect(traced, path).toBe(true);
    expect(result).toEqual({ data: { __typename: 'query_root' } });
  }
  for (const path of ['/v1/version', '/graphql/v1/version']) {
    const version = await request('Hasura version', `${cfg.graphql}${path}`);
    expect(await json(version, 'Hasura version')).toEqual({
      server_type: 'ce',
      version: 'v2.46.0-ce',
    });
  }
  tracked(await metadata<Metadata>(cfg, EXPORT_METADATA), 'auth', 'users');
  const sql = await request(
    'Hasura SQL API',
    `${cfg.graphql}/v2/query`,
    post(
      {
        type: 'run_sql',
        args: {
          source: 'default',
          sql: 'SELECT 42 AS probe',
          read_only: true,
        },
      },
      cfg.admin,
    ),
  );
  expect(await json(sql, 'Hasura SQL API')).toEqual({
    result_type: 'TuplesOk',
    result: [['probe'], ['42']],
  });

  for (const path of [
    '/console',
    '/graphql/console',
    '/graphql/v1/graphql',
    '/graphql/v1alpha1/config',
    '/graphql/v1beta1/relay',
  ]) {
    const consolePage = await request(
      `console ${path}`,
      `${cfg.graphql}${path}`,
    );
    expect(consolePage.headers.get('Content-Type')).toMatch(/^text\/html\b/);
    expect(await consolePage.text()).toContain('window.__env');
  }
  const migration = await request(
    'CLI migrations',
    `${cfg.graphql}/apis/migrate?datasource=default`,
    { headers: cfg.admin },
  );
  expect(migration.headers.get('Content-Type')).toMatch(/^application\/json\b/);
  expect(await json(migration, 'CLI migrations')).toMatchObject({
    migrations: expect.any(Array),
    status: expect.any(Object),
  });

  const svg = await request(
    'Hasura console SVG',
    `${cfg.graphql}/console/assets/versioned/management.svg`,
  );
  expect(svg.headers.get('Content-Type')).toBe('image/svg+xml');
  expect(
    createHash('sha256')
      .update(Buffer.from(await svg.arrayBuffer()))
      .digest('hex'),
  ).toBe('93c0db56659ac0a7b458dd0cce6f8dc737fd6783609c9aa487ab24dc3c6e42d5');

  for (const path of ['/storage/healthz', '/storage/v1/version']) {
    const missing = await request(
      'Traefik removed Storage alias',
      `${cfg.storage}${path}`,
      {},
      404,
    );
    expect(await missing.text()).toBe('404 page not found\n');
  }
  for (const [origin, service, field] of [
    [cfg.auth, 'auth', 'version'],
    [cfg.storage, 'storage', 'buildVersion'],
  ]) {
    const location = '/v1/version?probe=slash';
    const redirect = await request(
      `${service} slash redirect`,
      `${origin}/v1/version/?probe=slash`,
      {},
      301,
    );
    expect(redirect.headers.get('Location')).toBe(location);
    await redirect.body?.cancel();
    const destination = await request(
      `${service} slash destination`,
      `${origin}${location}`,
    );
    expect(await json(destination, `${service} version`)).toHaveProperty(
      field,
      expect.any(String),
    );
  }
  const graphRedirect = await request(
    'GraphQL POST slash redirect',
    `${cfg.graphql}/v1/graphql/?probe=slash`,
    post({ query: '{ __typename }' }, cfg.admin),
    307,
  );
  const location = '/v1/graphql?probe=slash';
  expect(graphRedirect.headers.get('Location')).toBe(location);
  await graphRedirect.body?.cancel();
  const { result, traced } = await graphql(
    cfg,
    '{ __typename }',
    cfg.admin,
    location,
  );
  expect(traced).toBe(true);
  expect(result).toEqual({ data: { __typename: 'query_root' } });
}

async function checkCors(cfg: Config) {
  const preflight = (origin: string) =>
    request(
      'GraphQL CORS preflight',
      `${cfg.graphql}/v1/graphql`,
      {
        method: 'OPTIONS',
        headers: {
          Origin: origin,
          'Access-Control-Request-Method': 'POST',
          'Access-Control-Request-Headers': 'authorization,content-type',
        },
      },
      204,
    );
  const allowed = await preflight(cfg.origin);
  expect(allowed.headers.get('Access-Control-Allow-Origin')).toBe(cfg.origin);
  expect(allowed.headers.get('Access-Control-Allow-Methods')).toMatch(
    /\bPOST\b/,
  );
  expect(allowed.headers.get('Access-Control-Allow-Headers')).toMatch(
    /\bauthorization\b/i,
  );
  const denied = await preflight(`https://${randomUUID()}.invalid`);
  expect(denied.headers.get('Access-Control-Allow-Origin')).toBeNull();
}

async function checkCodecs(cfg: Config, session: Session, jpegId: string) {
  const encodings = [
    { format: 'jpeg', offset: 0, magic: 'ffd8ff' },
    { format: 'webp', offset: 8, magic: '57454250' },
    { format: 'avif', offset: 4, magic: '6674797061766966' },
    { format: 'heic', offset: 4, magic: '6674797068656963' },
  ];
  async function transform(
    id: string,
    format: string,
    width: number,
  ): Promise<ArrayBuffer> {
    const response = await request(
      `Storage ${format} transform`,
      `${cfg.storage}${filePath(id)}?w=${width}&f=${format}`,
      { headers: bearer(session) },
    );
    expect(response.headers.get('Content-Type')).toBe(`image/${format}`);
    return response.arrayBuffer();
  }
  for (const { format, offset, magic } of encodings) {
    const encoded = await transform(jpegId, format, 24);
    expect(
      Buffer.from(encoded)
        .subarray(offset, offset + magic.length / 2)
        .toString('hex'),
      format,
    ).toBe(magic);
    // Re-upload each encoded result and resize it again so Storage must decode actual pixels.
    const convertedId = await upload(
      cfg,
      session,
      new Uint8Array(encoded),
      `image/${format}`,
      `converted.${format}`,
    );
    const decoded = await transform(convertedId, 'jpeg', 12);
    expect(
      Buffer.from(decoded).subarray(0, 3).toString('hex'),
      `${format} decoded to JPEG`,
    ).toBe('ffd8ff');
  }
}

async function checkSubscription(cfg: Config, session: Session, id: string) {
  const socket = new WebSocket(
    `${cfg.graphql.replace(/^http:/, 'ws:')}/v1/graphql`,
    'graphql-transport-ws',
  );
  try {
    const next = await new Promise<unknown>((resolve, reject) => {
      const timeout = setTimeout(
        () => reject(new Error('Timed out waiting for subscription data')),
        10_000,
      );
      function fail(message: string) {
        clearTimeout(timeout);
        reject(new Error(message));
      }
      socket.addEventListener('error', () => fail('GraphQL WebSocket failed'), {
        once: true,
      });
      socket.addEventListener(
        'close',
        ({ code }) => fail(`GraphQL WebSocket closed before next (${code})`),
        { once: true },
      );
      const send = (body: object) => socket.send(JSON.stringify(body));
      socket.addEventListener('open', () => {
        if (socket.protocol !== 'graphql-transport-ws') {
          fail('GraphQL WebSocket did not negotiate graphql-transport-ws');
          return;
        }
        send({
          type: 'connection_init',
          payload: { headers: bearer(session) },
        });
      });
      let acknowledged = false;
      socket.addEventListener('message', ({ data }) => {
        try {
          const frame: { type: string; id?: string; payload?: unknown } =
            JSON.parse(data);
          if (frame.type === 'ping') {
            send({ type: 'pong', payload: frame.payload });
          } else if (frame.type === 'connection_ack' && !acknowledged) {
            acknowledged = true;
            send({
              id: 'ownership',
              type: 'subscribe',
              payload: {
                query: FILES_QUERY.replace('query ', 'subscription '),
                variables: { ids: [id] },
              },
            });
          } else if (
            frame.type === 'next' &&
            acknowledged &&
            frame.id === 'ownership'
          ) {
            clearTimeout(timeout);
            send({ type: 'complete', id: 'ownership' });
            resolve(frame.payload);
          } else {
            fail('GraphQL WebSocket returned an unexpected subscription frame');
          }
        } catch {
          fail('GraphQL WebSocket did not return a valid subscription frame');
        }
      });
    });
    expect(next).toEqual({
      data: { files: [{ id, uploadedByUserId: session.user.id }] },
    });
  } finally {
    socket.close();
  }
}

async function writeSeed(
  cfg: Config,
  account: Account,
  session: Session,
  fileId: string,
  bytes: Buffer,
) {
  const seed: Seed = {
    ...account,
    accessToken: session.accessToken,
    refreshToken: session.refreshToken,
    ...(await checkPresigned(cfg, session, fileId, bytes)),
    fileId,
    bytesBase64: bytes.toString('base64'),
  };
  if (cfg.mode === 'seed') await checkOriginalArtifacts(cfg, seed);
  await writeFile(cfg.seedPath, `${JSON.stringify(seed)}\n`, {
    flag: 'wx',
    mode: 0o600,
  });
}

async function waitForIngress(cfg: Config) {
  await eventually('Auth, Storage, and GraphQL ingress', async () => {
    try {
      await (
        await request('Auth health', `${cfg.auth}/healthz`)
      ).body?.cancel();
      await (
        await request('Storage version', `${cfg.storage}/v1/version`)
      ).body?.cancel();
      const { result, traced } = await graphql<{ __typename: string }>(
        cfg,
        '{ __typename }',
        cfg.admin,
      );
      if (cfg.mode === 'seed') {
        const exported = await metadata<Metadata>(cfg, EXPORT_METADATA);
        tracked(exported, 'auth', 'users');
        tracked(exported, 'storage', 'files');
        tracked(exported, 'storage', 'buckets');
      }

      return (cfg.mode === 'seed' || traced) &&
        result.data?.__typename === 'query_root' &&
        !result.errors
        ? true
        : undefined;
    } catch {
      return undefined;
    }
  });
}

async function seedOldStack(cfg: Config, bytes: Buffer<ArrayBuffer>) {
  await installStorageOwnershipFixture(cfg);
  const { result } = await graphql<{
    updateBucket: { downloadExpiration: number };
  }>(
    cfg,
    `mutation ExtendSeedDownload($seconds: Int!) {
      updateBucket(pk_columns: {id: "default"}, _set: {downloadExpiration: $seconds}) {
        downloadExpiration
      }
    }`,
    cfg.admin,
    '/v1/graphql',
    { seconds: SEED_DOWNLOAD_EXPIRY },
  );
  expect(
    !result.errors &&
      result.data?.updateBucket?.downloadExpiration === SEED_DOWNLOAD_EXPIRY,
    'old default bucket download expiry was extended',
  ).toBe(true);

  const { account, session } = await createAccount(cfg);
  const { exp } = tokenClaims(session.accessToken);
  if (typeof exp !== 'number' || exp <= Date.now() / 1_000 + 900) {
    throw new Error(
      'Extend AUTH_ACCESS_TOKEN_EXPIRES_IN on the old stack before seeding',
    );
  }
  const id = await upload(
    cfg,
    session,
    bytes,
    'image/jpeg',
    'upgrade-seed.jpg',
  );
  await writeSeed(cfg, account, session, id, bytes);
}

async function checkDirectListeners(cfg: Config, jpeg: Buffer<ArrayBuffer>) {
  if (!cfg.direct) return;
  const direct = { ...cfg, ...cfg.direct };
  const { session } = await createAccount(direct);
  const id = await upload(direct, session, jpeg, 'image/jpeg', 'direct.jpg');
  await ownedFiles(direct, session, [id], id);
  await checkPresigned(direct, session, id, jpeg);
  await deleteAndVerify(direct, session, id);
}

async function checkIngress(cfg: Config, jpeg: Buffer<ArrayBuffer>) {
  await installStorageOwnershipFixture(cfg);
  const first = await createAccount(cfg);
  const second = await createAccount(cfg);
  const firstId = await upload(
    cfg,
    first.session,
    jpeg,
    'image/jpeg',
    'first.jpg',
  );
  const secondId = await upload(
    cfg,
    second.session,
    jpeg,
    'image/jpeg',
    'second.jpg',
  );
  await ownedFiles(cfg, first.session, [firstId, secondId], firstId);
  await ownedFiles(cfg, second.session, [firstId, secondId], secondId);
  await checkPresigned(cfg, first.session, firstId, jpeg);
  const password = await checkPasswordReset(
    cfg,
    first.account,
    first.session.user.id,
  );
  await checkRoutes(cfg);
  if (cfg.mode !== 'upgrade') await checkCors(cfg);
  await checkCodecs(cfg, second.session, secondId);
  await checkSubscription(cfg, second.session, secondId);
  if (cfg.mode === 'fresh') {
    const account = { ...first.account, password };
    const session = await signIn(cfg, account);
    await writeSeed(cfg, account, session, firstId, jpeg);
  } else {
    await deleteAndVerify(
      cfg,
      await signIn(cfg, { ...first.account, password }),
      firstId,
    );
  }
  await deleteAndVerify(cfg, second.session, secondId);
}

describe.skipIf(process.env.NHOST_COMPOSE_LIVE !== '1')(
  'live Compose stack',
  () => {
    let cfg: Config;

    beforeAll(async () => {
      cfg = await loadConfig();
    });

    it(
      'checks the selected mode and exercises the service contracts',
      async () => {
        await waitForIngress(cfg);
        const jpeg = await readFile(
          new URL('fixtures/input.jpg', import.meta.url),
        );
        if (cfg.mode === 'seed') {
          await seedOldStack(cfg, jpeg);
          return;
        }
        if (cfg.mode === 'fresh') {
          checkFreshBootstrap();
        } else {
          const seed = await readSeed(cfg.seedPath);
          if (cfg.mode === 'upgrade') {
            await checkOriginalArtifacts(cfg, seed);
            const upgraded = await refresh(cfg, seed.refreshToken);
            await ownedFiles(cfg, upgraded, [seed.fileId], seed.fileId);
            await checkCors(cfg);
          } else {
            const existing = await signIn(cfg, seed);
            await ownedFiles(cfg, existing, [seed.fileId], seed.fileId);
            if (cfg.mode === 'issuer') return;
            await checkPresigned(
              cfg,
              existing,
              seed.fileId,
              Buffer.from(seed.bytesBase64, 'base64'),
            );
          }
        }

        await checkIngress(cfg, jpeg);
        await checkDirectListeners(cfg, jpeg);
      },
      TEST_TIMEOUT,
    );
  },
);
