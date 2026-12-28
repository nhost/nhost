import { execFileSync } from 'node:child_process';
import {
  existsSync,
  mkdirSync,
  mkdtempSync,
  readdirSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const pages = {
  client: ['Client', 'main'],
  auth: ['Auth', 'auth'],
  'auth-models': ['Auth models', 'auth'],
  functions: ['Functions', 'functions'],
  graphql: ['GraphQL', 'graphql'],
  'graphql-cache': ['GraphQL cache', 'graphql-cache'],
  storage: ['Storage', 'storage'],
  session: ['Sessions', 'session'],
  fetch: ['HTTP and middleware', 'fetch'],
  apple: ['Apple platforms', 'session'],
};

function extractGraph() {
  const temp = mkdtempSync(join(tmpdir(), 'nhost-symbols-'));
  try {
    execFileSync(
      'swift',
      [
        'build',
        '--package-path',
        join(import.meta.dirname, '../../packages/nhost-swift'),
        '--scratch-path',
        join(temp, 'build'),
        '--target',
        'Nhost',
        '-Xswiftc',
        '-emit-symbol-graph',
        '-Xswiftc',
        '-emit-symbol-graph-dir',
        '-Xswiftc',
        temp,
      ],
      { stdio: 'inherit' },
    );
    return JSON.parse(readFileSync(join(temp, 'Nhost.symbols.json'), 'utf8'));
  } finally {
    rmSync(temp, { recursive: true, force: true });
  }
}

function pageFor(symbol) {
  const [type, member] = symbol.pathComponents;
  const [folder, file] = symbol.location.uri
    .split('/Sources/Nhost/')
    .at(-1)
    .split('/');
  if (
    file === 'KeychainSessionStorage.swift' ||
    file === 'BoundedURLSessionTransport.swift' ||
    type === 'SharedSessionConfigurationError' ||
    (type === 'SessionManagementConfiguration' &&
      member?.startsWith('sharedKeychain('))
  ) {
    return 'apple';
  }
  switch (folder) {
    case 'Generated':
      if (file === 'Auth.swift')
        return type === 'AuthClient' ? 'auth' : 'auth-models';
      if (file === 'Storage.swift') return 'storage';
      break;
    case 'Auth':
      return 'auth';
    case 'Storage':
      return 'storage';
    case 'Session':
      return 'session';
    case 'GraphQL':
      return file.includes('Cache') ? 'graphql-cache' : 'graphql';
    case 'Functions':
      return 'functions';
    case 'HTTP':
    case 'Encoding':
    case 'Core':
    case 'Middleware':
      return 'fetch';
    default:
      if (!file) return 'client';
  }
  throw new Error(`No reference page for ${symbol.location.uri}`);
}

function spelling(fragments) {
  return fragments.map(({ spelling }) => spelling).join('');
}

// Swift 6.2 omits @Sendable on closures from declarationFragments. Restore
// only annotations present in this declaration, not in its implementation.
function restoreSendable(declaration, location) {
  if (
    declaration.includes('@Sendable') ||
    !/(: | = )(@escaping )?\(/.test(declaration)
  ) {
    return declaration;
  }
  const lines = readFileSync(new URL(location.uri), 'utf8').split('\n');
  const start = location.position.line;
  const indentation = lines[start].search(/\S/);
  for (
    let i = start;
    i === start || lines[i]?.search(/\S/) > indentation;
    i++
  ) {
    for (const [annotation] of lines[i].matchAll(
      /(?:\w+: | = )(?:@escaping )?@Sendable \(/g,
    )) {
      declaration = declaration.replace(
        annotation.replace('@Sendable ', ''),
        annotation,
      );
    }
    if (lines[i].endsWith('{')) break;
  }
  return declaration;
}

function signature(symbol) {
  const declaration = symbol.declarationFragments
    .map(({ kind, spelling }) =>
      kind === 'externalParam' ? `\n${spelling}` : spelling,
    )
    .join('');
  const code = restoreSendable(declaration, symbol.location);
  const inline = code.replaceAll('\n', '');
  if (inline.length <= 95 || inline === code) return inline;

  const end = code.lastIndexOf(')');
  const parameters = code.slice(0, end).replace(/ *\n/g, '\n    ');
  return `${parameters}\n${code.slice(end)}`;
}

function documentation(comment) {
  if (comment?.module !== 'Nhost') return '';
  return comment.lines
    .map(({ text }) => text)
    .join('\n')
    .replace(
      /(?<!`)``([^\n`]+)``(?!`)/g,
      (_, reference) => `\`${reference.replaceAll('/', '.')}\``,
    )
    .replace(/^- Parameter (\w+):/gm, '- **Parameter** `$1`:')
    .replace(/^- (Returns|Throws):/gm, '- **$1:**')
    .trim();
}

function heading(symbol) {
  return symbol.pathComponents.join('.').split('(')[0];
}

function typeLinks(fragments, symbols) {
  const links = new Set();
  for (const fragment of fragments) {
    const target = symbols.get(fragment.preciseIdentifier);
    if (!target || fragment.kind !== 'typeIdentifier') continue;
    const name = heading(target);
    const anchor = name.toLowerCase().replaceAll('.', '');
    links.add(`[\`${name}\`](./${pageFor(target)}#${anchor})`);
  }
  return [...links].join(', ');
}

function renderSymbol(symbol, symbols, origins, conformances) {
  const id = symbol.identifier.precise;
  const comment = symbol.docComment ?? symbols.get(origins.get(id))?.docComment;
  const parts = [
    `\`\`\`swift\n${signature(symbol)}\n\`\`\``,
    documentation(comment),
  ];
  const protocols = conformances.get(id);
  if (protocols?.length) {
    parts.push(
      `Conforms to: ${protocols
        .sort()
        .map((name) => `\`${name}\``)
        .join(', ')}`,
    );
  }
  const fn = symbol.functionSignature;
  if (fn) {
    const inputs = typeLinks(
      fn.parameters?.flatMap((p) => p.declarationFragments) ?? [],
      symbols,
    );
    const outputs = typeLinks(fn.returns ?? [], symbols);
    if (inputs) parts.push(`Parameter types: ${inputs}`);
    if (outputs) parts.push(`Return types: ${outputs}`);
  }
  return parts.filter(Boolean).join('\n\n');
}

function renderField(symbol, symbols, origins) {
  const comment =
    symbol.docComment ??
    symbols.get(origins.get(symbol.identifier.precise))?.docComment;
  const description = documentation(comment).replace(/\n(?=.)/g, '\n  ');
  const declaration = spelling(symbol.declarationFragments);
  const code = declaration.includes('`')
    ? `\`\` ${declaration} \`\``
    : `\`${declaration}\``;
  return `- ${code}${description ? ` — ${description}` : ''}`;
}

function renderPage(page, entries, symbols, origins, conformances) {
  const [label, guide] = pages[page];
  const parts = [
    `---
title: "Swift API: ${label}"
sidebar:
  label: ${label}
  order: ${Object.keys(pages).indexOf(page) + 1}
tableOfContents:
  maxHeadingLevel: ${page === 'auth' ? 3 : 2}
---

<!-- Generated by docs/scripts/swift-reference.mjs. Do not edit. -->`,
  ];
  if (page === 'apple') {
    parts.push(
      'These APIs require Apple platforms. See [Keychain and shared sessions](../session) and [bounded HTTP requests](../fetch).',
    );
  } else {
    parts.push(`For examples, see the [${label} guide](../${guide}).`);
  }
  const groups = Object.groupBy(entries, (symbol) => {
    const path = symbol.pathComponents;
    if (
      path.length === 1 ||
      [
        'swift.enum',
        'swift.struct',
        'swift.class',
        'swift.protocol',
        'swift.typealias',
      ].includes(symbol.kind.identifier)
    )
      return heading(symbol);
    return path.slice(0, -1).join('.');
  });
  for (const name of Object.keys(groups).sort()) {
    parts.push(`## ${name}`);
    const fields = [];
    const methods = [];
    for (const symbol of groups[name]) {
      if (heading(symbol) === name) {
        parts.push(renderSymbol(symbol, symbols, origins, conformances));
      } else if (symbol.functionSignature) {
        methods.push(symbol);
      } else {
        fields.push(renderField(symbol, symbols, origins));
      }
    }
    if (fields.length) parts.push(fields.join('\n'));
    const overloads = Object.groupBy(
      methods,
      (s) => s.pathComponents.at(-1).split('(')[0],
    );
    for (const method of Object.keys(overloads).sort()) {
      parts.push(`### ${method}`);
      for (const symbol of overloads[method]) {
        parts.push(renderSymbol(symbol, symbols, origins, conformances));
      }
    }
  }
  return `${parts.join('\n\n')}\n`;
}

export function renderReference(graph) {
  // Compiler-synthesized and inherited members have no SDK source location.
  const entries = graph.symbols.filter(
    (s) => s.location && ['public', 'open'].includes(s.accessLevel),
  );
  entries.sort((a, b) => {
    const fileA = a.location.uri.split('/Sources/Nhost/').at(-1);
    const fileB = b.location.uri.split('/Sources/Nhost/').at(-1);
    if (fileA !== fileB) return fileA < fileB ? -1 : 1;
    return (
      a.location.position.line - b.location.position.line ||
      a.location.position.character - b.location.position.character
    );
  });
  const symbols = new Map(entries.map((s) => [s.identifier.precise, s]));
  const origins = new Map();
  const conformances = new Map();
  for (const {
    kind,
    source,
    target,
    targetFallback,
    sourceOrigin,
    swiftConstraints,
  } of graph.relationships) {
    if (sourceOrigin) origins.set(source, sourceOrigin.identifier);
    if (kind !== 'conformsTo' || swiftConstraints?.length) continue;
    const protocol =
      symbols.get(target)?.names.title ?? targetFallback?.split('.').at(-1);
    if (
      !protocol ||
      ['SendableMetatype', 'Escapable', 'Copyable'].includes(protocol)
    )
      continue;
    if (!conformances.has(source)) conformances.set(source, []);
    conformances.get(source).push(protocol);
  }

  const groups = Object.groupBy(entries, pageFor);
  return new Map(
    Object.entries(groups).map(([page, group]) => [
      `${page}.md`,
      renderPage(page, group, symbols, origins, conformances),
    ]),
  );
}

function generate(check) {
  const output = join(
    import.meta.dirname,
    '../src/content/docs/reference/swift/nhost-swift/api',
  );
  const files = renderReference(extractGraph());
  if (!check) mkdirSync(output, { recursive: true });
  const stale = [];
  for (const page of Object.keys(pages)) {
    const file = `${page}.md`;
    const path = join(output, file);
    if (page === 'apple' && process.platform !== 'darwin') {
      if (!existsSync(path))
        throw new Error('Generate apple.md on macOS first.');
      continue;
    }
    const content = files.get(file);
    if (!content) throw new Error(`Missing Swift symbols for ${page}`);
    if (!check) writeFileSync(path, content);
    else if (!existsSync(path) || readFileSync(path, 'utf8') !== content)
      stale.push(file);
  }
  for (const file of readdirSync(output)) {
    if (file.endsWith('.md') && !Object.hasOwn(pages, file.slice(0, -3)))
      stale.push(file);
  }
  if (stale.length) {
    throw new Error(
      `Stale Swift reference: ${stale.join(', ')}. Run pnpm --dir docs generate:swift and remove obsolete pages.`,
    );
  }
}

if (import.meta.main) generate(process.argv.includes('--check'));
