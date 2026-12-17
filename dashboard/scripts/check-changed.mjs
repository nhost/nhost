// Runs the dashboard's checks on what changed against main, uncommitted and
// untracked files included. It is fast enough to run after every change;
// `pnpm test` stays the full suite that CI runs.
//
//   node scripts/check-changed.mjs              against main
//   node scripts/check-changed.mjs --base=<ref> against another branch, such
//                                               as the parent of a stacked one
//
// 1. Biome on the changed files, with --write: it applies formatting, import
//    sorting and safe fixes, then fails on any finding left, warnings
//    included.
// 2. tsc, dependency-cruiser and the suppression guard on the whole project,
//    since a change can break code it doesn't touch.
// 3. Vitest on the tests related to the changed files, once the steps above
//    pass: code that fails them usually fails its tests too.

import { spawnSync } from 'node:child_process';
import { existsSync } from 'node:fs';
import { delimiter, dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const ROOT = join(dirname(fileURLToPath(import.meta.url)), '..');
// The tools from the dashboard's and the workspace's node_modules, found the
// way `pnpm exec` finds them, so that the script also runs without pnpm.
const ENV = {
  ...process.env,
  PATH: [
    join(ROOT, 'node_modules', '.bin'),
    join(ROOT, '..', 'node_modules', '.bin'),
    process.env.PATH,
  ].join(delimiter),
};
const CODE = /\.(?:[cm]?[jt]s|[jt]sx)$/;
// The related tests can be a large part of the suite; few workers keep the
// memory use low.
const VITEST_WORKERS = 2;

function fail(message) {
  console.error(`✖ ${message}`);
  process.exit(1);
}

function git(args) {
  const result = spawnSync('git', args, { cwd: ROOT, encoding: 'utf8' });
  return result.status === 0 ? result.stdout : null;
}

function baseRefs() {
  const option = process.argv.find((arg) => arg.startsWith('--base='));
  return option ? [option.slice('--base='.length)] : ['origin/main', 'main'];
}

function mergeBase() {
  const refs = baseRefs();
  const base = refs.find((ref) =>
    git(['rev-parse', '--verify', '--quiet', `${ref}^{commit}`]),
  );
  if (base === undefined) {
    fail(`Cannot find ${refs.join(' or ')}; fetch it first.`);
  }
  const commit = git(['merge-base', base, 'HEAD'])?.trim();
  if (!commit) {
    fail(`No merge base between ${base} and HEAD; fetch more history.`);
  }
  return { base, commit };
}

// Paths relative to dashboard/, deleted files included: a deletion can break
// the code that imports the file.
function changedFiles(commit) {
  const lists = [
    git(['diff', '-z', '--relative', '--name-only', commit]),
    git(['ls-files', '-z', '--others', '--exclude-standard']),
  ];
  if (lists.includes(null)) {
    fail('Cannot list the changed files with git.');
  }
  return [...new Set(lists.join('\0').split('\0').filter(Boolean))].sort();
}

function run(label, command, args) {
  console.info(`\n▶ ${label}`);
  const result = spawnSync(command, args, {
    cwd: ROOT,
    env: ENV,
    stdio: 'inherit',
  });
  if (result.error?.code === 'ENOENT') {
    const hint =
      command === 'biome'
        ? 'Run this inside the dashboard dev shell (`nix develop .#dashboard`), which provides it.'
        : 'Run `pnpm install` first.';
    console.error(`✖ ${command} not found. ${hint}`);
  }
  return result.status === 0;
}

// Biome without paths would check, and rewrite, the whole project.
function biome(files) {
  if (files.length === 0) {
    return ['Biome (changed files)', 'skipped, only deletions'];
  }
  const passed = run('Biome (changed files)', 'biome', [
    'check',
    '--write',
    '--error-on-warnings',
    '--no-errors-on-unmatched',
    '--files-ignore-unknown=true',
    ...files,
  ]);
  return ['Biome (changed files)', passed];
}

function projectChecks() {
  const steps = [
    ['TypeScript', 'tsc', ['--noEmit', '-p', 'tsconfig.json']],
    ['dependency-cruiser', 'depcruise', ['src', '--ignore-known']],
    [
      'Suppression guard',
      process.execPath,
      [join('scripts', 'check-suppressions.mjs')],
    ],
  ];
  return steps.map(([label, command, args]) => [
    label,
    run(label, command, args),
  ]);
}

function tests(files, staticPassed) {
  const code = new Set(files.filter((file) => CODE.test(file)));
  // The fixture runs depcruise by path, so Vitest can't infer this dependency.
  if (
    files.includes('.dependency-cruiser.cjs') ||
    files.includes('.dependency-cruiser-known-violations.json')
  ) {
    code.add('src/tests/config/dependency-cruiser.test.ts');
  }
  if (code.size === 0) {
    return [
      'Vitest',
      'skipped, no changed JavaScript or TypeScript file to test',
    ];
  }
  if (!staticPassed) {
    return ['Vitest', 'skipped, fix the failures above first'];
  }
  const passed = run('Vitest (related tests)', 'vitest', [
    'related',
    '--run',
    '--passWithNoTests',
    `--maxWorkers=${VITEST_WORKERS}`,
    ...code,
  ]);
  return ['Vitest (related tests)', passed];
}

function report(base, results) {
  console.info(`\nSummary, changes against ${base}:`);
  for (const [label, outcome] of results) {
    if (typeof outcome === 'string') {
      console.info(`  - ${label}: ${outcome}`);
    } else {
      console.info(`  ${outcome ? '✔' : '✖'} ${label}`);
    }
  }
  return results.every(([, outcome]) => outcome !== false);
}

function main() {
  const { base, commit } = mergeBase();
  const files = changedFiles(commit);
  if (files.length === 0) {
    console.info(`Nothing in dashboard/ changed against ${base}.`);
    return true;
  }
  const count = files.length === 1 ? '1 file' : `${files.length} files`;
  console.info(`${count} changed against ${base}.`);
  const existing = files.filter((file) => existsSync(join(ROOT, file)));
  const results = [biome(existing), ...projectChecks()];
  const staticPassed = results.every(([, outcome]) => outcome !== false);
  results.push(tests(existing, staticPassed));
  return report(base, results);
}

process.exit(main() ? 0 : 1);
