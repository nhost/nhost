// @astrojs/mdx/server.js is aliased in astro.config.mjs, as docs doesn't list
// @astrojs/mdx, so TypeScript can't find its types on its own.
declare module '@astrojs/mdx/server.js' {
  import type { SSRLoadedRendererValue } from 'astro';

  const renderer: SSRLoadedRendererValue;
  export default renderer;
}
