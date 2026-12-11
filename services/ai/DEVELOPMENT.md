# Development

The AI service uses the Nhost monorepo's [Nix](https://nixos.org) flake for a reproducible development environment. From `services/ai`, run `make develop`; from the repository root, run `nix develop .#ai`.

## Testing your changes

From `services/ai`:

1. Export `AGENT_PROVIDERS` to [test agents](README.md#agent-provider-configuration), or
   `OPENAI_API_KEY` to test auto-embeddings with OpenAI. Neither is required to start the
   development stack.
2. Run `make dev-env-up` to build the local `ai:0.0.0-dev` image and start it with its dependencies.
   AI listens at `http://localhost:8090`; Hasura listens at `http://localhost:8080/v1/graphql`.
3. Run `go test ./...` for the regular Go tests and `make check` for the full check, including
   PostgreSQL integration tests and verification of generated code.
4. Run `make dev-env-down` when finished. This deletes the local Compose database volume.

Go dependencies belong in the repository root `go.mod` and `vendor/`. After changing dependencies, run `go mod tidy` and `go mod vendor` from the repository root.

## Hasura client generation

Generate the Hasura client only against the migrated live development schema. The generator uses
the local Hasura endpoint in [`gqlgenc.yml`](gqlgenc.yml).

1. If your change adds new source or migration files, mark them with `git add -N <paths>` (or stage
   them) so the Nix Git flake includes them.
2. Run `make dev-env-down` to remove the old development volume. This reset is for disposable
   local data only. Then run `make dev-env-up` and wait for the service to apply the PostgreSQL
   migrations and Hasura metadata.
3. Check that the live database and Hasura schema reflect your changes. For agent schema changes,
   confirm that `ai.agents.provider` is a text column exposed as `String!` on `aiAgents` and that
   there is no provider lookup table or query.
4. From `services/ai` inside the dev shell, run `GOEXPERIMENT= go generate .`. Review the changes to
   `hasura/client_gen.go` and `hasura/models_gen.go`, then repeat generation and confirm that it
   produces no further changes. Do not edit the generated files by hand.
