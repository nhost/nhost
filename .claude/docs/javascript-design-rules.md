# JavaScript / TypeScript Design Rules

Authoritative JS/TS rules for the entire monorepo. These rules apply to every JS/TS file across `dashboard/`, `packages/nhost-js/`, `services/functions/`, `docs/`, and `examples/`.

The document has three sections: **Repo-wide rules** apply everywhere; **Dashboard (React/Next.js)** layers on top in `dashboard/`; **SDK & Node** layers on top in `packages/nhost-js/` and `services/functions/`. Always load the relevant project's `CLAUDE.md` (e.g. `dashboard/CLAUDE.md`) for project-specific addenda that this document does not duplicate.

---

## Repo-wide rules

### Tooling

- **Package manager:** `pnpm` 12.3.4. Never `npm` or `yarn` — `settings.json` denies them.
- **Linter/formatter:** **Biome** (config in root `biome.json` and `dashboard/biome.jsonc`). Single quotes, space indentation, import sorting. When you turn a dashboard rule off, or decide not to enable one, set it to `"off"` in `dashboard/biome.jsonc` with a comment that says why.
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
- Use `VoidFunction` for callback types that return nothing.

### Control flow

- Prefer early returns over deeply nested conditionals.

### Errors

- `try/catch` with explicit error types.
- Use `console.error` for logging errors (Biome allows `console.error`; warns on other console methods).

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
- **Compose independent responsibilities.** Split behavior when its dependencies
  or lifetime differ. For example, compose authentication and project access
  checks so pages that only require sign-in never fetch project data.
  Keep project-specific error handling in the caller of a generic toast helper.
  Keep code that changes together in one place.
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

Treat every failure as a blocker: fix the code and run the command again until it passes. Never make it pass by adding a suppression comment, loosening `biome.json` or regenerating a baseline. `pnpm test` stays the full suite that CI runs.

### Folder structure

`dashboard/src` has four layers. Imports point down this list, never up:

1. **Shared code**, which knows nothing about the product: `lib/` (wrappers around third-party libraries, such as `cn` and Segment), `utils/` (pure helper functions), `hooks/` (generic React hooks), `components/` (generic components, see below), `providers/` (app-wide React context such as Auth, Apollo and Theme), `types/`, `constants/`, `data/`, and `gql/` (platform GraphQL documents for codegen).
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
- A feature imports only itself and shared code: the shared code in `src/` and the organization and project shared code. When two features need the same code, move it to the shared code of the lowest scope that contains both.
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

dependency-cruiser checks the import rules above with `pnpm lint:deps`, which `pnpm check:changed` and `pnpm test` run. The config is `dashboard/.dependency-cruiser.cjs`; its `TRANSITIONAL` entries give the code in the migration table below its target role, so the rules apply as if that code had already moved. `dashboard/.dependency-cruiser-known-violations.json` lists the violations that existed when the rules were introduced: CI ignores those and fails on any new one.

- Never add a violation to that file. Fix the import, or move the code to where the rules allow it.
- After removing a listed violation, run `pnpm lint:deps:baseline`, which only removes entries.
- A move PR changes paths, so it regenerates the file with `pnpm lint:deps:rebaseline`. Its diff may only change paths and remove entries.

#### Migration in progress

Parts of `src/` don't match this structure yet. Each row goes away when its move lands, together with its `TRANSITIONAL` entry in the dependency-cruiser config if it has one; until then, add new code to the current location, not the target.

| Target | Current location |
|---|---|
| `page-layout/` | `components/layout/{AppLayout,StandaloneLayout,AuthFlowLayout,BaseLayout,Header,AccountMenu,DashboardNavigation}` |
| `components/ui/v3/settings-card.tsx` | `components/layout/SettingsCard` |
| `components/common/` | `components/presentational/` |
| `hooks/useMediaQuery` | `components/common/useMediaQuery` |
| `providers/Dialog` | `components/common/DialogProvider` |
| The features that use them | Product components in `components/common/` (`SelectOrg`, `SelectOrgAndProject`, `OpenTransferDialogButton`, `PermissionsGrid`, `PermissionsGridLayout`, `PermissionSettingsSection`, `RoleActionSwitcher`, `ApplyLocalSettingsDialog`), `components/analytics/`, `components/auth/` |
| `features/account/{sign-in,sign-up}` | `features/auth/` |
| `features/orgs/{billing,members,settings,project-list}` | `features/orgs/components/{billing,members,general,projects}` |
| `features/orgs/projects/auth` | `features/orgs/projects/{authentication,jwt,roles,permissions}` |
| `features/orgs/projects/functions` | `features/orgs/projects/serverless-functions`, `features/serverless-functions` |
| `features/orgs/projects/run` | `features/orgs/projects/{run,services}` |
| `features/orgs/projects/graphql` | `features/orgs/projects/{graphql,hasura,remote-schemas}` |
| `features/orgs/projects/deployments` | `features/orgs/projects/{deployments,git}` |
| `features/orgs/projects/environment-variables` | `features/orgs/projects/environmentVariables` |
| `features/orgs/projects/general` | `features/orgs/components/TransferProject` |
| `features/orgs/components` | `components/layout/Header/OrganizationPlanBadge` |
| `providers/Elevation` | `components/common/ElevateSessionDialog` |
| The `getLayout` of `pages/account` | `features/account/settings/components/AccountSettingsLayout` |
| `page-layout/SupportLayout` | `getSupportLayout` and `getSupportHubLayout` (with `SupportArea` and `SupportHubLayout`) in `features/support/components/SupportArea.tsx`; `SupportError` and `SupportBreadcrumb` get their own folders in `features/support/components` |
| `components/common/UserAvatar` | `components/layout/AccountMenu/{UserAvatar.tsx,constants.ts}` |
| `hooks/useIsPlatform` | `features/orgs/projects/common/hooks/useIsPlatform` |
| `features/orgs/hooks/{useOrgs,useCurrentOrg}` | `features/orgs/projects/hooks/{useOrgs,useCurrentOrg}` |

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

### Imports

- Use **absolute imports via `@/`** for imports outside the current directory (configured in `tsconfig.json`). Example: `import Button from '@/components/ui/v3/button';`.
- **Sibling imports may use `./...`**. Example: `import ConditionRow from './ConditionRow';`. Preserve existing sibling imports when making unrelated changes.
- **No parent-directory imports** (`../...`) — Biome enforces this.
- Group imports: React → external libraries → absolute imports → absolute type imports → sibling imports.
- Type-only imports use `import type { Foo } from '@/types'`.
- Imports from `@testing-library/react*` are restricted — use `@/tests/testUtils`.

### Components

- `.tsx` for React components.
- Function components with TypeScript interfaces for props.
- Take `ref` as a regular prop, not `forwardRef`; type Radix wrapper props as `React.ComponentProps<typeof Primitive.Root>`.
- Avoid `React.FC`; prefer explicit prop types.
- Write components as function declarations; Biome's `useReactFunctionComponentDefinition` enforces it.
- Use Shadcn / `ui/v3` components.

### Naming

- **Components:** PascalCase (`Button`, `UserProfile`).
- **Hooks:** camelCase with `use` prefix (`useAccessToken`).
- **Variables/Functions:** camelCase.
- **Constants:** SCREAMING_SNAKE_CASE for config; PascalCase for object constants.
- **Types/Interfaces:** PascalCase (no `I` prefix).
- **Files:** kebab-case for non-components, PascalCase for components.

### Styling

- Tailwind CSS with `tailwind-merge` and `clsx`.
- Use `cn()` from `@/lib/utils` for class merging: `className={cn('base-class', variant && 'variant-class', { 'bg-red-500': isError }, className)}`.
- Component variants use `class-variance-authority` (see `button.tsx`).

### Errors (dashboard-specific)

- Toast notifications for user-facing errors via `react-hot-toast`.
- Component-level error handling via `react-error-boundary`.
- For mutations / async operations that should show loading/success/error toasts, use `execPromiseWithErrorToast` from `@/features/orgs/utils/execPromiseWithErrorToast` with `{ loadingMessage, successMessage, errorMessage }`.

### Forms

- `react-hook-form` for forms.
- `zod` or `yup` for validation, via `@hookform/resolvers`.

### State

- **Server state:** TanStack Query (React Query). For mutations, use `isPending`, not the deprecated `isLoading`.
- **UI state:** local `useState` / `useReducer`.
- **Table data:** `useTableSchemaQuery` if you only need columns / FK relations; `useTableQuery` only when you also need row data.

### GraphQL

- Import generated dashboard GraphQL from `@/generated/graphql`; import generated Graphite from `@/generated/graphite`. Do not import generated files via `@/utils/__generated__/*`.
- `graphql-request` for simple queries; `@apollo/client` for complex cases.
- MSW handlers in `src/tests/msw/mocks/`.

### Navigation

A page's `getLayout` composes a shell from `components/layout/` with guards and scopes from `features/orgs/guards/`. `AppLayout` must be the root element of every organization and project page, so React keeps the shell mounted across navigation:

- Organization pages: `<AppLayout><OrganizationScope>{page}</OrganizationScope></AppLayout>`.
- Project pages: `<AppLayout><ProjectScope><ProjectStateGate>{page}</ProjectStateGate></ProjectScope></AppLayout>`. `ProjectScope` does not include the project-state gate, so every project page adds `ProjectStateGate` itself. Navigation that must stay usable while the project is paused goes between `ProjectScope` and `ProjectStateGate`. `ProjectScope` clears the TanStack Query cache and the project configuration in the Apollo cache when the user switches projects or leaves project pages (`useClearQueryCacheOnProjectChange`), so keep it the direct child of `AppLayout`; `ProjectStateGate` may remount on section navigation without clearing it.
- Project settings pages: `<AppLayout><ProjectScope><ProjectStateGate><SettingsGuard><SettingsArea>{page}</SettingsArea></SettingsGuard></ProjectStateGate></ProjectScope></AppLayout>`.
- Pages outside an organization: `<StandaloneLayout><AuthGuard>{page}</AuthGuard></StandaloneLayout>`.

When adding a new feature page, check whether it needs to be registered in each of these:

- The `runningProjectPages` list in `features/orgs/guards/ProjectStateGate/projectStatePages.ts` (and `sidebarSkeletonPages` if the page has a sidebar), which `ProjectStateGate` reads via `requiresRunningProject()` / `hasSidebarSkeleton()` to show the project-state screen. They only take effect on pages that compose `ProjectStateGate`.
- `components/layout/DashboardNavigation/ProjectNavigation.tsx` or `components/layout/DashboardNavigation/OrganizationNavigation.tsx` for visible sidebar entries.
- `features/command-palette/catalog.tsx` (page names, routes, palette gates via `isHiddenFromPalette`, URL helpers) and `features/command-palette/tree.tsx` (search keywords, ids, hierarchy) so the command palette finds it. A page's palette `gate` only hides it in the command palette; it does not control sidebar entries or direct page access.

### Testing

- **Runner:** Vitest. Globals (`describe`, `it`, `expect`, `beforeEach`, etc.) are provided — do not import them. Biome's `noRestrictedImports` rejects these imports; importing `vi` and Vitest types is fine.
- **Test functions:** use `it`, not `test`, both at the top level and inside `describe`. Biome's `useConsistentTestIt` enforces this in `src/**/*.test.*` and `src/**/*.spec.*`; Playwright tests in `e2e/` keep `test` from `@playwright/test`.
- **Component testing:** React Testing Library. Use `render()` and `screen` from `@/tests/testUtils`.
- **Interactions:** use `TestUserEvent` from `@/tests/testUtils` (user-event). Use `fireEvent` only when user events can't express the test.
- **API mocking:** MSW (Mock Service Worker). Mock responses, not components. Mocking hooks like `useRouter` is acceptable.
- **Async assertions:** `waitFor()`.
- **Next.js router:** mock with `vi.mock('next/router', ...)`.
- **Test file naming:** `*.test.tsx` or `*.spec.tsx` alongside source files.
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

- Which existing owner could handle this change? What would justify another one?
- Does an exception for one caller weaken a guarantee for everyone else?
- What dependencies or requests does this add for pages that don't need the feature?
- What work continues after navigation, and which test would catch a stale update?

### Tool usage

- **Prefer the LSP tool** for TypeScript/TSX symbol lookups (references, definitions, hover/type info, rename impact). The LSP understands aliased imports, re-exports through barrels, and dynamic imports; grep does not.
- Use grep only for non-semantic searches: file globs, text in comments/strings, config files, GraphQL/SQL.

### Commit messages

`TYPE(dashboard): SUMMARY` where `TYPE` is `feat`, `fix`, or `chore`.

Examples: `feat(dashboard): add user profile settings page`, `fix(dashboard): resolve authentication redirect loop`.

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
