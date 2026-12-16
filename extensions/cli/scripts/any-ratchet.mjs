/**
 * Ratchet for `@typescript-eslint/no-explicit-any`.
 *
 * `eslint.config.js` keeps the rule off only for files listed in
 * eslint-any-baseline.json. This script counts the occurrences with the rule
 * turned on, so the baseline cannot grow: a new file with `any`, or an extra
 * occurrence in a listed file, fails the check. A file whose count dropped
 * also fails until the baseline is lowered with `--update`, which keeps the
 * list shrinking rather than letting slack accumulate.
 */
import fs from "node:fs";
import path from "node:path";

import { ESLint } from "eslint";

const cliRoot = path.resolve(import.meta.dirname, "..");
const baselinePath = path.join(cliRoot, "eslint-any-baseline.json");
const update = process.argv.includes("--update");

const TEST_PATH =
  /\.(test|spec)\.tsx?$|(^|\/)(test-utils|__mocks__|__tests__)\//;

const eslint = new ESLint({
  cwd: cliRoot,
  overrideConfig: {
    files: ["**/*.{ts,tsx}"],
    rules: { "@typescript-eslint/no-explicit-any": "error" },
  },
});

const results = await eslint.lintFiles(["."]);
const counts = {};
for (const result of results) {
  const relative = path
    .relative(cliRoot, result.filePath)
    .split(path.sep)
    .join("/");
  if (TEST_PATH.test(relative)) continue;
  const count = result.messages.filter(
    (message) => message.ruleId === "@typescript-eslint/no-explicit-any",
  ).length;
  if (count > 0) counts[relative] = count;
}

const sorted = Object.fromEntries(
  Object.entries(counts).sort(([a], [b]) => a.localeCompare(b)),
);
const total = Object.values(sorted).reduce((sum, n) => sum + n, 0);

if (update) {
  fs.writeFileSync(
    baselinePath,
    JSON.stringify({ total, files: sorted }, null, 2) + "\n",
  );
  console.log(
    `explicit any: ${total} in ${Object.keys(sorted).length} files (baseline updated)`,
  );
  process.exit(0);
}

const baseline = JSON.parse(fs.readFileSync(baselinePath, "utf8"));
const baselineFiles = baseline.files ?? {};
const baselineTotal = Object.values(baselineFiles).reduce(
  (sum, n) => sum + n,
  0,
);
const problems = [];

for (const [file, count] of Object.entries(sorted)) {
  const allowed = baselineFiles[file] ?? 0;
  if (allowed === 0) {
    problems.push(`${file}: ${count} new explicit any (not in the baseline)`);
  } else if (count > allowed) {
    problems.push(`${file}: ${count} explicit any, baseline allows ${allowed}`);
  }
}
for (const [file, allowed] of Object.entries(baselineFiles)) {
  const count = sorted[file] ?? 0;
  if (count < allowed) {
    problems.push(
      `${file}: ${count} explicit any, baseline still allows ${allowed}`,
    );
  }
}

console.log(
  `explicit any: ${total} (baseline ${baselineTotal}) in ${Object.keys(sorted).length} files`,
);
if (problems.length > 0) {
  for (const problem of problems) console.error(`  - ${problem}`);
  console.error(
    "\nRemove the new any, or run `node scripts/any-ratchet.mjs --update` after lowering the baseline.",
  );
  process.exit(1);
}
