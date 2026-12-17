# Dashboard Development Guide

**Important**: Always load the root `CLAUDE.md` at the repository root for general monorepo conventions before working on this project.

**Design rules**: the dashboard's rules, including folder structure, navigation, state, and testing, live in the **Dashboard (React/Next.js)** section of `.claude/docs/javascript-design-rules.md`. Load that first. This document covers commands, feature notes, tool usage, and the commit format, and repeats none of the rules.

## Build, Lint, and Test Commands

### Core Commands

Run install and the SDK build from the repository root. The dashboard imports `@nhost/nhost-js` from its `dist/` output, and the root workspace has no `build` script.

```bash
pnpm install          # Install dependencies (use pnpm, not npm/yarn)
pnpm build:nhost-js   # Build @nhost/nhost-js before starting the dashboard
```

The remaining commands run from `dashboard/`. `pnpm dev:dashboard` from the repository root starts the same dev server as `pnpm dev`.

```bash
pnpm dev              # Start development server (port 3000)
pnpm build            # Production build (skips lint)
pnpm start            # Start production server
pnpm check:changed    # Check the changes against main; run after every change
pnpm lint             # Biome: lint, formatting, and import order
pnpm lint:deps        # dependency-cruiser: the import rules between folders
pnpm lint:suppressions  # Fails when guarded Biome rules gain suppressions
pnpm test:typecheck   # TypeScript type checking
```

After every change, run `pnpm check:changed` and fix what it reports; see **Mandatory post-change checks** in `.claude/docs/javascript-design-rules.md`.

### Testing

```bash
pnpm test                    # Typecheck, Biome, dependency-cruiser, suppression guard, Vitest, link check
pnpm test:vitest             # Run all vitests (unit/integration tests)
pnpm test:watch              # Run vitests in watch mode
vitest run <file>           # Run a single test file
vitest run --reporter=verbose src/features/orgs/guards/OrganizationGuard/OrganizationGuard.test.tsx  # Run specific test with verbose output
```

Run Vitest with `dashboard/` as the working directory so it loads
`vitest.config.mts` and resolves workspace dependencies such as `jsdom`.

Before writing modal tests or Radix dismissal tests, read `src/tests/CLAUDE.md`.

### E2E Testing

```bash
pnpm e2e:local              # Run e2e tests against local environment
pnpm e2e:onboarding         # Run onboarding e2e tests
pnpm install-browsers       # Install Playwright browsers
```

### Code Generation

```bash
pnpm codegen                # Generate GraphQL types (reads from .env.local)
pnpm codegen-hasura-api     # Generate Hasura API client with Orval
pnpm format                 # Format code with Biome
```

The `CODEGEN_GRAPHQL_URL` and `CODEGEN_HASURA_ADMIN_SECRET` values in
`.env.local` must target the dashboard's platform backend, not a managed
project's GraphQL endpoint. Runtime `NEXT_PUBLIC_NHOST_*` values can still
point at a local project.

## Project Structure

The layers of `src/`, what each folder holds, where new code goes, and the import rules between folders are in the **Folder structure** section of `.claude/docs/javascript-design-rules.md`, including the moves still in progress. dependency-cruiser enforces the import rules in `pnpm test`.

## Feature notes

Some features keep notes for agents next to their code. Read them before changing that feature:

- Native support: `src/features/support/CLAUDE.md`.
- Metrics charts: `src/features/orgs/projects/common/metrics/CLAUDE.md`.

### SQL Jobs

Events → SQL Jobs manages pg_cron through the default database source. Job and
extension writes use Hasura migrations locally and plain SQL on hosted projects.
Migrations identify named jobs by name and role, not by database-specific numeric
IDs. Jobs targeting the current source database use `current_database()` so local
migrations replay on hosted databases with different names. Explicit cross-database
targets keep their quoted database names and depend on those databases existing
in the destination environment. Legacy unnamed jobs must match their saved
definition, with the same database-relative resolution.

The schedule control and cursor helpers live in
`events/common/components/CronScheduleInput`, shared by SQL Jobs and Cron
Triggers. Select the scheduler explicitly: `hasura` shows five-field expressions
in UTC; `pg_cron` also shows shortcuts, seconds-based intervals, and the
scheduler's configured timezone. Keep syntax help and presets specific to each
scheduler.

Scheduler settings and preloaded libraries use the project configuration API so
changes persist in `nhost.toml` locally and survive hosted redeployments. These
server settings are not SQL migrations and need a Postgres restart. Settings
operations use the normal `pnpm codegen` pipeline and `@/generated/graphql`.

The real-Postgres tests are opt-in: set `PGCRON_TEST_CONTAINER` to a disposable
Nhost Postgres container with `cron.database_name=postgres` and
`cron.launch_active_jobs=off`, then run
`pnpm exec vitest run src/features/orgs/projects/events/sql-jobs/sql.integration.test.ts`.
Never point them at a project database.

## Tool Usage

- **Prefer the LSP tool for TypeScript/TSX symbol lookups** — finding references, definitions, hover/type info, rename impact. The LSP understands aliased imports, re-exports through barrels, and dynamic imports; grep does not.
- Use grep (`Bash`) only for non-semantic searches: file globs, text in comments or strings, config files, GraphQL/SQL, or when LSP isn't available.

## Commit Message Format

Commit messages and PR titles follow `TYPE(dashboard): SUMMARY`, where `TYPE` is `feat` (new feature), `fix` (bug fix), or `chore` (maintenance), and `SUMMARY` is a short description, such as `fix(dashboard): resolve authentication redirect loop`. CI checks PR titles.
