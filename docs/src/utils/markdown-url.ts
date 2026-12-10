import { getCollection } from 'astro:content';

let markdownIds: Promise<Set<string>> | undefined;

// Path of the Markdown version served by src/pages/[...slug].md.ts, or
// undefined for pages outside the docs collection (404 and the
// starlight-openapi reference pages), which have no Markdown version.
// Starlight gives the root page the id '' while the collection calls it
// 'index'.
export async function getMarkdownPath(routeId: string | undefined) {
  if (routeId === undefined) return undefined;
  markdownIds ??= getCollection('docs', (entry) => !entry.data.draft).then(
    (entries) => new Set(entries.map((entry) => entry.id)),
  );
  const id = routeId || 'index';
  if (!(await markdownIds).has(id)) return undefined;
  return `/${id}.md`;
}
