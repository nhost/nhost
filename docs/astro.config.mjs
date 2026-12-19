// @ts-check

import { realpathSync } from 'node:fs';
import { readFile, writeFile } from 'node:fs/promises';
import { createRequire } from 'node:module';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import sitemap from '@astrojs/sitemap';
import starlight from '@astrojs/starlight';
import vercel from '@astrojs/vercel';
import { defineConfig } from 'astro/config';
import starlightLlmsTxt from 'starlight-llms-txt';
import starlightSidebarTopics from 'starlight-sidebar-topics';
import starlightOpenAPI, {
  createOpenAPISidebarGroup,
} from './src/plugins/starlight-openapi/index.ts';

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// Keeps the per-page Markdown versions (src/pages/[...slug].md.ts) out of
// search results, so the HTML page is the one that gets indexed. The Vercel
// adapter drops response headers from prerendered routes, so the header is
// added as a rule in the Build Output config the adapter has just written
// (the adapter's astro:build:done runs before other integrations').
// /install-mcp.md is a hand-written file, not a page copy, and is left as is.
function noindexMarkdownPages() {
  /** @type {URL} */
  let root;
  return {
    name: 'noindex-markdown-pages',
    hooks: {
      /** @param {{ config: { root: URL } }} options */
      'astro:config:done': ({ config }) => {
        root = config.root;
      },
      'astro:build:done': async () => {
        const file = new URL('./.vercel/output/config.json', root);
        const config = JSON.parse(await readFile(file, 'utf8'));
        const filesystem = config.routes.findIndex(
          (/** @type {{ handle?: string }} */ route) =>
            route.handle === 'filesystem',
        );
        if (filesystem === -1) {
          throw new Error(`no filesystem handle in ${file.pathname}`);
        }
        config.routes.splice(filesystem, 0, {
          src: '^/(?!install-mcp\\.md$).+\\.md$',
          headers: { 'X-Robots-Tag': 'noindex' },
          continue: true,
        });
        await writeFile(file, JSON.stringify(config, null, 2));
      },
    },
  };
}

// Create sidebar groups for OpenAPI schemas
const authAPISidebarGroup = createOpenAPISidebarGroup();
const storageAPISidebarGroup = createOpenAPISidebarGroup();

// https://astro.build/config
export default defineConfig({
  site: 'https://docs.nhost.io',
  // Serve URLs without a trailing slash (e.g. /products/auth, not /products/auth/).
  // Keeps the Starlight canonical tag and internal links in the no-slash form, and
  // makes the Vercel adapter emit 308 redirects from old `/path/` URLs so already
  // indexed pages and external backlinks keep working.
  trailingSlash: 'never',
  redirects: {
    // Short, memorable URL for the MCP onboarding file. The file itself lives at
    // /install-mcp.md (in public/) so browsers render it inline and curl gets
    // text/markdown; this redirect lets us share the extension-less form. curl -L
    // follows the redirect, so `curl -fsSL https://docs.nhost.io/install-mcp | claude`
    // still works.
    '/install-mcp': '/install-mcp.md',
    // Short, memorable entry point to the human-facing MCP overview.
    '/mcp': '/platform/cli/mcp',
    // Renamed during the GraphQL docs neutralization, so existing links and
    // indexed URLs keep working.
    '/products/graphql/configuring-hasura': '/products/graphql/configuration',
    // Preserve legacy Graphite URLs while documenting it separately from the AI service.
    '/products/ai/enabling-service': '/products/graphite/enabling-service',
    '/products/ai/local-development': '/products/graphite/local-development',
    '/products/ai/assistants': '/products/graphite/assistants',
    // The old AI GraphQL children documented Graphite's remote schema. The
    // /reference/graphql/ai landing now describes the current AI tables.
    '/reference/graphql/ai/query/assistant':
      '/reference/graphql/graphite/query/assistant',
    '/reference/graphql/ai/query/assistants':
      '/reference/graphql/graphite/query/assistants',
    '/reference/graphql/ai/query/session':
      '/reference/graphql/graphite/query/session',
    '/reference/graphql/ai/query/session-messages':
      '/reference/graphql/graphite/query/session-messages',
    '/reference/graphql/ai/query/sessions':
      '/reference/graphql/graphite/query/sessions',
    '/reference/graphql/ai/mutation/insert-assistant':
      '/reference/graphql/graphite/mutation/insert-assistant',
    '/reference/graphql/ai/mutation/update-assistant':
      '/reference/graphql/graphite/mutation/update-assistant',
    '/reference/graphql/ai/mutation/delete-assistant':
      '/reference/graphql/graphite/mutation/delete-assistant',
    '/reference/graphql/ai/mutation/start-session':
      '/reference/graphql/graphite/mutation/start-session',
    '/reference/graphql/ai/mutation/delete-session':
      '/reference/graphql/graphite/mutation/delete-session',
    '/reference/graphql/ai/mutation/send-message':
      '/reference/graphql/graphite/mutation/send-message',
    '/reference/graphql/ai/mutation/start-dev-session':
      '/reference/graphql/graphite/mutation/start-dev-session',
    '/reference/graphql/ai/mutation/send-dev-message':
      '/reference/graphql/graphite/mutation/send-dev-message',
  },
  // Astro 6.4 moved the GFM default onto the new `markdown.processor` (unified())
  // and left the legacy `markdown.gfm` flag undefined-by-default. But
  // @astrojs/mdx@5.0.6 still reads the legacy flag rather than the processor, so
  // without this our .mdx content loses GitHub-Flavored Markdown (notably tables).
  // `markdown.gfm` is deprecated and emits a warning, but it's currently the only
  // lever that reaches the MDX pipeline. Remove this once @astrojs/mdx adopts the
  // processor model (then the gfm-on default applies automatically).
  markdown: {
    gfm: true,
  },
  adapter: vercel({
    includeFiles: [
      './src/assets/fonts/Inter-Regular.ttf',
      './src/assets/fonts/Inter-SemiBold.ttf',
      './src/assets/fonts/Inter-Bold.ttf',
      './src/assets/logo/dark.svg',
    ],
  }),
  cacheDir: path.resolve(__dirname, '.astro'),
  vite: {
    cacheDir: path.resolve(__dirname, '.vite'),
    resolve: {
      alias: {
        '@components': path.resolve(__dirname, './src/components'),
        // The JSX renderer src/utils/page-markdown.ts renders MDX pages with,
        // as starlight-llms-txt does. @astrojs/mdx comes with Starlight, so it
        // is resolved from starlight-llms-txt: listing it in package.json makes
        // pnpm write a lockfile entry without its peers, which won't install.
        // Resolved from the package's real path: pnpm links its dependencies
        // beside it there, not beside the node_modules/starlight-llms-txt link.
        '@astrojs/mdx/server.js': createRequire(
          realpathSync(
            path.resolve(
              __dirname,
              './node_modules/starlight-llms-txt/index.ts',
            ),
          ),
        ).resolve('@astrojs/mdx/server.js'),
      },
    },
  },
  integrations: [
    // Generate sitemap-index.xml / sitemap-0.xml at build time so search engines
    // can discover every page. Starlight auto-injects the `<link rel="sitemap">`
    // tag when this integration is present, and robots.txt points crawlers at it.
    sitemap(),
    noindexMarkdownPages(),
    starlight({
      title: 'Nhost Documentation',
      logo: {
        light: './src/assets/logo/light.svg',
        dark: './src/assets/logo/dark.svg',
        replacesTitle: true,
      },
      customCss: ['./src/styles/custom.css'],
      social: [
        { icon: 'x.com', label: 'Twitter', href: 'https://twitter.com/nhost' },
        { icon: 'github', label: 'GitHub', href: 'https://github.com/nhost' },
        {
          icon: 'linkedin',
          label: 'LinkedIn',
          href: 'https://www.linkedin.com/company/nhost',
        },
      ],
      components: {
        Header: './src/components/Header.astro',
        Head: './src/components/Head.astro',
        PageTitle: './src/components/PageTitle.astro',
        TableOfContents: './src/components/TableOfContents.astro',
      },
      plugins: [
        // Emits /llms.txt, /llms-full.txt and /llms-small.txt.
        starlightLlmsTxt({
          projectName: 'Nhost',
          description:
            "Nhost is a managed backend platform providing a Postgres database with pgvector, an instant role-based GraphQL API, authentication, file storage, serverless functions, custom containers and an AI toolkit. It is built to be a backend for agentic AI: the Backend MCP Server exposes a project's GraphQL API to MCP clients with every operation running under the calling user's own permissions, agents authenticate through Nhost's OAuth2/OIDC provider, and embeddings live in the same Postgres database as the rest of the application.",
          details: [
            'Notes for interpreting these docs:',
            '',
            '- Every project is addressed by a `subdomain` and a `region`, which together form service URLs such as `https://{subdomain}.auth.{region}.nhost.run/v1`.',
            '- The GraphQL API is generated from your Postgres schema, with role-based permissions declared as metadata rather than written in application code.',
            "- Two engines can serve that API. Constellation is Nhost's own GraphQL engine, a Hasura-compatible drop-in replacement that runs the same traffic on around 90% less memory. It is alpha and opt-in today: enabled per project through an `[experimental.constellation]` block in `nhost.toml`, running alongside Hasura rather than replacing it, and set to become the default over time. Both engines expose the same API, so these docs say 'the GraphQL API' rather than naming an engine.",
            "- Nhost has two MCP servers. The Backend MCP Server exposes a project's own GraphQL API to assistants, authenticating end users through Nhost Auth so every operation runs with that user's permissions. The CLI MCP server runs locally, authenticates as you, and manages local and Nhost Cloud projects; its Cloud schema is linked below.",
            '- The `@nhost/nhost-js` SDK is the primary client and wraps auth, storage, GraphQL and functions in a single client.',
            '- The Auth and Storage REST APIs have machine-readable OpenAPI specs; see the optional links below rather than inferring endpoints from prose.',
          ].join('\n'),
          // `minify` only strips asides and collapses whitespace, it never drops
          // pages, so llms-small.txt came out within a few percent of the full
          // file. Excluding these keeps it to the hand-written guides.
          exclude: ['reference/**', 'getting-started/tutorials/**'],
          // The Auth/Storage reference pages are virtual routes from
          // starlight-openapi, not content collection entries, so llms-full.txt
          // can't include them. Link the raw specs, published by gen.sh.
          optionalLinks: [
            {
              label: 'Auth API OpenAPI specification',
              url: 'https://docs.nhost.io/openapi/auth.json',
              description:
                'Complete OpenAPI 3.0 spec for the Nhost Authentication API. Also served as YAML at /openapi/auth.yaml.',
            },
            {
              label: 'Storage API OpenAPI specification',
              url: 'https://docs.nhost.io/openapi/storage.json',
              description:
                'Complete OpenAPI 3.0 spec for the Nhost Storage API. Also served as YAML at /openapi/storage.yaml.',
            },
            {
              label: 'Nhost Cloud management GraphQL schema',
              url: 'https://docs.nhost.io/graphql/cloud-with-mutations.graphql',
              description:
                'Schema the CLI MCP server uses to manage Nhost Cloud: list organizations and regions, create, rename, pause, resume, and delete projects, and update project config. Read-only variant at /graphql/cloud.graphql.',
            },
            {
              label: 'Nhost website',
              url: 'https://nhost.io',
              description: 'Product overview, pricing and customer stories.',
            },
          ],
        }),
        starlightOpenAPI([
          {
            base: 'reference/auth',
            schema: './src/schemas/auth.yaml',
            sidebar: {
              label: 'Auth API',
              collapsed: true,
              group: authAPISidebarGroup,
              operations: {
                labels: 'path',
                badges: true,
              },
            },
          },
          {
            base: 'reference/storage',
            schema: './src/schemas/storage.yaml',
            sidebar: {
              label: 'Storage API',
              collapsed: true,
              group: storageAPISidebarGroup,
              operations: {
                labels: 'path',
                badges: true,
              },
            },
          },
        ]),
        starlightSidebarTopics(
          [
            // Getting Started
            {
              id: 'getting-started',
              label: 'Getting Started',
              link: '/getting-started',
              items: [
                { label: 'Getting Started', slug: 'getting-started' },
                {
                  label: 'Quickstart',
                  collapsed: false,
                  items: [
                    { slug: 'getting-started/quickstart/react' },
                    { slug: 'getting-started/quickstart/nextjs' },
                    { slug: 'getting-started/quickstart/vue' },
                    { slug: 'getting-started/quickstart/sveltekit' },
                    { slug: 'getting-started/quickstart/reactnative' },
                  ],
                },
                {
                  label: 'Local Development',
                  collapsed: false,
                  items: [{ slug: 'getting-started/local-development/cli' }],
                },
                {
                  label: 'Tutorials',
                  collapsed: false,
                  items: [
                    {
                      label: 'React',
                      collapsed: true,
                      items: [
                        {
                          slug: 'getting-started/tutorials/react/1-introduction',
                        },
                        {
                          slug: 'getting-started/tutorials/react/2-protected-routes',
                        },
                        {
                          slug: 'getting-started/tutorials/react/3-user-authentication',
                        },
                        {
                          slug: 'getting-started/tutorials/react/4-graphql-operations',
                        },
                        {
                          slug: 'getting-started/tutorials/react/5-file-uploads',
                        },
                      ],
                    },
                    {
                      label: 'Next.js',
                      collapsed: true,
                      items: [
                        {
                          slug: 'getting-started/tutorials/nextjs/1-introduction',
                        },
                        {
                          slug: 'getting-started/tutorials/nextjs/2-protected-routes',
                        },
                        {
                          slug: 'getting-started/tutorials/nextjs/3-user-authentication',
                        },
                        {
                          slug: 'getting-started/tutorials/nextjs/4-graphql-operations',
                        },
                        {
                          slug: 'getting-started/tutorials/nextjs/5-file-uploads',
                        },
                      ],
                    },
                    {
                      label: 'Vue',
                      collapsed: true,
                      items: [
                        {
                          slug: 'getting-started/tutorials/vue/1-introduction',
                        },
                        {
                          slug: 'getting-started/tutorials/vue/2-protected-routes',
                        },
                        {
                          slug: 'getting-started/tutorials/vue/3-user-authentication',
                        },
                        {
                          slug: 'getting-started/tutorials/vue/4-graphql-operations',
                        },
                        {
                          slug: 'getting-started/tutorials/vue/5-file-uploads',
                        },
                      ],
                    },
                    {
                      label: 'Svelte',
                      collapsed: true,
                      items: [
                        {
                          slug: 'getting-started/tutorials/svelte/1-introduction',
                        },
                        {
                          slug: 'getting-started/tutorials/svelte/2-protected-routes',
                        },
                        {
                          slug: 'getting-started/tutorials/svelte/3-user-authentication',
                        },
                        {
                          slug: 'getting-started/tutorials/svelte/4-graphql-operations',
                        },
                        {
                          slug: 'getting-started/tutorials/svelte/5-file-uploads',
                        },
                      ],
                    },
                    {
                      label: 'React Native',
                      collapsed: true,
                      items: [
                        {
                          slug: 'getting-started/tutorials/reactnative/1-introduction',
                        },
                        {
                          slug: 'getting-started/tutorials/reactnative/2-protected-routes',
                        },
                        {
                          slug: 'getting-started/tutorials/reactnative/3-user-authentication',
                        },
                        {
                          slug: 'getting-started/tutorials/reactnative/4-graphql-operations',
                        },
                        {
                          slug: 'getting-started/tutorials/reactnative/5-file-uploads',
                        },
                        {
                          slug: 'getting-started/tutorials/reactnative/6-sign-in-with-apple',
                        },
                      ],
                    },
                  ],
                },
              ],
            },
            // Products Overview
            {
              id: 'products',
              label: 'Products',
              link: '/products',
              icon: 'puzzle',
              items: [{ slug: 'products' }],
            },
            // Products - Each product is its own topic
            {
              id: 'products-database',
              label: 'Database',
              link: '/products/database',
              icon: 'seti:db',
              items: [
                { label: 'Database', slug: 'products/database' },
                {
                  label: 'Guides',
                  collapsed: false,
                  items: [
                    { slug: 'products/database/configuring-postgres' },
                    { slug: 'products/database/backups' },
                    { slug: 'products/database/access' },
                    { slug: 'products/database/extensions' },
                    { slug: 'products/database/native-queries' },
                    { slug: 'products/database/performance' },
                    { slug: 'products/database/upgrade-major' },
                  ],
                },
              ],
            },
            {
              id: 'products-graphql',
              label: 'GraphQL',
              link: '/products/graphql',
              icon: 'seti:graphql',
              items: [
                { label: 'GraphQL', slug: 'products/graphql' },
                {
                  label: 'Configuration',
                  collapsed: false,
                  items: [
                    { slug: 'products/graphql/configuration' },
                    {
                      label: 'Permissions',
                      collapsed: false,
                      items: [
                        { slug: 'products/graphql/permissions' },
                        { slug: 'products/graphql/permissions/rule-editor' },
                        {
                          slug: 'products/graphql/permissions/permission-variables',
                        },
                        { slug: 'products/graphql/permissions/examples' },
                      ],
                    },
                    { slug: 'products/graphql/computed-fields' },
                    { slug: 'products/graphql/remote-schemas' },
                    { slug: 'products/graphql/actions' },
                    { slug: 'products/graphql/advanced-features' },
                    { slug: 'products/graphql/constellation' },
                  ],
                },
                {
                  label: 'Guides',
                  collapsed: false,
                  items: [
                    { slug: 'products/graphql/guides/react-apollo' },
                    { slug: 'products/graphql/guides/react-query' },
                    { slug: 'products/graphql/guides/react-urql' },
                    { slug: 'products/graphql/guides/codegen-nhost' },
                    { slug: 'products/graphql/guides/stripe' },
                    {
                      slug: 'products/graphql/guides/session-aware-computed-fields',
                    },
                  ],
                },
              ],
            },
            {
              id: 'products-auth',
              label: 'Auth',
              link: '/products/auth',
              icon: 'seti:lock',
              items: [
                { label: 'Auth', slug: 'products/auth' },
                {
                  label: 'Configuration',
                  collapsed: false,
                  items: [
                    { slug: 'products/auth/users' },
                    { slug: 'products/auth/client_and_redirect_urls' },
                    { slug: 'products/auth/jwt' },
                    { slug: 'products/auth/email-templates' },
                    { slug: 'products/auth/gravatar' },
                    { slug: 'products/auth/controlling-user-creation' },
                  ],
                },
                {
                  label: 'Sign In Methods',
                  collapsed: false,
                  items: [
                    {
                      label: 'Providers',
                      collapsed: true,
                      items: [
                        { slug: 'products/auth/providers' },
                        { slug: 'products/auth/providers/sign-in-provider' },
                        { slug: 'products/auth/providers/tokens' },
                        { slug: 'products/auth/providers/connect' },
                        { slug: 'products/auth/providers/idtokens' },
                        {
                          label: 'Configuration',
                          collapsed: true,
                          items: [
                            { slug: 'products/auth/providers/sign-in-apple' },
                            { slug: 'products/auth/providers/sign-in-azuread' },
                            {
                              slug: 'products/auth/providers/sign-in-bitbucket',
                            },
                            { slug: 'products/auth/providers/sign-in-discord' },
                            { slug: 'products/auth/providers/sign-in-entraid' },
                            {
                              slug: 'products/auth/providers/sign-in-facebook',
                            },
                            { slug: 'products/auth/providers/sign-in-github' },
                            { slug: 'products/auth/providers/sign-in-gitlab' },
                            { slug: 'products/auth/providers/sign-in-google' },
                            {
                              slug: 'products/auth/providers/sign-in-linkedin',
                            },
                            { slug: 'products/auth/providers/sign-in-spotify' },
                            { slug: 'products/auth/providers/sign-in-strava' },
                            { slug: 'products/auth/providers/sign-in-twitch' },
                            {
                              slug: 'products/auth/providers/sign-in-windowslive',
                            },
                            { slug: 'products/auth/providers/sign-in-workos' },
                          ],
                        },
                      ],
                    },
                    { slug: 'products/auth/sign-in-email-password' },
                    { slug: 'products/auth/mfa' },
                    {
                      label: 'One-Time Passwords',
                      collapsed: true,
                      items: [
                        { slug: 'products/auth/otp/email' },
                        { slug: 'products/auth/otp/sms' },
                      ],
                    },
                    { slug: 'products/auth/sign-in-magic-link' },
                    { slug: 'products/auth/sign-in-anonymous' },
                    { slug: 'products/auth/webauthn' },
                  ],
                },
                {
                  label: 'Security',
                  collapsed: false,
                  items: [
                    { slug: 'products/auth/pkce' },
                    { slug: 'products/auth/elevated-permissions' },
                    { slug: 'products/auth/bot-protection' },
                    { slug: 'products/auth/custom-jwts' },
                    { slug: 'products/auth/restricting_emails_and_domains' },
                  ],
                },
                {
                  label: 'OAuth2 / OIDC Provider',
                  collapsed: false,
                  items: [
                    { slug: 'products/auth/oauth2-provider' },
                    {
                      label: 'Authorization Flows',
                      collapsed: true,
                      items: [
                        {
                          label: 'Code Flow',
                          collapsed: true,
                          items: [
                            {
                              slug: 'products/auth/oauth2-provider/authorization-flow',
                            },
                            {
                              slug: 'products/auth/oauth2-provider/confidential-clients',
                            },
                            {
                              slug: 'products/auth/oauth2-provider/public-clients',
                            },
                            {
                              slug: 'products/auth/oauth2-provider/cimd-clients',
                            },
                          ],
                        },
                      ],
                    },
                    {
                      slug: 'products/auth/oauth2-provider/tokens-and-scopes',
                    },
                    { slug: 'products/auth/oauth2-provider/managing-clients' },
                    {
                      slug: 'products/auth/oauth2-provider/restricting-clients',
                    },
                  ],
                },
              ],
            },
            {
              id: 'products-storage',
              label: 'Storage',
              link: '/products/storage',
              icon: 'seti:folder',
              items: [
                { label: 'Storage', slug: 'products/storage' },
                {
                  label: 'Concepts',
                  collapsed: false,
                  items: [
                    { slug: 'products/storage/architecture' },
                    { slug: 'products/storage/buckets' },
                    { slug: 'products/storage/permissions' },
                    { slug: 'products/storage/image-transformation' },
                  ],
                },
                {
                  label: 'Guides',
                  collapsed: false,
                  items: [
                    { slug: 'products/storage/guides/file-operations' },
                    { slug: 'products/storage/guides/presigned-urls' },
                    { slug: 'products/storage/guides/display-images' },
                    {
                      slug: 'products/storage/guides/permissions-and-relationships',
                    },
                  ],
                },
                {
                  label: 'Platform',
                  collapsed: false,
                  items: [
                    { slug: 'products/storage/cdn' },
                    { slug: 'products/storage/antivirus' },
                  ],
                },
              ],
            },
            {
              id: 'products-run',
              label: 'Run',
              link: '/products/run',
              icon: 'seti:docker',
              items: [
                { label: 'Run', slug: 'products/run' },
                {
                  label: 'Guides',
                  collapsed: false,
                  items: [
                    { slug: 'products/run/getting-started' },
                    { slug: 'products/run/configuration' },
                    { slug: 'products/run/networking' },
                    { slug: 'products/run/health-checks' },
                    { slug: 'products/run/resources' },
                    { slug: 'products/run/registry' },
                    { slug: 'products/run/local-development' },
                    { slug: 'products/run/configuration-overlays' },
                    { slug: 'products/run/cli-deployments' },
                  ],
                },
              ],
            },
            {
              id: 'products-functions',
              label: 'Functions',
              link: '/products/functions',
              icon: 'seti:javascript',
              items: [
                { label: 'Functions', slug: 'products/functions' },
                {
                  label: 'Concepts',
                  collapsed: false,
                  items: [
                    { slug: 'products/functions/local-development' },
                    { slug: 'products/functions/runtimes' },
                    { slug: 'products/functions/logging' },
                    { slug: 'products/functions/metrics' },
                    { slug: 'products/functions/limits' },
                  ],
                },
                {
                  label: 'Guides',
                  collapsed: false,
                  items: [
                    { slug: 'products/functions/guides/getting-started' },
                    { slug: 'products/functions/guides/jwt-verification' },
                    { slug: 'products/functions/guides/custom-jwts' },
                    { slug: 'products/functions/guides/graphql-server' },
                    { slug: 'products/functions/guides/error-handling' },
                    { slug: 'products/functions/guides/nhost-sdk' },
                    { slug: 'products/functions/guides/cors' },
                  ],
                },
              ],
            },
            {
              id: 'products-events',
              label: 'Events',
              link: '/products/events',
              icon: 'seti:lightning',
              items: [
                { label: 'Events', slug: 'products/events' },
                {
                  label: 'Configuration',
                  collapsed: false,
                  items: [
                    { slug: 'products/events/event-triggers' },
                    { slug: 'products/events/cron-triggers' },
                    {
                      slug: 'products/events/one-off-scheduled-events',
                    },
                    { slug: 'products/events/transformations' },
                    { slug: 'products/events/retry-configuration' },
                  ],
                },
                {
                  label: 'Guides',
                  collapsed: false,
                  items: [
                    { slug: 'products/events/guides/webhook-security' },
                    {
                      slug: 'products/events/guides/community-notifications',
                    },
                    {
                      slug: 'products/events/guides/stale-todo-cleanup',
                    },
                    {
                      slug: 'products/events/guides/broadcast-notifications',
                    },
                  ],
                },
              ],
            },
            {
              id: 'products-ai',
              label: 'AI',
              link: '/products/ai',
              icon: 'star',
              items: [
                { label: 'AI', slug: 'products/ai' },
                { slug: 'products/ai/auto-embeddings' },
                {
                  label: 'Agents',
                  collapsed: false,
                  items: [
                    { slug: 'products/ai/agents' },
                    { slug: 'products/ai/agents/managing-agents' },
                    { slug: 'products/ai/agents/sessions-and-streaming' },
                    { slug: 'products/ai/agents/context-management' },
                    { slug: 'products/ai/agents/tools' },
                  ],
                },
                {
                  label: 'Backend MCP Server',
                  collapsed: false,
                  items: [
                    { slug: 'products/ai/mcp' },
                    { slug: 'products/ai/mcp/authentication' },
                    { slug: 'products/ai/mcp/deployment' },
                    { slug: 'products/ai/mcp/permissions' },
                    { slug: 'products/ai/mcp/configuration' },
                    {
                      label: 'Connecting Clients',
                      collapsed: false,
                      items: [
                        { slug: 'products/ai/mcp/clients' },
                        { slug: 'products/ai/mcp/clients/claude' },
                        { slug: 'products/ai/mcp/clients/cursor' },
                        { slug: 'products/ai/mcp/clients/other' },
                      ],
                    },
                  ],
                },
              ],
            },
            {
              id: 'products-graphite',
              label: 'Graphite (Deprecated)',
              link: '/products/graphite',
              icon: 'open-book',
              items: [
                { label: 'Graphite', slug: 'products/graphite' },
                { slug: 'products/graphite/enabling-service' },
                { slug: 'products/graphite/local-development' },
                { slug: 'products/graphite/auto-embeddings' },
                { slug: 'products/graphite/assistants' },
              ],
            },
            // Platform
            {
              id: 'platform',
              label: 'Platform',
              link: '/platform',
              icon: 'laptop',
              items: [
                {
                  label: 'Cloud',
                  collapsed: false,
                  items: [
                    { slug: 'platform/cloud' },
                    { slug: 'platform/cloud/subdomain' },
                    { slug: 'platform/cloud/compute-resources' },
                    { slug: 'platform/cloud/service-replicas' },
                    { slug: 'platform/cloud/metrics' },
                    { slug: 'platform/cloud/logs' },
                    { slug: 'platform/cloud/environment-variables' },
                    { slug: 'platform/cloud/secrets' },
                    { slug: 'platform/cloud/deployments' },
                    { slug: 'platform/cloud/custom-domains' },
                    { slug: 'platform/cloud/rate-limits' },
                    { slug: 'platform/cloud/tls' },
                    { slug: 'platform/cloud/billing' },
                  ],
                },
                {
                  label: 'Development',
                  collapsed: false,
                  items: [
                    { slug: 'platform/cli' },
                    { slug: 'platform/cli/local-development' },
                    { slug: 'platform/cli/cloud-development' },
                    { slug: 'platform/cli/subdomain' },
                    { slug: 'platform/cli/multiple-projects' },
                    { slug: 'platform/cli/configuration-overlays' },
                    { slug: 'platform/cli/seeds' },
                    { slug: 'platform/cli/cloud-api' },
                    {
                      label: 'CLI MCP server',
                      collapsed: true,
                      items: [
                        { slug: 'platform/cli/mcp' },
                        { slug: 'platform/cli/mcp/development-setup' },
                        { slug: 'platform/cli/mcp/configuration' },
                        { slug: 'platform/cli/mcp/clients' },
                        { slug: 'platform/cli/mcp/troubleshooting' },
                      ],
                    },
                  ],
                },
                {
                  label: 'Self-Hosting',
                  collapsed: false,
                  items: [
                    { slug: 'platform/self-hosting' },
                    { slug: 'platform/self-hosting/community' },
                    { slug: 'platform/self-hosting/support' },
                    { slug: 'platform/self-hosting/dedicated' },
                  ],
                },
              ],
            },
            // Reference
            {
              id: 'reference',
              label: 'Reference',
              link: '/reference',
              icon: 'open-book',
              items: [
                { label: 'Reference', slug: 'reference' },
                { label: 'Configuration', slug: 'reference/configuration' },
                {
                  label: 'Backend Services',
                  collapsed: false,
                  items: [
                    authAPISidebarGroup,
                    storageAPISidebarGroup,
                    {
                      label: 'AI GraphQL',
                      collapsed: true,
                      items: [{ slug: 'reference/graphql/ai' }],
                    },
                    {
                      label: 'Graphite GraphQL (Deprecated)',
                      collapsed: true,
                      items: [
                        { slug: 'reference/graphql/graphite' },
                        {
                          label: 'Query',
                          collapsed: true,
                          items: [
                            {
                              slug: 'reference/graphql/graphite/query/assistant',
                            },
                            {
                              slug: 'reference/graphql/graphite/query/assistants',
                            },
                            {
                              slug: 'reference/graphql/graphite/query/session',
                            },
                            {
                              slug: 'reference/graphql/graphite/query/session-messages',
                            },
                            {
                              slug: 'reference/graphql/graphite/query/sessions',
                            },
                          ],
                        },
                        {
                          label: 'Mutation',
                          collapsed: true,
                          items: [
                            {
                              slug: 'reference/graphql/graphite/mutation/insert-assistant',
                            },
                            {
                              slug: 'reference/graphql/graphite/mutation/update-assistant',
                            },
                            {
                              slug: 'reference/graphql/graphite/mutation/delete-assistant',
                            },
                            {
                              slug: 'reference/graphql/graphite/mutation/start-session',
                            },
                            {
                              slug: 'reference/graphql/graphite/mutation/delete-session',
                            },
                            {
                              slug: 'reference/graphql/graphite/mutation/send-message',
                            },
                            {
                              slug: 'reference/graphql/graphite/mutation/start-dev-session',
                            },
                            {
                              slug: 'reference/graphql/graphite/mutation/send-dev-message',
                            },
                          ],
                        },
                      ],
                    },
                  ],
                },
                {
                  label: 'Client Libraries',
                  collapsed: false,
                  items: [
                    {
                      label: 'JavaScript',
                      collapsed: true,
                      items: [
                        {
                          label: 'nhost-js',
                          collapsed: true,
                          items: [
                            { slug: 'reference/javascript/nhost-js/main' },
                            {
                              slug: 'reference/javascript/nhost-js/ai',
                              label: 'AI',
                            },
                            { slug: 'reference/javascript/nhost-js/auth' },
                            { slug: 'reference/javascript/nhost-js/functions' },
                            { slug: 'reference/javascript/nhost-js/graphql' },
                            { slug: 'reference/javascript/nhost-js/storage' },
                            { slug: 'reference/javascript/nhost-js/session' },
                            { slug: 'reference/javascript/nhost-js/fetch' },
                          ],
                        },
                      ],
                    },
                  ],
                },
                {
                  label: 'CLI',
                  collapsed: false,
                  items: [
                    { label: 'Commands', slug: 'reference/cli/commands' },
                  ],
                },
                {
                  label: 'Templating',
                  collapsed: false,
                  items: [{ label: 'Kriti', slug: 'reference/kriti' }],
                },
              ],
            },
          ],
          {
            // Associate pages with topics
            topics: {
              reference: [
                '/reference/auth',
                '/reference/auth/**/*',
                '/reference/storage',
                '/reference/storage/**/*',
              ],
            },
          },
        ),
      ],
    }),
  ],
});
