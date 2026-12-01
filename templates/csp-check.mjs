// Fails when an HTML page needs a script that a template's vercel.json CSP,
// script-src 'self', blocks: a script with no src or a src on another origin,
// or an on* event handler attribute. Run it from the template's frontend,
// whose node_modules provides happy-dom.
//
//   node templates/csp-check.mjs dist/index.html
import { readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';

const require = createRequire(join(process.cwd(), 'package.json'));
const { Window } = await import(
  pathToFileURL(require.resolve('happy-dom')).href
);

const site = 'https://site.invalid';
const window = new Window({ url: site });
const blocked = [];

for (const file of process.argv.slice(2)) {
  const document = new window.DOMParser().parseFromString(
    readFileSync(file, 'utf8'),
    'text/html',
  );

  for (const element of document.querySelectorAll('*')) {
    const handlers = element
      .getAttributeNames()
      .filter((name) => name.startsWith('on'));
    if (handlers.length > 0) {
      blocked.push(`${file}: <${element.localName} ${handlers.join(' ')}>`);
    }

    if (element.localName === 'script') {
      const src = element.getAttribute('src');
      if (src === null) {
        blocked.push(`${file}: <script> with no src`);
      } else if (new URL(src, site).origin !== site) {
        blocked.push(`${file}: <script src="${src}">`);
      }
    }
  }
}

await window.happyDOM.close();

if (blocked.length > 0) {
  console.error(
    `The CSP in vercel.json blocks script the page needs:\n${blocked.join('\n')}`,
  );
  process.exitCode = 1;
}
