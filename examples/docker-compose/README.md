# Nhost Docker Compose Example

This example demonstrates how to reproduce the Nhost stack using Docker Compose. It's based on our CLI implementation and provides a comprehensive demonstration environment for exploring Nhost's capabilities.

> **IMPORTANT**: This example is for demonstration purposes only. While it's a mostly complete representation of the Nhost stack, it includes development-friendly features that may not be suitable for production environments.

## Self-Hosting Notice

Please note:
- We don't officially support self-hosting without a support agreement (see [Nhost Pricing](https://nhost.io/pricing))
- This example is primarily for demonstration purposes
- Beyond fixes/updates to this example, support is community-provided
- Some dashboard options are greyed out as they relate to Nhost Cloud services (CI integration, configuration management, etc.)

## Available Endpoints

After starting the services, the following endpoints will be available:

| Service | URL | Description |
|---------|-----|-------------|
| Auth | http://local.auth.local.nhost.run/v1 | Authentication service |
| Dashboard | http://local.dashboard.local.nhost.run | Nhost dashboard |
| Database | postgres://local.db.local.nhost.run | PostgreSQL database |
| Functions | http://local.functions.local.nhost.run | Serverless functions |
| Hasura Console | http://local.graphql.local.nhost.run/console | GraphQL API management |
| GraphQL | http://local.graphql.local.nhost.run/v1/graphql | Constellation GraphQL endpoint |
| Mailhog | http://local.mailhog.local.nhost.run | Email testing tool (dev only) |
| Storage | http://local.storage.local.nhost.run/v1 | File storage service |

## How requests are routed

The `engine` container runs Auth, Storage, and Constellation on port `8000`. Traefik selects the service by public hostname and prepends `/auth`, `/storage`, or `/graphql` before forwarding to the engine. It sends `X-Nhost-Engine-Ingress: 1` so trailing-slash redirects use the public path. Compose checks `/auth/healthz` on the private port after the engine finishes starting all three services. Auth email links and Storage presigned URLs use the public addresses above.

Constellation executes GraphQL queries at `/v1/graphql` and the legacy `/v1`. It forwards Hasura endpoints such as `/v1/metadata` and `/v2/query` to the separate `graphql` container. Traefik sends `/v1/version` (including the `/graphql/v1/version` alias), `/api/`, and `/console/assets` directly to Hasura. It also sends `/v1alpha1` and `/v1beta1` paths directly to Hasura, including the console's `/v1alpha1/config` and `/v1alpha1/pg_dump` calls and the Relay endpoint `/v1beta1/relay`. These alpha and beta paths have no `/graphql/` aliases. Both version paths report Hasura's version while its router is available. Otherwise, Traefik returns HTTP `404` instead of falling back to Constellation or the Hasura CLI. The Hasura CLI container serves `/console` and `/apis/`.

## Configuration

- **GraphQL CORS:** Constellation defaults to `http://${DASHBOARD_URL}` and `http://localhost:3000` instead of Hasura's previous `*`. Set `GRAPHQL_CORS_ALLOWED_ORIGINS` to a comma-separated list of explicit browser origins for your apps. Routes sent directly to Hasura still use Hasura's CORS configuration.
- **Engine request limits.** The listener allows up to five seconds for request headers, capped by `CONSTELLATION_HTTP_READ_TIMEOUT`. It defaults to 120 seconds between requests on a keep-alive connection. Set `CONSTELLATION_HTTP_IDLE_TIMEOUT` to change the shared keep-alive limit. Constellation keeps its 30-second read limit and five-minute write limit. Its write budget starts after the request headers and includes time spent reading the body. Auth and Storage have no whole-request read or write limit. On shutdown the engine closes its listener, allows up to 25 seconds for active HTTP requests to finish, and reserves the final five seconds for cleanup. Each service releases its resources after its handlers and worker exit.
- **Traefik request limits:** `TRAEFIK_READ_TIMEOUT` defaults to `60s` and covers reading the entire incoming request at Traefik, including uploads. Increase it if large or slow uploads need more time. This limit is separate from the engine's limits.
- **Storage image workers:** `IMAGE_TRANSFORMER_WORKERS=0` uses twice `GOMAXPROCS`. Go accounts for the container's cgroup CPU quota, rounding fractional quotas up and normally using at least two threads if at least two CPUs are available. Set a positive worker count to override the default.
- **JWT issuer:** Auth defaults the token issuer (`iss`) to `http://${AUTH_URL}/v1`. To pick a different issuer, add an `issuer` field to the `JWT_SECRET` JSON object. The same configuration goes to Auth, Constellation, and Hasura.

While minor configuration can be done via the `.env` file, this Docker Compose setup is primarily for demonstration. For production use:

- Study and understand the Docker Compose configuration
- Adjust it to your specific requirements
- Pay special attention to security settings in the `.env` file and the Docker Compose configuration
- Consider removing development-only services like Mailhog and Hasura Console

## Demo

Keep the repository checkout intact: Compose builds the `engine` image from the repository root, using its Go module, vendored dependencies, and service sources.

```sh
git clone https://github.com/nhost/nhost
cd nhost/examples/docker-compose
cp .env.example .env
docker compose up --build -d --wait
```

`--wait` waits for Traefik to reach the intended backends on the public routes: Auth `/healthz`, Storage `/v1/version`, and Constellation `POST /v1/graphql`. The GraphQL probe sends no credentials. It checks for Constellation's trace header and either an introspection result or the specific response for fresh metadata without a public schema.

The probe doesn't verify MinIO reads or writes, the Hasura `/v1/version` route, or the Hasura CLI console and migration APIs. The console container has a separate listener check. To verify those routes, request `/console`, the `/apis/` route you need, and `/v1/version` on the GraphQL host separately.

After startup, a routing break that causes the probe to fail marks Traefik unhealthy only after 12 consecutive failures at 5-second intervals.

Run `docker compose ps` to inspect service health. You can use `docker compose -p <name>` to choose a different project name. Traefik discovers only containers from that project.

### Testing Individual Services

#### Postgres

```sh
psql postgres://postgres:postgres@local.db.local.nhost.run -c "SELECT VERSION();"
```

#### Auth

The version endpoint reports the engine build version. A successful signup returns the new user's session when email verification is disabled, as it is in `.env.example`.

```sh
curl --fail-with-body http://local.auth.local.nhost.run/v1/version

curl --fail-with-body -X POST http://local.auth.local.nhost.run/v1/signup/email-password \
  -H 'Content-Type: application/json' \
  -d '{"email":"email@acme.test","password":"example-password"}'
```

#### Storage

Use the multipart field `file[]`. A successful upload returns HTTP `201` with the file details in `processedFiles`.

```sh
curl --fail-with-body http://local.storage.local.nhost.run/v1/version

curl --fail-with-body -X POST http://local.storage.local.nhost.run/v1/files \
  -H 'X-Hasura-Admin-Secret: change-me' \
  -F 'file[]=@README.md'
```

#### GraphQL

After signup, query the users table through Constellation:

```sh
curl --fail-with-body -X POST http://local.graphql.local.nhost.run/v1/graphql \
  -H 'Content-Type: application/json' \
  -H 'X-Hasura-Admin-Secret: change-me' \
  -d '{"query":"query { users { id email } }"}'
```

#### Functions

```sh
curl --fail-with-body http://local.functions.local.nhost.run/v1/echo
```

## Upgrading

To upgrade from the example with separate Auth and Storage containers, keep the same Compose project name, `.env` credentials, and data volumes. Use `docker compose ls` to find the current project name if you don't know it. Don't copy `.env.example` over your existing configuration.

Before switching to the new version, stop the old services so the database and file storage backups agree. From the old example directory, set `COMPOSE_PROJECT_NAME` to your existing project name and choose a new backup directory outside the checkout. The archives contain database contents. Run the following and confirm it succeeds before continuing:

```sh
export COMPOSE_PROJECT_NAME=your-existing-project
(
  set -eu
  umask 077
  backup_dir="$HOME/nhost-compose-backup"
  mkdir "$backup_dir"
  docker compose stop
  for volume in pgdata minio mailhog; do
    name="${COMPOSE_PROJECT_NAME}_${volume}"
    docker volume inspect "$name" >/dev/null
    docker run --rm \
      --mount "type=volume,src=$name,dst=/data,readonly" \
      --mount "type=bind,src=$backup_dir,dst=/backup" \
      postgres:16 tar -C /data -cpf "/backup/$volume.tar" .
  done
)
```

Also keep a private copy of `.env`, any Compose overrides, and the bind-mounted `nhost/` directory outside the checkout. To restore, use the saved example version and configuration. With the stack stopped, create empty replacement volumes, then extract each archive with `tar -C /data -xpf /backup/<volume>.tar` using the same mounts as above, with `/data` writable and `/backup` read-only. Match the volume names to the project you are restoring into. Don't extract over live or nonempty volumes.

In the new version, update the existing `.env` before starting the engine:

- Add `AUTH_ENCRYPTION_KEY` if it's missing. Generate it once with `openssl rand -hex 32` and keep it alongside the other credentials. Use the key in `.env.example` only for a disposable demo. Keep the same key on subsequent runs so Auth can read data it encrypted.
- If you're upgrading from this example's Auth 0.40.2, add `"issuer":"hasura-auth"` to the existing `JWT_SECRET` JSON object. Keep the signing key unchanged. Without this field, Auth rejects pre-upgrade access tokens with HTTP `401` because the engine defaults to `http://${AUTH_URL}/v1`. For other deployments, use the [upgrade rehearsal](#rehearse-an-upgrade) to compare the old issuer with the new default and keep the old value if they differ.
- Set `GRAPHQL_CORS_ALLOWED_ORIGINS` to the comma-separated origins of the browser apps that use GraphQL. The new default allows only the dashboard and `http://localhost:3000`, not all origins. Include the scheme and any port, but no path.

From the upgraded example directory, with the existing project name still set, run:

```sh
docker compose up --build -d --wait --remove-orphans
```

`--remove-orphans` removes the old Auth and Storage containers so their Traefik routes don't compete with the engine routes. It doesn't remove named volumes. Don't use `docker compose down -v` during the upgrade.

Storage 0.7.2 presigned links keep working until they expire. The engine accepts the old `/presignedurl/content` path and issues new links with `/presignedurl/contents`.

## Static Compose checks

From the repository root, with Node.js 24, pnpm 12.3.4 (via Corepack), and Docker Compose v2 or later:

```sh
corepack pnpm --filter @nhost-examples/docker-compose install --frozen-lockfile
corepack pnpm --filter @nhost-examples/docker-compose run e2e test/docker-compose.test.ts
corepack pnpm --filter @nhost-examples/docker-compose run typecheck
```

The static tests render the Compose model using `.env.example`. They don't start containers or require a running stack.

## Live Compose checks

The live suite skips by default. Use the same prerequisites and install command as for the static checks. Start the example separately with `docker compose up --build -d --wait` and the `.env` settings for that stack. The tests use the public hosts on port 80. Only the fresh bootstrap check reads Hasura metadata directly and inspects the engine logs through Compose. The suite never starts, stops, or recreates containers.

Run from the repository root. Set `COMPOSE_PROJECT_NAME` to the stack's project name. Use disposable volumes: the suite replaces the `user` permissions on `storage.files` and `storage.buckets` and creates test accounts, emails, and files.

```sh
export COMPOSE_PROJECT_NAME=nhost-compose-test
export NHOST_COMPOSE_SEED=/absolute/path/to/private-directory/compose-seed.json

NHOST_COMPOSE_LIVE=1 NHOST_COMPOSE_LIVE_MODE=fresh \
  corepack pnpm --filter @nhost-examples/docker-compose run e2e test/live.test.ts

# After restarting the stack on the same volumes with the default issuer:
NHOST_COMPOSE_LIVE=1 NHOST_COMPOSE_LIVE_MODE=restart \
  corepack pnpm --filter @nhost-examples/docker-compose run e2e test/live.test.ts
```

Use empty volumes and a nonexistent manifest path for `fresh`. The suite writes a manifest for `restart` and `issuer` on those volumes. Keep it outside the checkout in a private directory: it contains a test password, access and refresh tokens, and a presigned URL. Don't print the manifest or commit it.

For `issuer`, recreate the engine against the populated volumes with an explicit `issuer` in `JWT_SECRET`. Pass the same issuer to the suite:

```sh
NHOST_COMPOSE_LIVE=1 NHOST_COMPOSE_LIVE_MODE=issuer \
  NHOST_COMPOSE_ISSUER=https://issuer.example.test \
  corepack pnpm --filter @nhost-examples/docker-compose run e2e test/live.test.ts
```

Without `NHOST_COMPOSE_ISSUER`, the expected issuer is `http://${AUTH_URL}/v1`. Issuer mode only signs in and checks the issuer and file ownership. To use it as a backend control after stopping Hasura separately, run it with the active issuer. On the GraphQL host, verify that `GET /v1/version` and `GET /graphql/v1/version` both return HTTP `404` and that `POST /v1/metadata` through Constellation returns HTTP `502`. Then restore Hasura and verify that both version paths return Hasura's `server_type` and `version` fields and that Traefik is ready. Run this control last.

### Test the engine listener directly

Add the loopback-only override when starting the current stack. Run the following from the repository root with `COMPOSE_PROJECT_NAME` set and `examples/docker-compose/.env` configured:

```sh
export NHOST_COMPOSE_DIRECT_PORT=18000
docker compose -f examples/docker-compose/docker-compose.yaml \
  -f examples/docker-compose/test/direct-listeners.yaml up --build -d --wait
```

If the port is in use, set `NHOST_COMPOSE_DIRECT_PORT` to a free port before starting Compose. `fresh`, `restart`, and `upgrade` test the same Auth, Storage, and GraphQL APIs through Traefik and directly on the published loopback port at `/auth`, `/storage`, and `/graphql`. Storage still issues the public presigned URL. The direct download uses the same signed path and query.

### Rehearse an upgrade

Use a disposable Docker environment with no existing `docker-compose` project or volumes. The previous example's Traefik filter requires that project name. It publishes ports 80 and 5432 by default. Run these commands from the repository root. Use a home directory under `/home` for the rehearsal files.

```sh
scratch=$(mktemp -d "$HOME/nhost-upgrade.XXXXXX")
(
  umask 022
  git archive fed982155 examples/docker-compose | tar -x -C "$scratch"
)
old="$scratch/examples/docker-compose"
cp "$old/.env.example" "$old/.env"
export COMPOSE_PROJECT_NAME=docker-compose
export NHOST_COMPOSE_SEED="$scratch/compose-seed.json"

cat > "$old/seed.override.yaml" <<'YAML'
services:
  auth:
    environment:
      AUTH_ACCESS_TOKEN_EXPIRES_IN: '86400'
  traefik:
    image: traefik:v3.6
YAML
```

The scratch directory is private. The extraction uses `umask 022` so container users can read the bind-mounted files. Postgres needs this access for its initialization scripts. The override gives Auth tokens one day and uses a Traefik version compatible with Docker 29.

Copy the old `.env` to `examples/docker-compose/.env` in the candidate checkout and keep it readable only by your user. Add `AUTH_ENCRYPTION_KEY` and configure `GRAPHQL_CORS_ALLOWED_ORIGINS` as described in [Upgrading](#upgrading). Build the candidate before seeding, so the original artifacts don't expire during a build:

```sh
docker compose -f examples/docker-compose/docker-compose.yaml build engine

docker compose -f "$old/docker-compose.yaml" -f "$old/seed.override.yaml" \
  up -d --wait

NHOST_COMPOSE_LIVE=1 NHOST_COMPOSE_LIVE_MODE=seed \
  NHOST_COMPOSE_ENV_FILE="$old/.env" \
  corepack pnpm --filter @nhost-examples/docker-compose run e2e test/live.test.ts
```

Seed mode checks the old Auth, Storage, and Hasura routes through Traefik. It installs the test permissions, extends the default bucket's download expiry to one day, and verifies the original access token and presigned URL before writing the private manifest.

To compare the old issuer with the engine default without printing any credentials, run:

```sh
node --env-file=examples/docker-compose/.env --input-type=module - <<'JS'
import { readFileSync } from 'node:fs';
const { accessToken } = JSON.parse(readFileSync(process.env.NHOST_COMPOSE_SEED, 'utf8'));
const { iss } = JSON.parse(Buffer.from(accessToken.split('.')[1], 'base64url'));
const expected = `http://${process.env.AUTH_URL}/v1`;
if (iss === expected) {
  console.log('Old issuer matches the engine default.');
} else {
  console.log('Keep the old issuer in JWT_SECRET:', JSON.stringify(iss));
}
JS
```

If the issuer differs, update `JWT_SECRET` and set `NHOST_COMPOSE_ISSUER` to the old issuer for the live suite (`hasura-auth` for Auth 0.40.2). Follow the backup steps in [Upgrading](#upgrading) from the old example directory, using both old Compose files when stopping the stack. From the repository root, start the prebuilt candidate on the same volumes. Include the direct-listener override and set `NHOST_COMPOSE_DIRECT_PORT` if you're also testing direct traffic:

```sh
docker compose -f examples/docker-compose/docker-compose.yaml \
  up --no-build -d --wait --remove-orphans

NHOST_COMPOSE_LIVE=1 NHOST_COMPOSE_LIVE_MODE=upgrade \
  corepack pnpm --filter @nhost-examples/docker-compose run e2e test/live.test.ts
```

Upgrade mode checks the original token through Auth, GraphQL, and Storage. It downloads the original URL without rewriting or signing it again and compares the file bytes. Only then does it refresh the session and check GraphQL CORS with the first configured origin. If an artifact expired or the refresh token was used, start a new rehearsal on empty volumes. Remove the disposable stack, volumes, and private rehearsal files when finished.

## Production Considerations

This example showcases most Nhost features but includes development-only components like:
- Mailhog for email testing
- Hasura Console for GraphQL schema management

For production deployments:
- Remove development-only services
- Configure proper authentication secrets
- Set up proper database credentials
- Implement proper SSL/TLS termination
- Configure appropriate resource limits
- Implement proper backup strategies

## Support

For official support with self-hosting, please see our [pricing page](https://nhost.io/pricing) for support agreements. Community support is available through our [Discord](https://discord.com/invite/9V7Qb2U) and [GitHub discussions](https://github.com/nhost/nhost/discussions).
