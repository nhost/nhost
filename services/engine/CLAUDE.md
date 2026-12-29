# Nhost Engine

Read the root `CLAUDE.md` and `.claude/docs/go-design-rules.md` first. See the [README](README.md) for the operating contract.

## Structure

- `main.go` and `serve.go` define the CLI, load service settings, and mount service handlers on the shared listener.
- `private.go` mounts requests to the private Auth and Storage hosts.
- `redirect.go` adjusts trailing-slash redirects for ingress and private hosts.
- `httpmetrics/` records per-service Prometheus metrics.
- `project.nix` builds the binary and image. `test/codec-smoke.sh` checks the image and codecs. `test/integration/` runs live contracts with Docker Compose.

## Commands

Run from the repository root:

```sh
make -C services/engine check
make -C services/engine build-docker-image DOCKER_IMAGE_NAME=nhost/engine
make -C services/engine integration ENGINE_IMAGE=nhost/engine:0.0.0-dev
```

## Invariants

- Mount service handlers directly on one listener. Don't add an engine proxy, a process supervisor, or per-service ports.
- `BeforeRouting` changes requests in place so `net/http` can remove multipart files. `X-Nhost-Engine-Ingress: 1` means ingress or the engine added the mount. It doesn't mean the request came from a public host.
- Remove engine settings and the variables that supplied service settings only after all loaders succeed and before building any service. Metadata still sees unused aliases, ignored old names, `AUTH_PROVIDER_OIDC`, `NHOST_ADMIN_SECRET`, `HASURA_GRAPHQL_DATABASE_URL`, `NHOST_GRAPHQL_DATABASE_URL`, `NHOST_JWT_SECRET`, `AWS_*`, and other unused variables.
- When a loader skips a new flag, add its environment variable to the list of ignored settings in `TestEngineHidesServiceSettings` and the [README](README.md).
- Cloud rollout (R1): Don't enable the engine in the cloud for projects with untrusted metadata until you address the remaining shared aliases.
- Keep `internal/lib/serve` generic. Put engine metrics in `services/engine` and apply them through `engineRoute`. Metrics middleware must never wrap `http.ResponseWriter`.
- Embed the Auth and Storage migration bundles unchanged. The engine adds no migrations or runtime migration checks.
- Give subscriptions unique operation IDs across connections until [nhost/nhost#5169](https://github.com/nhost/nhost/issues/5169) closes.
