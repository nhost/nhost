import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import { renderReference } from './swift-reference.mjs';

function symbol(name, kind, line, spelling) {
  return {
    accessLevel: 'public',
    pathComponents: name.split('.'),
    kind: { identifier: `swift.${kind}` },
    identifier: { precise: `${name}-${line}` },
    location: {
      uri: 'file:///path%20with%20spaces/Sources/Nhost/GraphQL/GraphQLCacheTypes.swift',
      position: { line, character: 0 },
    },
    declarationFragments: [{ kind: 'text', spelling }],
  };
}

test('render declarations in source order, preserving overloads and nested types', () => {
  const declarations = [
    symbol('Store', 'struct', 1, 'struct Store'),
    symbol('Store.Scope', 'enum', 2, 'enum Scope'),
    symbol('Store.Scope.current', 'enum.case', 3, 'case current'),
    symbol('Store.Scope.internal', 'enum.case', 8, 'case `internal`'),
    {
      ...symbol('Store.set(_:)', 'method', 4, 'func set(_ value: Int)'),
      functionSignature: {},
    },
    {
      ...symbol('Store.set(_:)', 'method', 5, 'func set(_ value: String)'),
      functionSignature: {},
    },
    {
      ...symbol('Hidden', 'class', 6, 'class Hidden'),
      accessLevel: 'internal',
    },
    {
      ...symbol('Inherited', 'class', 7, 'class Inherited'),
      location: undefined,
    },
  ];
  const render = (symbols) =>
    renderReference({ symbols, relationships: [] }).get('graphql-cache.md');
  const page = render(declarations);
  assert.equal(page, render([...declarations].reverse()));
  assert.match(
    page,
    /### set\n[\s\S]*func set\(_ value: Int\)[\s\S]*func set\(_ value: String\)/,
  );
  assert.match(page, /## Store.Scope\n[\s\S]*case current/);
  assert.ok(page.includes('- `` case `internal` ``'));
  assert.doesNotMatch(page, /Hidden|Inherited|file:\/\//);
});

test('preserve Swift examples, DocC fields, and links to SDK types', () => {
  const request = symbol('Query', 'struct', 1, 'struct Query');
  const method = symbol(
    'read(_:)',
    'func',
    2,
    'func read(_ input: Query) async throws -> Query',
  );
  const ref = {
    kind: 'typeIdentifier',
    preciseIdentifier: request.identifier.precise,
  };
  method.functionSignature = {
    parameters: [{ declarationFragments: [ref] }],
    returns: [ref],
  };
  method.docComment = {
    module: 'Nhost',
    lines: [
      'Reads a ``Query``.',
      '- Parameter input: The query.',
      '- Returns: Its result.',
      '',
      '```swift',
      'let result = try await read(query)',
      '```',
    ].map((text) => ({ text })),
  };
  const page = renderReference({
    symbols: [method, request],
    relationships: [],
  }).get('graphql-cache.md');
  assert.match(page, /Reads a `Query`\./);
  assert.ok(page.includes('- **Parameter** `input`: The query.'));
  assert.ok(page.includes('- **Returns:** Its result.'));
  assert.ok(page.includes('```swift\nlet result = try await read(query)\n```'));
  assert.ok(page.includes('Parameter types: [`Query`](./graphql-cache#query)'));
  assert.ok(page.includes('Return types: [`Query`](./graphql-cache#query)'));
});

test('publish conditional Apple APIs and preserve Swift closure annotations', () => {
  const api = (name) =>
    readFileSync(
      new URL(
        `../src/content/docs/reference/swift/nhost-swift/api/${name}.md`,
        import.meta.url,
      ),
      'utf8',
    );
  assert.match(api('apple'), /## BoundedURLSessionTransport/);
  assert.match(api('apple'), /## KeychainSessionStorageBackend/);
  assert.match(api('apple'), /static func sharedKeychain\(/);
  assert.match(
    api('graphql'),
    /decoder: @escaping @Sendable \(\) -> JSONDecoder/,
  );
  assert.match(api('fetch'), /typealias FetchFunction = @Sendable/);
});
