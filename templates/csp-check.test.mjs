// Run from a template's frontend, like csp-check.mjs:
//
//   node --test ../../csp-check.test.mjs
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdtempSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';

const checker = fileURLToPath(new URL('csp-check.mjs', import.meta.url));

function check(html) {
  const file = join(mkdtempSync(join(tmpdir(), 'csp-check-')), 'index.html');
  writeFileSync(
    file,
    `<!doctype html><html><head></head><body>${html}</body></html>`,
  );
  return spawnSync(process.execPath, [checker, file], { encoding: 'utf8' });
}

const blocked = {
  'a script with no src': '<script>run()</script>',
  'a script tag split across lines':
    '<script\n  type="module"\n>run()</script>',
  'an uppercase script tag': '<SCRIPT>run()</SCRIPT>',
  'a src only in another attribute': '<script data-src="/a.js">run()</script>',
  'a quoted > before the src':
    '<script data-x="a>b" type="module">run()</script>',
  'a script from another origin':
    '<script type="module" src="https://cdn.example/a.js"></script>',
  'an event handler attribute':
    '<link rel="preload" as="style" href="/a.css" onload="this.rel=\'stylesheet\'">',
};

const allowed = {
  'a module script from the site':
    '<script type="module" crossorigin src="/assets/index.js"></script>',
  'a script tag split across lines with a src':
    '<script\n  type="module"\n  src="/assets/index.js"\n></script>',
  'no script at all': '<div id="app"></div>',
};

for (const [name, html] of Object.entries(blocked)) {
  test(`blocks ${name}`, () => {
    const { status, stderr } = check(html);
    assert.equal(status, 1, stderr);
    assert.match(stderr, /The CSP in vercel\.json blocks/);
  });
}

for (const [name, html] of Object.entries(allowed)) {
  test(`allows ${name}`, () => {
    const { status, stderr } = check(html);
    assert.equal(status, 0, stderr);
  });
}
