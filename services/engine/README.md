# Nhost Engine

Nhost Engine runs Auth, Storage, and Constellation on one HTTP listener.

## Configuration

Run `nhost-engine serve`. The command accepts these engine settings:

| Flag | Environment variable | Default |
| --- | --- | --- |
| `--bind` | `ENGINE_BIND` | `:8000` |
| `--debug` | `ENGINE_DEBUG` | `false` |
| `--shutdown-timeout` | `ENGINE_SHUTDOWN_TIMEOUT` | `30s` |
| `--shutdown-cleanup-reserve` | `ENGINE_SHUTDOWN_CLEANUP_RESERVE` | `5s` |
| `--metrics` | `ENGINE_METRICS_ENABLED` | `false` |

Set these shared values through the environment only. The engine ignores their standalone equivalents.

| Environment variable | Default | Replaces |
| --- | --- | --- |
| `ENGINE_ADMIN_SECRET` | Required, nonempty | `HASURA_GRAPHQL_ADMIN_SECRET`, `CONSTELLATION_ADMIN_SECRET` |
| `ENGINE_HASURA_URL` | Required | `HASURA_GRAPHQL_GRAPHQL_URL`, `HASURA_ENDPOINT` |
| `ENGINE_HTTP_READ_TIMEOUT` | `30s` | `CONSTELLATION_HTTP_READ_TIMEOUT` |
| `ENGINE_HTTP_WRITE_TIMEOUT` | `5m` | `CONSTELLATION_HTTP_WRITE_TIMEOUT` |
| `ENGINE_HTTP_IDLE_TIMEOUT` | `120s` | `CONSTELLATION_HTTP_IDLE_TIMEOUT` |

Set `ENGINE_HASURA_URL` to an HTTP or HTTPS origin such as `http://hasura:8080`. A trailing slash is optional. Auth and Storage use `/v1/graphql` for queries and `/v1/metadata` for startup updates. Constellation proxies unhandled requests to that origin. Set `CONSTELLATION_HASURA_UPSTREAM_URL` to another URL to override the proxy destination or to an empty string to disable the proxy.

All three timeouts must be positive. The header timeout is the shorter of the read timeout and 5 seconds. The header and idle timeouts apply to every service. Only Constellation, `/healthz`, and `/metrics` keep read and write deadlines after the headers arrive.

The engine accepts no service flags. Use these environment variables for service settings. The engine ignores the names it replaces. Required values must be nonempty.

| Engine variable | Standalone variable | Requirement |
| --- | --- | --- |
| `AUTH_DATABASE_URL` | `POSTGRES_CONNECTION`, then `HASURA_GRAPHQL_DATABASE_URL` | Required for the connection pool |
| `AUTH_MIGRATIONS_DATABASE_URL` | `POSTGRES_MIGRATIONS_CONNECTION` | Required, no fallback to the pool URL |
| `AUTH_JWT_SECRET` | `HASURA_GRAPHQL_JWT_SECRET` | Required for signing |
| `AUTH_ENCRYPTION_KEY` | Same | Required |
| Other `AUTH_*` settings | Same, including aliases | Unchanged |
| `STORAGE_MIGRATIONS_DATABASE_URL` | `POSTGRES_MIGRATIONS_SOURCE` | Required |
| `STORAGE_<name>` | `<name>` for other Storage settings except those listed below | Unchanged |
| `CONSTELLATION_JWT_SECRET` | Same | Required for verification |
| `CONSTELLATION_HASURA_UPSTREAM_URL` | Same | Optional, defaults to `ENGINE_HASURA_URL` |
| Other `CONSTELLATION_*` settings | Same | Unchanged |

The engine ignores these three Storage variables, but metadata can still read them. Use `ENGINE_HASURA_URL` instead of `STORAGE_HASURA_ENDPOINT`, `ENGINE_ADMIN_SECRET` instead of `STORAGE_HASURA_GRAPHQL_ADMIN_SECRET`, and `STORAGE_MIGRATIONS_DATABASE_URL` instead of `STORAGE_POSTGRES_MIGRATIONS_SOURCE`.

Use `ENGINE_BIND` for the shared listener and `ENGINE_DEBUG` for debug logging. The engine ignores these per-service listener, logging, and profiling settings:

- Auth: `AUTH_PORT`, `AUTH_DEBUG`, `AUTH_LOG_FORMAT_TEXT`
- Storage: `STORAGE_BIND`, `STORAGE_DEBUG`, `STORAGE_LOG_FORMAT_TEXT`, `STORAGE_BIND_PPROF`
- Constellation: `CONSTELLATION_BIND_ADDRESS`, `CONSTELLATION_DEBUG`, `CONSTELLATION_LOG_FORMAT_TEXT`, `CONSTELLATION_PROFILE_ADDRESS`

The engine writes JSON logs to stdout and tags service logs with `service`. Native library warnings and crash reports go to stderr.

With `URFAVE_CLI_TRACING=on`, the CLI library writes setting values, including credentials, to stderr. Tracing is off by default and also affects the standalone services. Leave it off wherever you use real credentials.

## Metadata and environment variables

Before starting any service, the engine removes its own settings and the variables that supplied service settings from the process environment. Constellation metadata can't read them on initial load or reload. This includes globals that supply settings, such as `AUTH_CLIENT_URL`. Standalone Constellation doesn't remove any variables.

Metadata can still read every other variable, including `NHOST_ADMIN_SECRET`, `HASURA_GRAPHQL_DATABASE_URL`, `NHOST_GRAPHQL_DATABASE_URL`, `NHOST_JWT_SECRET`, `AWS_*`, ignored old names, and unused aliases. This version of Auth ignores `AUTH_PROVIDER_OIDC`, so metadata can read any client secrets it contains.

**Cloud rollout (R1):** Don't enable the engine in the cloud for projects with untrusted metadata until you address the remaining shared aliases.

## Routes

The engine mounts Auth at `/auth`, Storage at `/storage`, and Constellation at `/graphql`. Set public URLs separately, including `AUTH_SERVER_URL` for Auth and `STORAGE_PUBLIC_URL` for Storage. The mounts don't change those URLs.

At ingress, prepend the service mount to the public request path and set `X-Nhost-Engine-Ingress: 1`. For example, forward `/v1/graphql` to `/graphql/v1/graphql`. See the [Traefik example](test/integration/traefik.yaml).

Inside the cluster, use `http://hasura-auth-service:4000` or `http://hasura-storage-service:5000` with the same paths as the standalone services. Point both Kubernetes Services at the engine's listener port (`ENGINE_BIND` defaults to `:8000`). The engine accepts `name`, `name.namespace`, `name.namespace.svc`, and `name.namespace.svc.<cluster-domain>` for either service. Matching ignores case and accepts any cluster domain. A trailing dot and a port are optional. For example, `hasura-auth-service.app.svc.cluster.local.:4000` selects Auth. The engine selects the service from the `Host` header, which standalone Auth and Storage ignore. The header doesn't authenticate the caller.

On these private hosts, every path goes to the selected service. `/healthz` checks that service and `/metrics` returns `404`. The engine adds the mount and marker unless the request already has both. In that case it keeps the existing mount, even if it selects a different service.

Before you point the Services at the engine, check any reverse proxies that use these addresses. Each proxy must send the private name as `Host` upstream, not its client's host. With any other host, including the Service's cluster IP, API paths without a mount, such as `/v1/version`, return `404`. `/healthz` can still return `200` because it checks the engine instead, and `/metrics` serves the engine's metrics when enabled.

Standalone Auth and Storage use `X-Forwarded-Prefix` in redirects that remove an extra trailing slash. The engine ignores the header, even on private hosts. If your proxy strips a path prefix and sends this header, configure it to restore the prefix in `Location` for these redirects. Stop sending the header so the proxy and the standalone service don't both add the prefix.

On private hosts and through public ingress, redirects that remove a trailing slash omit the mount. Direct requests to mounted paths on other hosts keep the mount.

To avoid redirect loops, the engine keeps the mount when a redirect resolves to the service root. With `STORAGE_API_ROOT_PREFIX=/`, `/files/%2e%2e/` redirects to `/storage` instead of `/`, and both paths return `404`.

With `CONSTELLATION_ENABLE_PLAYGROUND=true`, open the playground at `/` on the public GraphQL host or `/graphql/` on the engine. The playground uses `/v1/graphql` for queries and subscriptions through ingress and `/graphql/v1/graphql` for direct requests.

Use unique subscription operation IDs across WebSocket connections until Constellation fixes [nhost/nhost#5169](https://github.com/nhost/nhost/issues/5169).

For engine health and metrics, use the pod IP. `GET /healthz` returns `200` with `ok` while serving and `503` while draining. It checks only the listener, not service dependencies. There's no `/readyz` endpoint.

## Metrics

Set `ENGINE_METRICS_ENABLED=true` to expose Prometheus metrics at `GET /metrics` on the shared listener. All three families have one application label, `embedded_service` (`auth`, `storage`, or `constellation`):

- `nhost_engine_http_requests_total` counts requests, including upgrade attempts.
- `nhost_engine_http_requests_in_flight` includes open WebSockets until they close.
- `nhost_engine_http_request_duration_seconds` records handler latency except for upgrade attempts.

Requests that the engine rejects with `503` during drain never reach the counters, gauge, or histogram.

> Keep `/metrics` off public ingress. The engine returns `404` for any request to that endpoint with the ingress header, but the marker provides no authentication. `/graphql/metrics` reaches the Hasura fallback when configured, not the engine metrics endpoint.

## Shutdown

Set the container's termination grace period longer than the total shutdown timeout. By default, the engine reserves 5 of its 30 seconds for cleanup, leaving up to 25 seconds for HTTP requests to drain. The reserve must be nonnegative and less than the timeout. Constellation closes WebSockets with code `1001` (going away). The engine can cut off long uploads when the drain deadline expires.

## Image

`nhost/engine:<version>` runs as UID and GID `65532` with entrypoint `/bin/nhost-engine` and default command `serve`. The image has no shell. Use an exec health check such as `["CMD", "wget", "-q", "-O", "/dev/null", "http://127.0.0.1:8000/healthz"]`. Keep `/tmp` writable for multipart uploads, including when you override the UID.

The image includes Auth's bundled email templates at `/share/email-templates`, as the standalone Auth image does. Templates mounted at `AUTH_EMAIL_TEMPLATES_PATH` (default `/app/email-templates`) take precedence.

## Build and test

From the repository root, build the native image with Nix, load it into Docker, and run the codec smoke test:

```sh
make -C services/engine build-docker-image DOCKER_IMAGE_NAME=nhost/engine
services/engine/test/codec-smoke.sh nhost/engine:0.0.0-dev
```

The integration suite uses Go and Docker Compose. Run it against the local build, or skip Nix and set `ENGINE_IMAGE` to a published tag or digest instead:

```sh
make -C services/engine integration ENGINE_IMAGE=nhost/engine:0.0.0-dev
```

Two checks skip by default:

- For the migration round trip, set `AUTH_IMAGE`, `STORAGE_IMAGE`, and `CONSTELLATION_IMAGE` to standalone images with the same migration targets as the engine, such as images built from the same revision. Set `ENGINE_INTEGRATION_ROUNDTRIP_REQUIRED=1` to fail if any image setting is missing.
- For the SDK smoke test, install Node.js and set `NHOST_JS_DIST` to the absolute path of the built `@nhost/nhost-js` distribution, such as `$PWD/packages/nhost-js/dist`. Set `ENGINE_INTEGRATION_SDK_REQUIRED=1` to fail if the path is missing.

## Migrations

The engine applies the same Auth and Storage migration bundles, through the same `pgmigrate` implementation, as the standalone services built from the same revision. Switching between the engine and standalone services with the same migration targets runs no migration SQL. Otherwise, Nhost's existing migration behavior applies, as it does when you change a standalone service version.

Before switching a project, verify that the standalone Auth and Storage versions you switch between are compatible with the engine build. Routing traffic back doesn't undo migrations.
