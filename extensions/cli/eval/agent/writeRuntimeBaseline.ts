import fs from "node:fs";

import {
  runtimeBaselineFromOutcomes,
  runtimeBaselinePath,
} from "./runtimeBaseline.js";
import type { TaskOutcome } from "./types.js";

/**
 * Record the outcome of a baseline run.
 *
 *   npx tsx eval/agent/writeRuntimeBaseline.ts <outcomes.json>
 *
 * The recorded file is what a later run is compared against, so a change in
 * how many turns a task costs or which tools it drives shows up as a diff.
 */
const input = process.argv[2];
if (!input) {
  process.stderr.write(
    "usage: writeRuntimeBaseline.ts <outcomes.json from runEval --json>\n",
  );
  process.exit(2);
}

const outcomes = JSON.parse(fs.readFileSync(input, "utf8")) as TaskOutcome[];
const baseline = runtimeBaselineFromOutcomes(outcomes);
const file = runtimeBaselinePath();

// The repository's formatting check reads this file, so it is written the way
// the formatter would write it rather than as raw JSON.stringify output.
let contents = `${JSON.stringify(baseline, null, 2)}\n`;
try {
  const { format } = await import("prettier");
  contents = await format(contents, { parser: "json" });
} catch {
  // Prettier is a development dependency; a checkout without it still gets a
  // valid file, and the formatting check fixes it later.
}
fs.writeFileSync(file, contents, "utf8");
process.stdout.write(`wrote ${baseline.tasks.length} tasks to ${file}\n`);
