// Fails when a baselined Biome rule's suppressions differ from the baseline, or
// the rule is switched off.
//
// Some Biome rules were enabled while existing code still violated them; those
// violations carry `biome-ignore` comments, and biome-suppressions.json records
// how many there are per rule. New code must follow the rule instead of adding
// another suppression, so the count may only go down, and the baseline goes
// down with it. The script also fails on the other ways to silence these rules:
// a suppression that names only `lint` or a rule group, one that covers a whole
// file or range, a Biome config that turns one of the rules off or changes its
// options, and a Biome config this script doesn't read: a nested one or another
// extended file.
//
//   node scripts/check-suppressions.mjs           check
//   node scripts/check-suppressions.mjs --update  lower the baseline to the
//                                                 current counts (never raises)

import { readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { isDeepStrictEqual } from 'node:util';

const ROOT = process.cwd();
const BASELINE = join(ROOT, 'biome-suppressions.json');
const CONFIGS = [join(ROOT, 'biome.jsonc'), join(ROOT, '..', 'biome.json')];
const DOCS = '"Size and complexity" in .claude/docs/javascript-design-rules.md';

// Biome doesn't lint these folders, so their comments can't suppress anything:
// the folders with these names anywhere, which the root biome.json and
// .gitignore exclude, and these paths, which dashboard/biome.jsonc excludes.
const SKIP_DIRS = new Set(['node_modules', '.next', 'out']);
const SKIP_PATHS = new Set([
  join(ROOT, 'src/utils/__generated__'),
  join(ROOT, 'src/utils/hasura-api/generated'),
]);
// Every file type the guarded rules apply to.
const LINTED =
  /\.(?:[cm]?[jt]s|[jt]sx|css|graphql|gql|html|svg|vue|svelte|astro)$/;
// A suppression comment, with its categories up to the colon that starts the
// reason. Biome ignores a suppression without a reason, so the colon is always
// there. `-end` closes a range and suppresses nothing by itself. The `-all` or
// `-start` suffix is captured: those cover a whole file or range, not one line.
const SUPPRESSION = /biome-ignore(-all|-start)?\s+([^:\n]+):/g;
const BIOME_CONFIG = /^biome\.jsonc?$/;
// A JSON string, kept as is, or a comment, removed.
const STRING_OR_COMMENT = /("(?:[^"\\]|\\.)*")|\/\/[^\n]*|\/\*[\s\S]*?\*\//g;

// The `includes` patterns of the dashboard overrides that may turn a guarded
// rule off, per rule.
const TEST_CODE = [
  'src/**/*.test.*',
  'src/**/*.spec.*',
  'src/tests/**',
  'e2e/**',
];
const ALLOWED_EXEMPTIONS = {
  'lint/complexity/noExcessiveLinesPerFunction': TEST_CODE,
  'lint/style/noExcessiveLinesPerFile': [...TEST_CODE, '**/*.css'],
};

// The options each guarded rule keeps wherever it's set; undefined means
// Biome's defaults. Other options, such as a higher limit, silence the rule
// as surely as turning it off.
const EXPECTED_OPTIONS = {
  'lint/complexity/noExcessiveCognitiveComplexity': undefined,
  'lint/complexity/noExcessiveLinesPerFunction': {
    maxLines: 50,
    skipBlankLines: true,
  },
  'lint/style/noExcessiveLinesPerFile': {
    maxLines: 300,
    skipBlankLines: true,
  },
};

function filesIn(dir, pattern) {
  return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) {
      return SKIP_DIRS.has(entry.name) || SKIP_PATHS.has(path)
        ? []
        : filesIn(path, pattern);
    }
    return pattern.test(entry.name) ? [path] : [];
  });
}

// The rule categories of each suppression comment in a line, and whether the
// comment covers more than the next line.
function suppressedCategories(line) {
  return [...line.matchAll(SUPPRESSION)].flatMap(([, scope, categories]) =>
    categories
      .trim()
      .split(/\s+/)
      .map((category) => ({
        category: category.replace(/\(.*$/, ''),
        wide: scope !== undefined,
      })),
  );
}

function isBroad(category) {
  return category.startsWith('lint') && category.split('/').length < 3;
}

function suppressionsIn(file) {
  const lines = readFileSync(file, 'utf8').split('\n');
  return lines.flatMap((line, index) =>
    suppressedCategories(line).map((suppression) => ({
      ...suppression,
      location: `${file.slice(ROOT.length + 1)}:${index + 1}`,
    })),
  );
}

function scanSuppressions(ruleNames) {
  const counts = Object.fromEntries(ruleNames.map((rule) => [rule, 0]));
  const broad = [];
  const wide = [];
  const suppressions = filesIn(ROOT, LINTED).flatMap(suppressionsIn);
  for (const { category, wide: isWide, location } of suppressions) {
    if (isBroad(category)) {
      broad.push(location);
    } else if (category in counts) {
      counts[category] += 1;
      if (isWide) {
        wide.push(location);
      }
    }
  }
  return { counts, broad, wide };
}

// Reads JSON or JSONC, such as the dashboard's biome.jsonc.
function readJson(path) {
  try {
    const text = readFileSync(path, 'utf8');
    return JSON.parse(
      text.replace(STRING_OR_COMMENT, (_, string) => string ?? ''),
    );
  } catch (error) {
    console.error(`✖ Cannot read ${path}: ${error.message}`);
    process.exit(1);
  }
}

// The level and options a `rules` object sets for a rule. A group set to a
// string, such as "complexity": "off", sets the level of every rule in it.
function ruleSetting(rules, rule) {
  const [, group, name] = rule.split('/');
  if (typeof rules?.[group] === 'string') {
    return { level: rules[group] };
  }
  const setting = rules?.[group]?.[name];
  return typeof setting === 'object' && setting !== null
    ? { level: setting.level, options: setting.options }
    : { level: setting };
}

// A config that leaves a rule's options out inherits them; one that sets them
// must set the expected ones.
function optionProblems(label, rule, options) {
  return options === undefined ||
    isDeepStrictEqual(options, EXPECTED_OPTIONS[rule])
    ? []
    : [`${label} sets the options of ${rule} to ${JSON.stringify(options)}`];
}

// The dashboard config must keep each guarded rule an error with its expected
// options.
function topLevelProblems(config, ruleNames) {
  const where = 'dashboard/biome.jsonc';
  const problems =
    config.linter?.enabled === false ? [`${where} turns the linter off`] : [];
  for (const rule of ruleNames) {
    const { level, options } = ruleSetting(config.linter?.rules, rule);
    if (level !== 'error') {
      problems.push(`${where} sets ${rule} to ${level ?? 'nothing'}`);
    }
    const expected = EXPECTED_OPTIONS[rule];
    if (!isDeepStrictEqual(options, expected)) {
      problems.push(
        `${where} sets the options of ${rule} to ${JSON.stringify(options) ?? 'nothing'}, ` +
          `not ${JSON.stringify(expected) ?? "Biome's defaults"}`,
      );
    }
  }
  return problems;
}

// The root config's top level can't lower a rule's level, as the dashboard's
// own setting wins, but the dashboard inherits options it doesn't set.
function rootTopLevelProblems(config, ruleNames) {
  return ruleNames.flatMap((rule) =>
    optionProblems(
      'biome.json',
      rule,
      ruleSetting(config.linter?.rules, rule).options,
    ),
  );
}

// An override may lower a guarded rule only for its allowed exemptions, and
// only in the dashboard config. Overrides in the root config apply to the
// dashboard too.
function overrideProblems(override, where, isDashboard, ruleNames) {
  const includes = override.includes ?? [];
  const label = `${where} override ${JSON.stringify(includes)}`;
  const problems =
    override.linter?.enabled === false ? [`${label} turns the linter off`] : [];
  for (const rule of ruleNames) {
    const { level, options } = ruleSetting(override.linter?.rules, rule);
    const allowed = isDashboard ? (ALLOWED_EXEMPTIONS[rule] ?? []) : [];
    const exempt =
      includes.length > 0 &&
      includes.every((pattern) => allowed.includes(pattern));
    if (level !== undefined && level !== 'error' && !exempt) {
      problems.push(`${label} sets ${rule} to ${level}`);
    }
    problems.push(...optionProblems(label, rule, options));
  }
  return problems;
}

// Biome applies a config in any folder to the files below it, so the
// dashboard's own config is the only one allowed under dashboard/.
function nestedConfigProblems() {
  return filesIn(ROOT, BIOME_CONFIG)
    .filter((path) => path !== CONFIGS[0])
    .map(
      (path) =>
        `dashboard/${path.slice(ROOT.length + 1)} is a Biome config, which can change the rules for the files below it`,
    );
}

function configProblems(ruleNames) {
  const checked = CONFIGS.flatMap((path, index) => {
    const config = readJson(path);
    const isDashboard = index === 0;
    const where = isDashboard ? 'dashboard/biome.jsonc' : 'biome.json';
    // A config extended by any other file could turn the rules off.
    const extendsOnly = isDashboard ? '//' : undefined;
    return [
      ...(config.extends === extendsOnly
        ? []
        : [`${where} extends ${JSON.stringify(config.extends)}`]),
      ...(isDashboard
        ? topLevelProblems(config, ruleNames)
        : rootTopLevelProblems(config, ruleNames)),
      ...(config.overrides ?? []).flatMap((override) =>
        overrideProblems(override, where, isDashboard, ruleNames),
      ),
    ];
  });
  return [...nestedConfigProblems(), ...checked];
}

const baseline = readJson(BASELINE);
const guardedRules = Object.keys(baseline);
const { counts, broad, wide } = scanSuppressions(guardedRules);
const update = process.argv.includes('--update');

let failed = false;
for (const location of broad) {
  failed = true;
  console.error(
    `✖ ${location}: suppression names only \`lint\` or a rule group. ` +
      'Name the full rule instead.',
  );
}
for (const location of wide) {
  failed = true;
  console.error(
    `✖ ${location}: \`biome-ignore-all\` and \`biome-ignore-start\` also cover ` +
      'code added later. Use `biome-ignore` above the one existing violation.',
  );
}
for (const problem of configProblems(guardedRules)) {
  failed = true;
  console.error(
    `✖ ${problem}. These rules stay errors, at their limits, outside their exemptions (see ${DOCS}).`,
  );
}
for (const rule of guardedRules) {
  const allowed = baseline[rule];
  const current = counts[rule];
  if (current > allowed) {
    failed = true;
    console.error(
      `✖ ${rule}: ${current} suppressions, the baseline allows ${allowed}.\n` +
        `  Fix the code instead of suppressing the rule (see ${DOCS}).`,
    );
  } else if (current < allowed && update) {
    baseline[rule] = current;
    console.info(`✔ ${rule}: baseline lowered from ${allowed} to ${current}.`);
  } else if (current < allowed) {
    // Room left in the baseline would let a later change add a suppression.
    failed = true;
    console.error(
      `✖ ${rule}: ${current} suppressions, below the baseline of ${allowed}.\n` +
        '  Run `pnpm lint:suppressions:update` and commit biome-suppressions.json.',
    );
  } else {
    console.info(`✔ ${rule}: ${current} suppressions.`);
  }
}

if (update && !failed) {
  writeFileSync(BASELINE, `${JSON.stringify(baseline, null, 2)}\n`);
}
process.exit(failed ? 1 : 0);
