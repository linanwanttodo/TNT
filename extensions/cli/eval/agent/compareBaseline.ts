import fs from "node:fs";

import {
  compareRuntimeBaseline,
  formatRuntimeDiff,
  loadRuntimeBaseline,
} from "./runtimeBaseline.js";
import type { TaskOutcome } from "./types.js";

/**
 * Compare a finished baseline run with the recorded one.
 *
 *   npx tsx eval/agent/compareBaseline.ts <outcomes.json>
 *
 * The exit code is what a scheduled run reports: a task that used to pass and
 * fails now, or that costs a different number of turns or drives different
 * tools, is a drift worth a look even when every task still passes.
 */
const input = process.argv[2];
if (!input) {
  process.stderr.write(
    "usage: compareBaseline.ts <outcomes.json from runEval --json>\n",
  );
  process.exit(2);
}

const outcomes = JSON.parse(fs.readFileSync(input, "utf8")) as TaskOutcome[];
const differences = compareRuntimeBaseline(loadRuntimeBaseline(), outcomes);

if (differences.length === 0) {
  process.stdout.write("the run matches the runtime baseline\n");
  process.exit(0);
}

process.stdout.write(`${formatRuntimeDiff(differences)}\n`);
process.exit(1);
