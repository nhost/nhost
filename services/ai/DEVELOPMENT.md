# Development

The AI service uses the Nhost monorepo's [Nix](https://nixos.org) flake for a reproducible development environment. From `services/ai`, run `make develop`; from the repository root, run `nix develop .#ai`.

## Testing your changes

From `services/ai`:

1. Start the development environment with `make dev-env-up`. This builds the local `ai:0.0.0-dev` image and starts its dependencies.
2. Run the service checks with `make check`.
3. Stop the environment with `make dev-env-down` when finished.

Go dependencies belong in the repository root `go.mod` and `vendor/`. After changing dependencies, run `go mod tidy` and `go mod vendor` from the repository root.

## Knowledge permission tests

Use a disposable local `ai-dev` stack. Run `make dev-env-up-short` for PostgreSQL and Hasura without the AI service. From `services/ai` in the AI shell, run:

```bash
AI_KNOWLEDGE_TEST_REQUIRED=1 go test -tags=integration -run 'TestKnowledge(AgentParity|Pins)' ./...
```

The fixtures create temporary databases, Hasura sources, and JWT roles. They serialize metadata edits across test packages. The scripted agent checks fresh pins after writes and approvals without an external model or embedding provider.

## Hasura client generation

Generate the Hasura client only against a clean, migrated live development schema. Nix's Git-flake source excludes new untracked files, so mark new source and migration files with `git add -N <paths>` (or stage them) before building the image.
