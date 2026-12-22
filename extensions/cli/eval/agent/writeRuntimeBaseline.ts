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
fs.writeFileSync(
  runtimeBaselinePath(),
  `${JSON.stringify(baseline, null, 2)}\n`,
  "utf8",
);
process.stdout.write(
  `wrote ${baseline.tasks.length} tasks to ${runtimeBaselinePath()}\n`,
);
