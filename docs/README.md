# Nhost Documentation

This is the source for [docs.nhost.io](https://docs.nhost.io), built with [Astro](https://astro.build) and [Starlight](https://starlight.astro.build).

## Project Structure

```
docs/
├── public/              # Static assets, plus generated openapi/ and graphql/ specs
├── src/
│   ├── assets/          # Images and other assets
│   ├── components/      # Custom Astro components
│   ├── content/
│   │   └── docs/        # Documentation pages (.md/.mdx)
│   ├── plugins/         # Custom Starlight plugins
│   ├── schemas/         # OpenAPI schemas for API reference
│   └── styles/          # Custom CSS
├── astro.config.mjs     # Astro/Starlight configuration
└── package.json
```

## Development

```bash
# Install dependencies
pnpm install

# Start dev server at localhost:4321
pnpm dev

# Build for production
pnpm build

# Preview production build
pnpm preview
```

## Writing Documentation

Documentation pages live in `src/content/docs/`. Each `.md` or `.mdx` file becomes a page based on its path:

- `src/content/docs/products/auth.md` → `/products/auth/`
- `src/content/docs/getting-started/index.md` → `/getting-started/`

### Frontmatter

Every page needs frontmatter at the top:

```yaml
---
title: Page Title
description: A brief description for SEO and previews.
keywords: [keyword1, keyword2]
---
```

### Adding to Sidebar

The sidebar is configured in `astro.config.mjs` using `starlightSidebarTopics`. Add new pages to the appropriate section.

### Updating dashboard screenshots from CI

If you work on macOS, use screenshots from the x86_64 Linux CI runner.
Chromium renders text and keyboard shortcuts differently on macOS, even
with the same browser version and bundled fonts. Don't commit local captures
from macOS.

1. Push your changes to a pull request and let **dashboard: documentation
   screenshots** run. Open the run for your commit. Check that the Playwright
   tests passed and that only the expected screenshots changed.
2. Review the `dashboard-doc-screenshot-differences` artifact. CI uploads it
   on failure and keeps it for seven days. If the changes are intentional,
   copy the numeric run ID from the URL after `/actions/runs/`.
3. With the GitHub CLI (`gh`) authenticated, run these commands from the
   repository root. Replace `RUN_ID` with that number:

   ```sh
   nix develop .#dashboard-docs-screenshots
   pnpm --dir dashboard capture:from-ci RUN_ID
   git status --short docs/public/images/
   ```

The command downloads the artifact and converts registered PNGs from each
suite's `actual/` directory to lossless WebP in `docs/public/images/`. It
leaves matching images alone. You don't need Docker or a local browser.
Review the images, commit the intended changes, and push to rerun the check.

### Refreshing quickstart screenshots on x86_64 Linux

The framework quickstarts share two screenshots of the movies database setup.
The screenshot dev shell provides the pinned Chromium browser on Linux.
The dashboard bundles Figtree and Roboto Mono. With Docker running, run
these commands from the repository root:

```sh
nix develop .#dashboard-docs-screenshots
make -C dashboard dev-env-cli-build
pnpm --dir dashboard capture:quickstarts
```

The capture starts a temporary local project with the dashboard image from the
checkout. Playwright runs the SQL from the React quickstart, sets the
permissions, and verifies that the GraphQL API returns the movies without a
session or admin secret. Once the check passes, the command refreshes the
images in `docs/public/images/quickstarts/react/`. Review the changes before
committing them.

### Refreshing tutorial screenshots on x86_64 Linux

With the same dev shell and dashboard image, run:

```sh
pnpm --dir dashboard capture:tutorials
```

Playwright runs the tutorial's SQL, configures the `todos` permissions, and
creates the `personal` bucket and its file permissions. The command refreshes
the nine database and storage screenshots in `docs/public/images/tutorials/`
once all steps pass. The three Cloud onboarding screenshots are unchanged.

### Refreshing other guide screenshots on x86_64 Linux

```sh
make -C dashboard dev-env-docs-screenshots-build
pnpm --dir dashboard capture:guides
```

This command covers the CLI and database guides, GraphQL Actions, remote
schemas, native queries, computed fields, and event triggers. It also covers
Auth settings and permissions, Storage settings and permissions, and the
local database setup for auto-embeddings. The event, Action, and remote schema
captures use fixture functions in the temporary project, not external
services. The permissions pages also reuse form screenshots from
`capture:tutorials`.

The antivirus capture starts ClamAV as a private Run service. It uses only
the EICAR test signature, so ClamAV does not need to download a signature
database. Playwright checks that a clean upload succeeds, the EICAR upload
is rejected, and GraphQL returns the detection record. To refresh only the
four antivirus screenshots, run `pnpm --dir dashboard capture:antivirus`.

The local capture does not cover Cloud screens such as deployments, backups,
Grafana, or the one-click antivirus install. It also leaves external provider
portals and generated AI results unchanged.

The capture commands use the full local dashboard in dark mode. They use ports
8443 (HTTPS) and 55432 (PostgreSQL). Set `DOCS_SCREENSHOT_HTTP_PORT` or
`DOCS_SCREENSHOT_POSTGRES_PORT` if those ports are in use. Failed Playwright
runs save a trace in `dashboard/test-results/docs-screenshots/`.

### Previewing screenshots on macOS

On Apple silicon, the dev shell doesn't bundle Chromium. To preview changes
without writing baselines, run `capture:check` with a native Chromium
executable. If Docker runs in a VM, use a temporary directory it can mount.
From the repository root in the screenshot dev shell, run:

```sh
make -C dashboard dev-env-docs-screenshots-build
mkdir -p tmp
TMPDIR="$PWD/tmp" \
  DOCS_SCREENSHOT_CHROMIUM_EXECUTABLE=/Applications/Chromium.app/Contents/MacOS/Chromium \
  pnpm --dir dashboard capture:check
```

Expect pixel differences on macOS. Review the report under
`dashboard/test-results/` and [update the screenshots from CI](#updating-dashboard-screenshots-from-ci).

### Checking the screenshot baselines

CI runs `pnpm --dir dashboard capture:check` on an x86_64 Linux runner.
Playwright retries the initial navigation if dashboard stylesheets fail to
load. Before each screenshot, it checks the stylesheets again and waits up
to five seconds for two consecutive frames to match. If a test fails, the
check still compares the available captures and reports missing ones. It
never updates the docs.

Playwright captures PNGs. The docs use lossless WebP images as baselines.
The check compares decoded pixels and ignores metadata and compression.
For each pixel, it takes the largest absolute difference across the red,
green, blue, and alpha channels. It ignores differences of 2 or less and
adds the rest. The total must not exceed 512. To allow for antialiasing
on icon edges, up to two pixels can differ by more than 40 out of 255.
Those pixels still count toward the total, and no difference can exceed
64. Different dimensions, missing images, and unexpected captures also
fail the check.

CI logs the total and peak differences even for captures within the limits.
To measure rendering noise before changing the limits, compare the logs for
five runs of the same commit on separate reference runners. The job summary
lists mismatches. Download `dashboard-doc-screenshot-differences` for the
expected WebP images, actual PNGs, and any Playwright failure traces.
For images of the same size, the PNGs in `diff/` highlight pixels above
the noise floor in pink.

To reproduce the check, use the screenshot dev shell on x86_64 Linux and
build the images with `make -C dashboard dev-env-docs-screenshots-build`.
Use `pnpm --dir dashboard capture:all` to refresh all baselines intentionally.
Refresh commands encode only new or changed captures as lossless WebP.
They leave matching files unchanged and skip a suite if its tests fail.
On other platforms, [use the CI artifact](#updating-dashboard-screenshots-from-ci).

### Adding screenshot captures

Under `dashboard/e2e/docs-screenshots/`, mirror the source page's path relative
to `docs/src/content/docs/`, replacing `.mdx` with `.capture.ts`:

```text
getting-started/
  quickstart/react.capture.ts
  tutorials/react/
    4-graphql-operations.capture.ts
    5-file-uploads.capture.ts
```

When pages share screenshots, write one capture under the page that supplies
the steps, rather than duplicating it for each page. The React pages above
supply the steps for the shared quickstart and tutorial images. Keep each
capture independent of the other specs. Playwright discovers nested specs
automatically. Register the expected `.png` paths in `capture.sh`. Link
to the corresponding `.webp` files in the docs. For example, a capture
named `cli/local-dashboard.png` becomes `/images/cli/local-dashboard.webp`.

Keep live timestamps, generated IDs, and secrets out of the capture where
possible. If a guide needs to show them, use example values for the
screenshot without changing the live assertions.

## Generated Documentation

Some documentation pages under `src/content/docs/`, along with the spec and schema copies under
`public/`, are generated from source and committed to the repo, so `pnpm dev`/`pnpm build`
use them as-is. Run `pnpm generate` only after changing one of their sources, then commit the
result:

| Source changed                                                   | Regenerated output                                   |
| ---------------------------------------------------------------- | ---------------------------------------------------- |
| CLI command tree (`cli/`; see `internal/lib/clidocs`)            | `reference/cli/commands.mdx`                         |
| `packages/nhost-js` (TypeDoc)                                    | `reference/javascript/nhost-js/**`                   |
| `packages/nhost-swift` (Swift symbol graph)                      | `reference/swift/nhost-swift/api/**`                 |
| OpenAPI schemas (auth, storage)                                  | `src/schemas/*.yaml`, `public/openapi/*.{yaml,json}` |
| Cloud GraphQL schema (`cli/mcp/resources/cloud_schema*.graphql`) | `public/graphql/*.graphql`                           |
| PostgreSQL extension manifest (`services/postgres/plugins.md`)   | `products/database/extensions.mdx`                   |

Run it in the docs Nix dev shell (`nix develop .#docs`, which provides the `cli` binary)
on Linux — the TypeDoc/OpenAPI steps use GNU `sed`, which misbehaves on macOS.

### Swift API reference

From the repository root, run `nix develop .#docs -c pnpm --dir docs generate:swift`
to rebuild just the Swift reference. Commit the generated Markdown. To check for
drift without writing files, append `--check`.

SwiftPM emits a symbol graph for the `Nhost` target. Edit signatures, documentation
comments, and fenced Swift examples in the SDK, not in the generated pages. Keep
the guides one directory above `api/` for workflows that span multiple calls.

Linux generates the shared pages and keeps the committed `api/apple.md`. Run the
command on macOS with Xcode to include the Keychain and bounded transport APIs.
The Linux docs check verifies the shared pages. The Apple SwiftPM job checks
all pages. Neither the site build nor the preview server needs Swift.

### Testing the CLI reference generator

The CLI reference generator (`internal/lib/clidocs`) has golden-file tests: they render a
sample command tree and compare it to `internal/lib/clidocs/testdata/commands.golden`. The
full import path lets you run them from any directory (e.g. this `docs/` folder):

```bash
go test github.com/nhost/nhost/internal/lib/clidocs                  # run
UPDATE_GOLDEN=1 go test github.com/nhost/nhost/internal/lib/clidocs  # update the golden after an intended change
```

CI runs these via `cli_checks` (it watches `internal/lib/clidocs/**`), so any change to the
generated output fails the build until the golden is regenerated and committed.
