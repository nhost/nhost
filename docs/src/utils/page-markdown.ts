import { type CollectionEntry, render } from 'astro:content';
import mdxServer from '@astrojs/mdx/server.js';
import type { APIContext } from 'astro';
import { experimental_AstroContainer } from 'astro/container';
import type { Element, ElementContent, Nodes, Parents, Root } from 'hast';
import { matches, select, selectAll } from 'hast-util-select';
import rehypeParse from 'rehype-parse';
import rehypeRemark from 'rehype-remark';
import remarkGfm from 'remark-gfm';
import remarkStringify from 'remark-stringify';
import { unified } from 'unified';

// Renders a docs page to HTML and converts it back to Markdown for its .md
// URL (src/pages/[...slug].md.ts). It follows starlight-llms-txt's
// entryToSimpleMarkdown, which llms-full.txt still uses, and fixes what an agent
// reading the page trips over:
//
// - code blocks are the exact source Expressive Code keeps for its copy button
//   (for a terminal block, whose copy text drops comments, its rendered lines),
//   so blank lines are not doubled, and a block's title becomes the fence's
//   `title="…"` instead of a loose line above it
// - a <Prompt> that sets data-prompt becomes a fenced block holding that text,
//   so where the prompt starts and ends is clear
// - headings lose their "Section titled …" anchor links
// - URLs in prose are not escaped as `https\://`

const container = await experimental_AstroContainer.create({
  renderers: [{ name: 'astro:jsx', ssr: mdxServer }],
});

function element(
  tagName: string,
  properties: Element['properties'],
  children: ElementContent[],
): Element {
  return { type: 'element', tagName, properties, children };
}

function text(node: Nodes): string {
  if (node.type === 'text') return node.value;
  if ('children' in node) return node.children.map(text).join('');
  return '';
}

// A <pre> the `pre` handler below turns into a fenced block as is.
function codeBlock(code: string, lang?: string, title?: string): Element {
  return element('pre', { dataCode: code, dataTitle: title }, [
    element('code', { className: lang ? [`language-${lang}`] : [] }, []),
  ]);
}

// Replaces every node matching `selector` with what `replace` returns, or
// drops it when that is undefined.
function replaceAll(
  tree: Root,
  selector: string,
  replace: (node: Element) => ElementContent | undefined,
) {
  const walk = (parent: Parents) => {
    const children: Nodes[] = parent.children;
    parent.children = children.flatMap((child): Nodes[] => {
      if (child.type === 'comment') return [];
      if (child.type !== 'element') return [child];
      if (matches(selector, child)) {
        const replacement = replace(child);
        return replacement ? [replacement] : [];
      }
      walk(child);
      return [child];
    }) as typeof parent.children;
  };
  walk(tree);
}

function simplifyPage() {
  return (tree: Root) => {
    replaceAll(tree, '.sl-anchor-link', () => undefined);
    // <CopyText>'s "Copy link" / "Copied!" tooltip.
    replaceAll(tree, '.copy-text-tooltip', () => undefined);

    // Only a <Prompt> that sets data-prompt to its plain text becomes a
    // fenced block; any other is converted like the rest of the page.
    replaceAll(tree, 'figure.prompt[data-prompt]', (figure) => {
      const prompt = String(figure.properties.dataPrompt);
      const label = figure.properties.dataPromptLabel;
      return codeBlock(prompt, 'text', label ? String(label) : undefined);
    });

    replaceAll(tree, '.expressive-code', (block) => {
      const pre = select('pre', block);
      const copy = select('button[data-code]', block);
      const title = select('figcaption .title', block);
      if (!pre || !copy) return block;
      // A terminal block's copy text has its comment lines removed, so its
      // code is read from the rendered lines, where a blank line is a bare
      // newline. Any other block's copy text is its source, stored with each
      // newline as U+007F.
      const code = select('figure.is-terminal', block)
        ? selectAll('.ec-line', block)
            .map((line) =>
              text(select('.code', line) ?? line).replace(/\n$/, ''),
            )
            .join('\n')
        : String(copy.properties.dataCode).replaceAll('\u007f', '\n');
      const lang = pre.properties.dataLanguage;
      return codeBlock(
        code,
        lang ? String(lang) : undefined,
        title ? text(title).trim() || undefined : undefined,
      );
    });

    // Starlight tabs become a list: each item is the tab's label followed by
    // its panel, as starlight-llms-txt does.
    replaceAll(tree, 'starlight-tabs', (tabsElement) => {
      const tabs = selectAll('[role="tab"]', tabsElement);
      const panels = selectAll('[role="tabpanel"]', tabsElement);
      const items = panels.map((panel, i) => {
        const label = tabs[i] ? text(tabs[i]).trim() : '';
        return element('li', {}, [
          element('p', {}, [{ type: 'text', value: label }]),
          panel,
        ]);
      });
      return element('ul', {}, items);
    });
  };
}

const toMarkdown = unified()
  .use(rehypeParse, { fragment: true })
  .use(simplifyPage)
  .use(rehypeRemark, {
    handlers: {
      pre(state, node) {
        const code = node.children.find(
          (child): child is Element =>
            child.type === 'element' && child.tagName === 'code',
        );
        const className = code?.properties.className;
        const lang = Array.isArray(className)
          ? className
              .map(String)
              .find((name) => name.startsWith('language-'))
              ?.slice('language-'.length)
          : undefined;
        const title = node.properties.dataTitle;
        const result = {
          type: 'code' as const,
          lang: lang ?? null,
          meta: title ? `title="${String(title).replaceAll('"', "'")}"` : null,
          value: String(node.properties.dataCode ?? text(node)).replace(
            /\n+$/,
            '',
          ),
        };
        state.patch(node, result);
        return result;
      },
    },
  })
  .use(remarkGfm)
  .use(remarkStringify);

// remark-stringify escapes the colon in a bare URL (`https\://`) so it isn't
// read as a GFM autolink. That is the reading we want, and the escape breaks
// the URL for anyone who copies it. Code is left alone: it is never escaped.
function unescapeUrls(markdown: string) {
  return markdown
    .split(/(^(?:```|~~~)[^\n]*\n[\s\S]*?^(?:```|~~~)[ \t]*$)/m)
    .map((part, i) =>
      i % 2 === 1 ? part : part.replace(/\b(https?)\\:\/\//g, '$1://'),
    )
    .join('');
}

export async function pageToMarkdown(
  entry: CollectionEntry<'docs'>,
  context: APIContext,
) {
  const { Content } = await render(entry);
  const html = await container.renderToString(Content, context);
  const file = await toMarkdown.process(html);
  return unescapeUrls(String(file).trim());
}
