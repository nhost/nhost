// Fails when a baselined Biome rule gains suppression comments.
//
// Some Biome rules were enabled while existing code still violated them; those
// violations carry `biome-ignore` comments, and biome-suppressions.json records
// how many there are per rule. New code must follow the rule instead of adding
// another suppression, so the count may only go down.
//
//   node scripts/check-suppressions.mjs           check the counts
//   node scripts/check-suppressions.mjs --update  lower the baseline to the
//                                                 current counts (never raises)

import { readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';

const ROOT = process.cwd();
const BASELINE = join(ROOT, 'biome-suppressions.json');
const SKIP_DIRS = new Set([
  'node_modules',
  '.next',
  'out',
  'scripts',
  '__generated__',
  'generated',
]);
const SOURCE = /\.(?:[cm]?js|jsx|ts|tsx)$/;

function sourceFiles(dir) {
  return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) {
      return SKIP_DIRS.has(entry.name) ? [] : sourceFiles(path);
    }
    return SOURCE.test(entry.name) ? [path] : [];
  });
}

function countSuppressions(ruleNames) {
  const counts = Object.fromEntries(ruleNames.map((rule) => [rule, 0]));
  const patterns = ruleNames.map((rule) => [
    rule,
    new RegExp(`biome-ignore(?:-all|-start)?\\s+${rule}\\b`, 'g'),
  ]);
  for (const file of sourceFiles(ROOT)) {
    const text = readFileSync(file, 'utf8');
    for (const [rule, pattern] of patterns) {
      counts[rule] += text.match(pattern)?.length ?? 0;
    }
  }
  return counts;
}

function readBaseline() {
  try {
    return JSON.parse(readFileSync(BASELINE, 'utf8'));
  } catch (error) {
    console.error(`✖ Cannot read ${BASELINE}: ${error.message}`);
    process.exit(1);
  }
}

const baseline = readBaseline();
const rules = Object.keys(baseline);
const counts = countSuppressions(rules);
const update = process.argv.includes('--update');

let failed = false;
for (const rule of rules) {
  const allowed = baseline[rule];
  const current = counts[rule];
  if (current > allowed) {
    failed = true;
    console.error(
      `✖ ${rule}: ${current} suppressions, the baseline allows ${allowed}.\n` +
        '  Fix the code instead of suppressing the rule (see "Size and ' +
        'complexity" in .claude/docs/javascript-design-rules.md).',
    );
  } else if (current < allowed && update) {
    baseline[rule] = current;
    console.info(`✔ ${rule}: baseline lowered from ${allowed} to ${current}.`);
  } else if (current < allowed) {
    console.info(
      `✔ ${rule}: ${current} suppressions, below the baseline of ${allowed}. ` +
        'Run `pnpm lint:suppressions:update` to lower it.',
    );
  } else {
    console.info(`✔ ${rule}: ${current} suppressions.`);
  }
}

if (update && !failed) {
  writeFileSync(BASELINE, `${JSON.stringify(baseline, null, 2)}\n`);
}
process.exit(failed ? 1 : 0);
