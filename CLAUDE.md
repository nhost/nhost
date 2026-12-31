# Project Overview

Hybrid Go + TypeScript monorepo containing Nhost's open-source services, SDK, CLI, dashboard, and documentation. Uses Nix for Go builds and pnpm + Turbo for JS/TS workspaces.

**Important**: Each project may have its own `CLAUDE.md` with project-specific context. Always load the relevant project's `CLAUDE.md` when working on that project.

## Structure

### Go Services (`services/`)

- `services/ai` - AI service providing auto-embeddings (OpenAI, Gemini, or OpenAI-compatible servers) and multi-provider agents through OpenAI Chat Completions, OpenAI Responses, Anthropic Messages, and Google Gemini adapters with SSE streaming. HTTP/webhook API only; agent and configuration data is exposed through Hasura, not a service-owned GraphQL schema
- `services/auth` - JWT-based authentication service with OAuth2/OIDC support, email/SMS verification, WebAuthn. Uses OpenAPI (oapi-codegen), sqlc for DB queries, and gomock for testing
- `services/constellation` - GraphQL engine that turns relational databases (PostgreSQL, SQLite) into a role-based GraphQL API. Near-drop-in replacement for Hasura Community Edition: Hasura-compatible metadata, schema generation, queries/mutations/subscriptions, remote schemas, and cross-source remote relationships
- `services/functions` - Node.js development runtime for serverless functions with Express, esbuild bundling, and hot-reload. Local dev simulation only, not a production service
- `services/mcp` - MCP (Model Context Protocol) server exposing a Hasura GraphQL endpoint to AI assistants. OAuth2/OIDC auth with JWT forwarding to the upstream GraphQL endpoint
- `services/postgres` - PostgreSQL Docker image with the extensions and plugins used by Nhost projects (not a Go service; image config and tests only)
- `services/storage` - S3-compatible file storage with virus scanning (ClamAV), metadata management, and image transformation

### CLI (`cli/`)

- Go-based CLI for local development (`nhost dev`), project management, deployments, secrets, and MCP server

### Shared Libraries (`internal/lib/`)

- `internal/lib/oapi` - shared OpenAPI middleware and utilities
- `internal/lib/serve` - runs standalone and combined services on one HTTP server. On shutdown, services drain independently under a shared budget. Each service waits for its handlers, stops its worker, and closes its resources.
- `internal/lib/graphqlschema` - GraphQL introspection, description search, and depth-limited SDL for the CLI, MCP, and AI agents
- `internal/lib/clidocs` - CLI documentation generation
- `internal/lib/pgmigrate` - target-oriented PostgreSQL migrations with immutable database-backed SQL catalogs
- `internal/lib/syncmap` - typed generic map safe for concurrent use

### Dashboard (`dashboard/`)

- Next.js admin UI for managing Nhost projects. React 19, TypeScript, TanStack Query, Apollo Client, Tailwind CSS, Shadcn/Radix components

### JavaScript SDK (`packages/nhost-js/`)

- Client SDK providing auth, storage, GraphQL, and functions helpers. Builds to ESM, CJS, and UMD

### Swift SDK (`packages/nhost-swift/`)

- SwiftPM package exposing module `Nhost`; Auth/Storage REST clients are generated from OpenAPI, while runtime, middleware, sessions, GraphQL, Functions, and top-level client APIs are hand-written. Standard checks run through Nix; supplementary Apple CI covers Keychain and destination builds.

### Documentation (`docs/`)

- Astro-based documentation site

### Landing (`landing/`)

- Next.js site for nhost.io, including the blog: MDX posts under `landing/src/pages/blog/`

### Examples (`examples/`)

- `examples/demos/` - feature demonstrations
- `examples/guides/` - learning guides (React Query, Apollo, CodeGen)
- `examples/quickstarts/` - quick setup examples (Next.js, React, React Native)
- `examples/tutorials/` - full tutorials (Next.js, Vue, React Native)
- `examples/docker-compose/` - self-hosting reference

### Templates (`templates/`)

- `templates/nextjs/` - Next.js starter with server-side Nhost auth. A standalone app with its own lockfile, outside the root pnpm workspace, so it builds exactly as a scaffolded copy does
- `templates/react/` - Vite + React Router port of the Next.js starter, with the session held by the SDK browser client. Same layout, features, tests and backend; its README lists what differs from the Next.js starter. Standalone like `templates/nextjs/`
- `templates/react-native/` - Expo Router starter for iOS and Android with the same features, session in SecureStore and PKCE links, standalone like `templates/nextjs/`. Every file under `frontend/src/app/` is a route, so that folder holds only one-line re-exports of screens in `frontend/src/screens/`; helpers and tests live elsewhere. SecureStore keys must come from the fixed set in `frontend/src/lib/deviceStore.ts`, since SecureStore cannot list keys and the reinstall wipe clears only those. A test that passes locally but fails in the Nix check with `Cannot find module` relies on a package pnpm hoisted into `node_modules/.pnpm/node_modules`: declare it (`NODE_PATH=/nonexistent node node_modules/jest/bin/jest.js` reproduces the failure)
- `templates/svelte/` - SvelteKit starter with server-side Nhost auth, the same app as `templates/nextjs/` on a server hook and remote functions. Standalone in the same way
- `templates/vue/` - Vite + Vue Router port of the React starter, with the session held by the SDK browser client and routes from Vue Router's file-based routing. Same layout, features, tests and backend; its README lists what differs from the Next.js and React starters. Standalone like `templates/nextjs/`
- `templates/project.nix` and `templates/Makefile` - lint, typecheck, test and build every template in CI (`templates_checks.yaml`); they live outside each template so scaffolded copies stay clean. A new template is added to the `templates` list in `templates/project.nix` (with its own `typecheck` command if it is not `tsc --noEmit`), and its `.secrets.example` needs a line in `tools/betterleaks/.betterleaksignore`
- `templates/biome.json` - the one Biome config for every template, run with the Nix-pinned Biome by the check and by `make -C templates lint` and `make -C templates format`. It extends the root `biome.json` (`"extends": "//"`) and adds only what the templates need, including turning back on the four rules the root config turns off for `.svelte` and `.vue` files. Templates ship without a linter or formatter, so none adds a `biome.json`, a Biome dependency or `lint`/`format` scripts. A per-file rule override lists each file by its template path (`nextjs/frontend/src/...`), never with `**/`. `html.experimentalFullSupportEnabled` stays top level, as Biome ignores it in an override, while the HTML formatter is on only for `.vue` files so other templates' HTML and SVG files keep their formatting

### Build System (`build/`)

- `build/makefiles/general.makefile` - shared Makefile targets (help, develop, check, build, build-docker-image, dev-env-up/down)
- `build/makefiles/release.makefile` - release targets
- `build/configs/` - shared build configurations

### Tools (`tools/`)

- `tools/betterleaks` - secret-scanning configuration, ignore list and per-rule tests, plus a wrapper that bakes them into the pinned `betterleaks` build from `nixops/overlays/go.nix`
- `tools/codegen` - code generation utilities
- `tools/configdocs` - Go generator for the `nhost.toml` configuration reference, checked and built through its own Nix project
- `tools/ghactivity` - `gh` CLI extension (binary `gh-activity`, invoked as `gh activity ...`) that builds a markdown stand-up report of a user's GitHub PR/issue activity in an org over a time window
- `tools/govulncheck-wrapper` - wrapper around `govulncheck` for the monorepo's vulnerability scanning workflow
- `tools/vale` - Nix check for the shared Vale styles in `.vale/`: runs their rule fixtures and lints repository Markdown (READMEs, contributor guides, `CLAUDE.md` files) with the root `.vale.ini`; `make -C tools/vale spellcheck` spell-checks all tracked Markdown with `typos` and the root `.typos.toml`

## Development Environment

- Go services use Nix dev shells. Enter with: `nix develop .\#<project-name>` (e.g., `nix develop .\#auth`)
- Each service has a `project.nix` and a `Makefile` that includes `build/makefiles/general.makefile`
- Common Makefile targets: `make help`, `make develop`, `make check`, `make build`, `make build-docker-image`, `make dev-env-up`, `make dev-env-down`
- JS/TS packages use pnpm 12.29.0 (not npm or yarn) with Turbo for orchestration
- Node >= 22 required
- Swift Nix support uses the pinned Swift.org toolchain in `nixops/overlays/swift.nix`; its XCTest path deliberately hides Swift Testing cross-import overlays because the official Linux 6.2.1 textual overlay does not rebuild reliably in Nix's non-FHS include layout.
- SwiftPM writes manifest/module caches under `HOME`; Nix Swift derivations must set `HOME=$(mktemp -d)` before `swift build`/`swift test`/package builds so sandboxed builds do not try to write `/homeless-shelter`.

## Code Standards

Authoritative design rules live in `.claude/docs/`. Load the one that matches the file you are touching before writing or reviewing code:

- **Go** — `.claude/docs/go-design-rules.md`. Covers placement, package invariants, local correctness, the mandatory `golines` / `golangci-lint --fix ./...` post-change checks, and the module-wide constraints (Go 1.27.0, single `go.mod` at root, generated-file globs, `exhaustruct` policy, `export_test.go` ban).
- **TypeScript / JavaScript** — `.claude/docs/javascript-design-rules.md`. Repo-wide rules plus separate sections for **Dashboard (React/Next.js)** and **SDK & Node**, including the dashboard's mandatory `pnpm check:changed` post-change check. Tooling: `pnpm` (never `npm`/`yarn`), Biome, Turbo, Node ≥ 22.
- **Prose (Markdown and MDX)** — Vale, from `.vale/styles/` at the repository root, shared by three configs: `docs/.vale.ini` for the docs site, `landing/.vale.ini` for the blog, and the root `.vale.ini` for every other tracked Markdown file not listed in `.vale/markdown.ignore`. The `Nhost` style runs everywhere, `NhostBlog` on the blog only. Error-level alerts fail the `docs`, `landing` and `vale` Nix checks. Spelling is checked by `typos` (`.vale/spellcheck.sh`), not `Vale.Spelling`. Commands, severity tiers with their measured counts, and the fixture harness (`.vale/test.sh`) are in `.vale/README.md`. A rule's tier moves only on a measured count, and a change under `.vale/styles/` moves every destination.

### Prose checks after editing Markdown

After creating or editing any `*.md` or `*.mdx` file, run the target for its location from the repository root before committing:

- docs pages (`docs/src/content/docs/`): `make -C docs lint-prose-changed`
- blog posts (`landing/src/pages/blog/`): `make -C landing/blog lint-prose-changed`
- any other Markdown: `make -C tools/vale lint-prose-changed`

Each lints the files changed against `main` with the right `.vale.ini`, inside the dev shell that provides `vale`; uncommitted and untracked files count as changed. Fix every error. Fix warnings in the text you added or changed, but leave warnings elsewhere in the file alone: many pages predate the rules and carry warnings that a dedicated sweep will clear. CI fails only on errors, so these targets are the only place warnings surface. A finding that is a false positive is a rule problem: raise it rather than rewording around it or adding the file to an ignore list.

Per-project `CLAUDE.md`s layer project-specific invariants on top of these — read them too.

## CI/CD

- GitHub Actions workflows in `.github/workflows/`.
- Project check/release callers use `.github/workflows/wf_check.yaml` for checks and optional builds; releases set `CHECKS: false`. Every caller must explicitly set the full runner-label list with `RUNS_ON`; checks run on the first entry.
- Linux CI uses ephemeral Nhost NixOS runners: `nhost-<aarch64|x86_64>-<profile>` with `1c1g`, `2c2g`, `2c4g`, `4c8g`, `8c16g`, or `16c32g`. Use profile labels, not generic `self-hosted`; job containers are unsupported. macOS cache warming stays on `blacksmith-6vcpu-macos-latest`; the two npm trusted-publishing jobs must stay on GitHub-hosted `ubuntu-latest`. See `ci/README.md` for workload sizing.
- `checks.<system>.ci` tests workflows, caching, Makefile contracts, shared-file synchronization, and that the `$schema` version in every Biome config matches the Biome pinned in `nixops/overlays/js.nix`, offline; it is included in the `nixops` check.
- `ci/shared-ci.nix` defines the verbatim `ci-files` bundle and `sync-ci` app. Receivers select files in `build/shared-ci.json`. Apply/check requires a clean Git source revision; dirty/`path:` sources allow previews only. See `ci/README.md` for CI contracts and synchronization safety rules.
- Go services are built with Nix and packaged as Docker images.
- JS/TS packages are built with Turbo.
- Changelogs generated with `git-cliff`.
- Secret-bearing `pull_request_target` checks are gated by `.github/actions/check-permissions`, which approves one commit at a time (see `ci_safe_to_test.yaml`). Gated jobs must check out or fetch `github.event.pull_request.head.sha`, never a moving ref like `refs/pull/N/head`.

## Review Guidelines

PR review should apply the rules docs in `.claude/docs/`. When the change touches Markdown or MDX, run the prose checks above on the branch and report any errors and warnings. When reviewing manually, apply the design-rules document that matches the language of the change, and remember to update the project's `CLAUDE.md` if structure or standards change.
