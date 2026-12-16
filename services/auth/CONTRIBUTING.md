# Developer Guide

## Requirements

We use nix to manage the development environment, the build process and for running tests.

### With Nix (Recommended)

Run `nix develop \#auth` to get a complete development environment.

### Without Nix

Check `project.nix` (checkDeps, buildInputs, buildNativeInputs) for manual dependency installation. Alternatively, you can run `make nixops-container-env` in the root of the repository to enter a Docker container with nix and all dependencies pre-installed (note it is a large image).

## Development Workflow

### Running Tests

**With Nix:**
```bash
make dev-env-up
make check
```

**Without Nix:**
```bash
# Start development environment
make dev-env-up

# Lint OpenAPI spec
vacuum lint \
  -dqb -n info \
  --ruleset vacuum.yaml \
  docs/openapi.yaml

# Generate code
go generate ./...

# Lint Go code
golangci-lint run ./...

# Run tests
go test -v ./...

# Run e2e tests
bun install
bun test
```

The Dex OIDC integration suite uses the same HTTPS issuer and callback URLs
inside Compose and in the host-side Bun process. Run it on a Linux host with
direct access to the Compose bridge subnet (`10.233.0.0/24`); the default
Docker Desktop and rootless networks do not expose that subnet to the host.
The tests use this branch's JS SDK, not a published release. Outside Nix,
build the SDK in `packages/nhost-js` with `pnpm build` before installing the
Auth test dependencies. With the stack running, run `bun test --env-file .env.example test/routes/oidc`
from this directory. The suite trusts the fixture CA for its own requests;
never install that CA in your system trust store.

### Formatting

Format code before committing:
```bash
golines -w --base-formatter=gofumpt .
```

## Building

### Local Build

Build the project (output in `./result`):
```bash
make build
```

### Docker Image

Build and import Docker image with skopeo:
```bash
make build-docker-image
```

If you run the command above inside the dockerized nixops-container-env and you get an error like:

```
FATA[0000] writing blob: io: read/write on closed pipe
```

then you need to run the following command outside of the container (needs skopeo installed on the host):

```bash
cd cli
make build-docker-image-import-bare
```
