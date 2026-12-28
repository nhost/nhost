import { type CollectionEntry, getCollection } from 'astro:content';
import type { APIRoute, GetStaticPaths } from 'astro';
import { pageToMarkdown } from '../utils/page-markdown';

// Serves every docs page as Markdown at its URL plus `.md`, e.g.
// /products/auth -> /products/auth.md and / -> /index.md. The body is the
// rendered page converted back to Markdown (src/utils/page-markdown.ts), so MDX
// components come out as plain Markdown.

export const prerender = true;

export const getStaticPaths = (async () => {
  const entries = await getCollection('docs', (entry) => !entry.data.draft);
  return entries.map((entry) => ({
    params: { slug: entry.id },
    props: { entry },
  }));
}) satisfies GetStaticPaths;

export const GET: APIRoute<{ entry: CollectionEntry<'docs'> }> = async (
  context,
) => {
  const { entry } = context.props;
  const { hero, title, description } = entry.data;
  const segments = [`# ${hero?.title || title}`];
  const summary = hero?.tagline || description;
  if (summary) segments.push(`> ${summary}`);
  // Points an agent that landed on one page at the rest of the docs.
  const index = new URL('/llms.txt', context.site);
  segments.push(
    `> For AI agents: ${index} lists every page of the Nhost docs. Add \`.md\` to any docs URL for its Markdown version.`,
  );
  segments.push(await pageToMarkdown(entry, context));

  return new Response(`${segments.join('\n\n')}\n`, {
    headers: { 'Content-Type': 'text/markdown; charset=utf-8' },
  });
};
