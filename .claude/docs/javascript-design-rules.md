# JavaScript / TypeScript Design Rules

Authoritative JS/TS rules for the entire monorepo. These rules apply to every JS/TS file across `dashboard/`, `packages/nhost-js/`, `services/functions/`, `docs/`, and `examples/`.

The document has three sections: **Repo-wide rules** apply everywhere; **Dashboard (React/Next.js)** layers on top in `dashboard/`; **SDK & Node** layers on top in `packages/nhost-js/` and `services/functions/`. Always load the relevant project's `CLAUDE.md` (e.g. `dashboard/CLAUDE.md`) for project-specific addenda that this document does not duplicate.

---

## Repo-wide rules

### Tooling

- **Package manager:** `pnpm` 12.29.0. Never `npm` or `yarn` — `settings.json` denies them.
- **Linter/formatter:** **Biome** (config in root `biome.json` and `dashboard/biome.jsonc`). Single quotes, space indentation, import sorting. Biome skips Markdown and YAML, and `files.includes` limits each project to the files its Nix check sees, so `biome check` gives the same result locally and in CI. When a project gains files its Nix check doesn't copy in, exclude them there too. When you turn a dashboard rule off, or decide not to enable one, set it to `"off"` in `dashboard/biome.jsonc` with a comment that says why.
- **Monorepo orchestration:** **Turbo** (`turbo.json`). Run tasks via `turbo run <task>`.
- **Node ≥ 22** required.

### TypeScript

- Explicit types for function parameters and return values when not obvious.
- `type` for complex/union types, `interface` for object shapes.
- `as const` for literal values.
- **No `I` prefix** on interfaces.
- Use optional chaining (`?.`) and nullish coalescing (`??`).
- Use `unknown` instead of `any` when type is unknown. No `any` unless absolutely necessary.
- Strict mode is on; respect it.

### Control flow

- Prefer early returns over deeply nested conditionals.

### Errors

- `try/catch` with explicit error types.
- Use `console.error` for logging errors. In the dashboard, Biome's `noConsole` allows only `console.error`, `console.warn`, and `console.info`.

### Comments

- No comments unless explaining complex logic — code should be self-explanatory.
- No inline JSX comments like `{/* Section Name */}` to label sections.
- In `.mdx` files, HTML `<!-- ... -->` comments are a parse error in MDX v3 (`@mdx-js/mdx` 3, used by `@astrojs/mdx` 7). When comments are necessary, use `{/* ... */}` instead, as with the generated-block markers in `docs/src/content/docs/products/database/extensions.mdx`.

---

## Dashboard (React / Next.js)

Lives in `dashboard/`. Stack: React 19, TypeScript, Next.js (file-system routing), TanStack Query, Apollo Client, Tailwind CSS, Shadcn/Radix components.

### Design principles

- **Trace the existing behavior first.** Before adding a query, hook, or effect,
  find who reads the data, who writes it, and what triggers a refresh.
  Check which consumers can mount together. Extend the existing mechanism
  when it already serves the same purpose.
- **Give shared state one owner per scope.** For example, the header and
  overview should read the same project status and share one refresh policy.
  Derive what each view needs instead of copying query results into local state
  and keeping them in sync with effects.
- **Compose independent responsibilities.** Keep code that changes together in
  one place. Split work when its dependencies or lifetime differ. For example,
  separate sign-in from project access so pages that only require sign-in
  never fetch project data. Before adding code to keep two parts in sync,
  check whether moving the state or changing when work starts and stops
  would make that code unnecessary.
- **Preserve shared contracts.** Before making a prop or parameter optional,
  widening a type, or adding a flag, check which guarantees callers rely on.
  Make exceptions explicit or compose behavior at the call site. A toast helper
  can allow `null` to skip a success message while still requiring the field.
- **Tie effects to their scope.** Start work only when its inputs are ready.
  Stop timers and subscriptions when their scope changes or unmounts.
  Cancel or ignore late responses so a previous project's data can't replace
  the current project's data.
- **Check the cost of another consumer.** Calling the same hook twice shares
  code, not necessarily a polling loop. Share refresh work across views of the
  same data. Subscribe only to the values a view uses so unrelated changes
  don't trigger extra renders.

### Mandatory post-change checks

After every change in `dashboard/`, before reporting work as complete, run from `dashboard/`, inside its dev shell (`nix develop .#dashboard`, which provides Biome):

```bash
pnpm check:changed
```

It checks what changed in `dashboard/` against `main`, uncommitted and untracked files included. On a stacked branch, `pnpm check:changed --base=<parent branch>` checks only the branch's own changes.

1. Biome on the changed files. It applies formatting, import sorting and safe fixes itself, so commit the files it rewrites, and fails on any finding left, warnings included.
2. `tsc`, dependency-cruiser and the suppression guard on the whole project, since a change can break code it doesn't touch.
3. Vitest on the tests related to the changed files, once the steps above pass.

Treat every failure as a blocker: fix the code and run the command again until it passes. Never make it pass by adding a suppression comment, loosening `biome.jsonc` or regenerating a baseline. `pnpm test` stays the full suite that CI runs.

### Folder structure

`dashboard/src` has four layers. Imports point down this list, never up:

1. **Shared code**, which knows nothing about the product: `lib/` (wrappers around third-party libraries, such as `cn` and Segment), `utils/` (pure helper functions), `hooks/` (generic React hooks), `components/` (generic components, see below), `providers/` (app-wide React context such as Authentication, Apollo, and Theme), `types/`, `constants/`, `data/`, and `gql/` (platform GraphQL documents for codegen).
2. **Feature code** in `features/`, organized by scope (see below).
3. **Page layouts** in `page-layout/`: what a page's `getLayout` returns (`AppLayout`, `StandaloneLayout`, `AuthFlowLayout`, `BaseLayout`), plus the product-aware parts only they use (`Header`, `AccountMenu`, `DashboardNavigation`).
4. **Pages** in `pages/`: the routes. A page composes a page layout, guards and features, and holds no logic of its own.

- Shared code never imports `features/`, `page-layout/` or `pages/`.
- Outside `page-layout/` itself, only `pages/` imports `page-layout/`. Only tests import `pages/`.
- Production code never imports test code (`src/tests/`, `*.test.*`, `*.spec.*`). Otherwise test files are exempt from these layer rules.

#### `components/`

| Folder | Holds |
|---|---|
| `ui/v3/` | The design system: shadcn primitives and app-wide visual patterns, such as the settings card |
| `form/` | react-hook-form bindings for `ui` controls (`FormInput`, `FormSelect`, …) |
| `layout/` | Building blocks for regions inside a page, with no data: `Container`, `AreaSidebar`, `FeatureSidebar`, `Sidebar`, `DashboardSidebar`, `NavigationList` |
| `common/` | Every other generic component: built from `ui`, with no product knowledge and no data (`DatePicker`, `Pagination`, `CodeBlock`, …) |

`ui/v3/` is the lowest layer: from `src/` it imports only `lib/`, `hooks/`, `utils/` and `constants/`, never other components or product code such as `types/`. `form/`, `layout/` and `common/` may import any shared code. Don't add other folders to `components/`.

#### `features/`

Every folder in `features/` is either a feature or the shared code of one scope:

| Scope | Features | Shared code of the scope |
|---|---|---|
| App | `features/<feature>`: `account`, `command-palette`, `support` | None |
| Organization | `features/orgs/<feature>`: `billing`, `members`, `settings`, `project-list` | `features/orgs/{components,guards,hooks,utils}` |
| Project | `features/orgs/projects/<feature>`: one per product, such as `database`, `storage`, `auth` | `features/orgs/projects/{common,hooks}` |

- **One product, one folder, named like its URL segment** in kebab-case: the pages under `/orgs/[orgSlug]/projects/[appSubdomain]/auth` use `features/orgs/projects/auth`, including the product's settings (`auth/settings`). Features that several settings pages compose, such as `custom-domains` and `rate-limiting`, and the cards of the project Settings page (`general`, `resources`, `secrets`, `environment-variables`) keep a short descriptive name.
- A feature imports only itself and shared code. When two features need the same code, move it to the shared code of the lowest scope that contains both.
- Project code can import shared organization code, but organization pages, features, and shared modules must not import project code. A project page has an `[appSubdomain]` segment under `orgs/[orgSlug]/projects/`. The project list and `projects/new.tsx` belong to the organization: neither has a selected project. Both can use `useCurrentOrg`, but neither can import `useProject` or a region picker from `projects/common/`.
- Shared feature code never imports a feature.
- Inside a feature, code is grouped by kind: `components/`, `hooks/`, `utils/`, `types/`, `gql/`, `constants/`, and `layout/` for the feature's area frame and route tabs. A large feature splits into sub-features that repeat this structure, such as `database/backups` and `database/settings`.

#### What goes where

- Renders JSX: `components/`.
- Calls React hooks and renders nothing: `hooks/`.
- A pure function without React: `utils/`, with a unit test. Logic extracted from a component to reduce its size or complexity goes here.
- GraphQL documents: `gql/`.
- One folder per module, named after its export, with an `index.ts` and the test next to it: `utils/getFoo/{getFoo.ts,getFoo.test.ts,index.ts}`. A mutation hook keeps its request function in its folder: `hooks/useCreateFooMutation/{useCreateFooMutation.ts,createFoo.ts,index.ts}`.

To decide where new code goes:

1. **Does it know about the product**: organizations, projects, a feature's data, or Nhost-specific behavior? If not, it goes in the shared code of `src/` for its kind: `components/`, `hooks/` or `utils/`.
2. **If it does, put it in the lowest folder that contains all its users**: one feature uses it, that feature; several project features, `features/orgs/projects/common`; several organization features or the whole organization, `features/orgs/{components,hooks,utils}`; only the page layouts, `page-layout/`; one provider, next to that provider.

Start low and move code up only when a second user needs it.

#### Enforcement

dependency-cruiser checks the import rules above with `pnpm lint:deps`, which `pnpm check:changed` and `pnpm test` run. The config is `dashboard/.dependency-cruiser.cjs`; its `TRANSITIONAL` entries give the code in the migration list its target role, so the rules apply as if that code had already moved. `dashboard/.dependency-cruiser-known-violations.json` lists the violations that existed when the rules were introduced: CI ignores those and fails on any new one.

- Never add a violation to that file. Fix the import, or move the code to where the rules allow it.
- After removing a listed violation, run `pnpm lint:deps:baseline`, which only removes entries.
- A move PR changes paths, so it regenerates the file with `pnpm lint:deps:rebaseline`. Its diff may only change paths and remove entries.

#### Migration in progress

Parts of `src/` don't match this structure yet, and new code goes to their current location, not the target. Before adding code to a folder, check whether `.claude/docs/dashboard-folder-migration.md` lists it.

### Size and complexity

Biome limits how large and complex dashboard code may get. Each limit is Biome's default:

| Biome rule | Limit |
|---|---|
| `noExcessiveCognitiveComplexity` | 15 |
| `noExcessiveLinesPerFunction` | 50 lines, blank lines and comments not counted; test code (`*.test.*`, `*.spec.*`, `src/tests/`, `e2e/`) is exempt |
| `noExcessiveLinesPerFile` | 300 lines, blank lines and comments not counted; test code and CSS are exempt |

When code goes over a limit, split it:

- Move logic that doesn't need React into a pure function in `utils/`, with a unit test.
- Move state and effects into a custom hook in `hooks/`.
- Move part of the JSX into a subcomponent.
- Return early instead of nesting conditions, and use a lookup object instead of a long `if` or `switch` chain.

Code that broke a limit when its rule was introduced carries a `biome-ignore` comment. Never add one for these rules; split the code instead. `pnpm lint:suppressions`, part of `pnpm check:changed` and `pnpm test`, fails when the number of these comments goes up. It also fails on a `biome-ignore` that names only `lint` or a rule group, such as `lint/complexity`, on a `biome-ignore-all` or `biome-ignore-start` for one of these rules, which would also cover code added later, and on a Biome config change that turns one of these rules off or changes its limit. When you change a suppressed function, refactor it if you reasonably can and delete the comment, then run `pnpm lint:suppressions:update` to lower the count in `dashboard/biome-suppressions.json`. The check fails until you do, so the freed count can't be used for a new suppression.

### Components

- Declare component props as a named TypeScript `interface` rather than an inline object type.
- Take `ref` as a regular prop, not `forwardRef`; type Radix wrapper props as `React.ComponentProps<typeof Primitive.Root>`.
- Use Shadcn / `ui/v3` components.

### Naming

Spell out domain concepts in new directory, module, component, hook, type, and variable names. Prefer `Authentication` to `Auth` and `Organization` to `Org`. Keep established technical acronyms such as `API` and `SQL`, official product names such as Nhost Auth, and names that external contracts define. Do not rename generated identifiers or change URLs to match this convention.

- **Components:** PascalCase (`Button`, `UserProfile`).
- **Hooks:** camelCase with `use` prefix (`useAccessToken`).
- **Variables/Functions:** camelCase.
- **Constants:** SCREAMING_SNAKE_CASE for config; PascalCase for object constants.
- **Types/Interfaces:** PascalCase (no `I` prefix).
- **Files:** kebab-case for non-components, PascalCase for components.

### Styling

- Tailwind CSS. Combine class names with `cn()` from `@/lib/utils`, which merges conflicting Tailwind classes so a caller's `className` wins: `className={cn('base-class', variant && 'variant-class', { 'bg-red-500': isError }, className)}`. dependency-cruiser's `class-names-through-cn` rule keeps `clsx` and `tailwind-merge` imports in `cn`.
- Component variants use `class-variance-authority` (see `button.tsx`).

### Errors (dashboard-specific)

- `executeWithToast` from `@/utils/executeWithToast` takes a promise callback and `{ loadingMessage, successMessage, errorMessage }`. It shows a loading toast while the request runs, then a success or error toast. If `errorMessage` is a string, the helper uses it only when the error provides no message. If `errorMessage` is a function, its return value determines the displayed message. The optional `onError` callback runs before the helper shows the error toast.
- For operations on the selected project, use `executeWithProjectToast` from `@/features/orgs/projects/common/utils/executeWithProjectToast` with the same arguments. It adds the project ID to error details and offers to fetch fresh metadata after a version conflict. Organization pages, including project creation, use `executeWithToast`.
- When the screen shows the outcome itself, as a form with inline errors or the sign-in page does, toast only what it doesn't show, with `showSuccessToast` or `showErrorToast` from `@/utils/toast`.
- A message not tied to a request, such as a clipboard confirmation, uses `triggerToast` from `@/utils/toast`, or `showErrorToast` for an error such as a parse error.
- The app's `<Toaster>` sets the toast style, so don't pass one. dependency-cruiser's `toasts-through-helpers` rule keeps `react-hot-toast` imports in these helpers.
- `tsc` types a caught value as `unknown`. Get its message with `getCaughtErrorMessage(error, fallback)` from `@/utils/getCaughtErrorMessage`.
- Component-level error handling via `react-error-boundary`.

### Forms

- `react-hook-form` for forms.
- `zod` for validation, via `@hookform/resolvers`. yup is being removed: dependency-cruiser's `no-yup` rule rejects new imports of it, and its known violations list the files that still use it.

### State

- **Server data:** pick the client by the API you call:
  - The platform API: the Apollo hooks generated into `@/generated/graphql`, with two exceptions that use TanStack Query around `nhost.graphql.request`:
    - Support requests, as each needs its own `user` or `support` role; see `src/features/support/CLAUDE.md`.
    - Project data the whole app shares (`useProject`, `useProjectWithState`, `useGetNhostFunctions`): other code refreshes it by its query key, such as `['project', subdomain]`, and `useProjectWithState` polls the project's state.
  - A project's GraphQL API, including the AI schema in `@/generated/graphite`: the generated Apollo hooks with `client: useRemoteApplicationGQLClient()`.
  - A project's Hasura metadata, SQL, and migrations APIs: TanStack Query hooks around their fetchers, such as `metadataOperation` and `writeMetadata`, invalidating the affected queries after a write.
- **Mutation status:** with TanStack Query, use `isPending`, not the deprecated `isLoading`.
- **Table data:** `useTableSchemaQuery` if you only need columns / FK relations; `useTableQuery` only when you also need row data.
- **Hasura metadata:** send metadata writes with `writeMetadata` from `@/utils/hasura-api/metadataFetch` unless the hook already switches to a `*Migration.ts` sibling for local projects; locally it also saves the change to `nhost/metadata`. Reads, reloads, and event and scheduled-event runs use `metadataOperation`.

### Navigation

A page's `getLayout` composes a shell from `components/layout/` with guards and scopes from `features/orgs/guards/`. `AppLayout` must be the root element of every organization and project page, so React keeps the shell mounted across navigation:

- Organization pages: `<AppLayout><OrganizationScope>{page}</OrganizationScope></AppLayout>`.
- Project pages: `<AppLayout><ProjectScope><ProjectStateGate>{page}</ProjectStateGate></ProjectScope></AppLayout>`. `ProjectScope` does not include the project-state gate, so every project page adds `ProjectStateGate` itself. Navigation that must stay usable while the project is paused goes between `ProjectScope` and `ProjectStateGate`. `ProjectScope` clears the TanStack Query cache and the project configuration in the Apollo cache when the user switches projects or leaves project pages (`useClearQueryCacheOnProjectChange`), so keep it the direct child of `AppLayout`; `ProjectStateGate` may remount on section navigation without clearing it.
- Project settings pages: `<AppLayout><ProjectScope><ProjectStateGate><SettingsGuard><SettingsArea>{page}</SettingsArea></SettingsGuard></ProjectStateGate></ProjectScope></AppLayout>`.
- Sections with route tabs (Database, GraphQL, …) use their area component from `features/orgs/projects/<area>/layout/<Area>Area.tsx` inside `ProjectScope`. Each area passes its route tabs to the shared `AreaLayout` (`features/orgs/projects/common/layout/AreaLayout`; new tabbed areas do the same), which composes `ProjectStateGate` below the tabs, keeping navigation available while the project is paused; do not add a second gate to these pages. Their settings pages wrap the settings content in `SettingsGuard` and `SettingsArea`.
- Protected pages outside an organization: `<StandaloneLayout>{page}</StandaloneLayout>`.

`AppLayout` and `StandaloneLayout` wrap the page content in `page-layout/DashboardAccess` so the shell stays visible while the session loads. On the platform, `providers/Authentication/AuthenticationGuard` checks the session before `DashboardAccess` mounts analytics and the page. Locally, `LocalDashboardGuard` redirects to the local project and checks Hasura directly. Public pages such as the signed-out support hub use a layout without `DashboardAccess`.

When creating a new feature page, check whether it needs to be added to:

- The `runningProjectPages` list in `features/orgs/guards/ProjectStateGate/projectStatePages.ts` (and `sidebarSkeletonPages` if the page has a sidebar), which `ProjectStateGate` reads via `requiresRunningProject()` / `hasSidebarSkeleton()` to show the project-state screen. They only take effect on pages that compose `ProjectStateGate`.
- `components/layout/DashboardNavigation/ProjectNavigation.tsx` or `components/layout/DashboardNavigation/OrganizationNavigation.tsx` for visible sidebar entries.
- The area's `features/orgs/projects/<area>/layout/<Area>RouteTabs.tsx` for its route tabs.
- `features/command-palette/catalog.tsx` (page names, routes, palette gates via `isHiddenFromPalette`, URL helpers) and `features/command-palette/tree.tsx` (search keywords, ids, hierarchy) so the command palette finds it. A page's palette `gate` only hides it in the command palette; it does not control sidebar entries or direct page access.

### Testing

- **Stack:** Vitest and React Testing Library through `@/tests/testUtils`; Playwright in `e2e/`. Biome enforces the imports and `it` over `test`.
- **Interactions:** use `TestUserEvent` from `@/tests/testUtils` (user-event). Use `fireEvent` only when user events can't express the test.
- **API mocking:** MSW (Mock Service Worker), with handlers in `src/tests/msw/mocks/`. Mock responses, not components. Mocking hooks like `useRouter` is acceptable.
- **Async assertions:** `waitFor()`.
- **Next.js router:** mock with `vi.mock('next/router', ...)`.
- Route-entry tests for files under `src/pages/` belong under `src/tests/pages/` because the default Next.js page extensions treat colocated test files as routes.
- Reference example: `src/features/orgs/projects/database/dataGrid/components/CustomCheckEditor/CustomCheckEditor.test.tsx` (MSW setup, `TestWrapper` with `react-hook-form`, grouping by `describe`, async assertions with `waitFor`).

### Testing and review

Test what must stay true for users and consumers, not which hooks run.
Cover the transitions that put that behavior at risk, such as a project switch
with a request in flight or a failed refresh followed by recovery.

For example, if two views must share one poll per interval, mount the second
view halfway through an interval. Count requests with MSW across several
intervals and check that both views update. A shared initial request can hide
independent timers. After the owner unmounts, verify that polling stops.

During review, ask:

- What would break if we removed the new logic? Could an existing owner or a
  simpler design prevent that failure?
- Does an exception for one caller weaken a guarantee for everyone else?
- What dependencies or requests does this add for pages that don't need the feature?
- What work continues after navigation, and which test would catch a stale update?

---

## SDK & Node (`packages/nhost-js/`, `services/functions/`)

### packages/nhost-js (client SDK)

- Builds to ESM, CJS, and UMD. Public API is consumed by browsers and Node — design accordingly (no Node-only APIs in exported modules).
- Maintain the existing module shape: `auth`, `storage`, `graphql`, `functions` helpers.
- Type definitions ship with the package; treat them as part of the public contract.

### services/functions (local dev runtime)

- Node.js development runtime for serverless functions. **Local dev simulation only**, not a production service.
- Uses Express + esbuild bundling + hot-reload.
- Patterns follow the project's existing `CLAUDE.md` — load it when working here.

### Generic Node rules

- Prefer top-level `await` and ES modules where the target supports it.
- Validate input at process boundaries (HTTP handlers, CLI args, env vars).
- Never log secrets — credentials, tokens, signed URLs.
