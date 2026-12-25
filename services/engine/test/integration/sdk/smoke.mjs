import assert from 'node:assert/strict';
import { randomUUID } from 'node:crypto';
import dns from 'node:dns';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';

// Node's fetch uses OS lookup, which need not resolve subdomains of localhost.
const hosts = new Set([
  'auth.localhost',
  'storage.localhost',
  'graphql.localhost',
]);
const lookup = dns.lookup;
dns.lookup = (hostname, ...args) =>
  lookup(hosts.has(hostname) ? '127.0.0.1' : hostname, ...args);

const port = Number(process.argv[2]);
assert(Number.isInteger(port) && port > 0 && port <= 65535);
// biome-ignore lint/suspicious/noUndeclaredEnvVars: invoked by Go, not a Turbo task.
const dist = process.env.NHOST_JS_DIST;
assert(dist, 'NHOST_JS_DIST is required');
const { createClient } = await import(
  pathToFileURL(join(dist, 'nhost-js.js')).href
);
const nhost = createClient({
  authUrl: `http://auth.localhost:${port}/v1`,
  storageUrl: `http://storage.localhost:${port}/v1`,
  graphqlUrl: `http://graphql.localhost:${port}/v1/graphql`,
});

const credentials = {
  email: `${randomUUID()}@example.com`,
  password: randomUUID(),
};
const signup = await nhost.auth.signUpEmailPassword(credentials);
const id = signup.body.session.user.id;
assert(id);
const signin = await nhost.auth.signInEmailPassword(credentials);
assert.equal(signin.body.session.user.id, id);
const refreshed = await nhost.refreshSession(0);
assert.equal(refreshed.user.id, id);
assert(
  refreshed.refreshToken &&
    refreshed.refreshToken !== signin.body.session.refreshToken,
);

const content = randomUUID();
const upload = await nhost.storage.uploadFiles({
  'file[]': [new File([content], 'sdk.txt', { type: 'text/plain' })],
});
assert.equal(upload.body.processedFiles.length, 1);
const fileId = upload.body.processedFiles[0].id;
const download = await nhost.storage.getFile(fileId);
assert.equal(await download.body.text(), content);
const result = await nhost.graphql.request({
  query: '{ files { id uploadedByUserId } }',
});
assert(!result.body.errors);
assert.deepEqual(result.body.data.files, [
  { id: fileId, uploadedByUserId: id },
]);
