/**
 * Read the agent baseline by hand:
 *
 *   npx tsx eval/agent/runEval.ts [--json] [--task <id>] [--baseline]
 *
 * It needs the built CLI (`npm run build`): the tasks spawn dist/tnt.js the
 * same way the e2e suite does. Each task gets its own temp HOME and its own
 * scripted endpoint, so a run leaves nothing behind in the real one.
 *
 * With `--baseline` the run is also compared against the recorded runtime
 * baseline: a task that used to pass and fails now, or that costs a
 * different number of turns or drives different tools, is reported and the
 * command exits non-zero.
 */
const args = process.argv.slice(2);
const json = args.includes("--json");
const compare = args.includes("--baseline");
const taskFlag = args.indexOf("--task");
const taskId = taskFlag >= 0 ? args[taskFlag + 1] : undefined;

const { TASKS } = await import("./tasks.js");
const { formatReport, runAgentTask } = await import("./harness.js");

const selected = taskId ? TASKS.filter((task) => task.id === taskId) : TASKS;
if (selected.length === 0) {
  process.stderr.write(
    `No task "${taskId}". Known tasks: ${TASKS.map((task) => task.id).join(", ")}\n`,
  );
  process.exit(2);
}

const outcomes = [];
for (const task of selected) {
  outcomes.push(await runAgentTask(task));
}

process.stdout.write(
  json
    ? `${JSON.stringify(outcomes, null, 2)}\n`
    : `${formatReport(outcomes)}\n`,
);

let failed = !outcomes.every((outcome) => outcome.passed);
if (compare) {
  const { compareRuntimeBaseline, formatRuntimeDiff, loadRuntimeBaseline } =
    await import("./runtimeBaseline.js");
  const differences = compareRuntimeBaseline(loadRuntimeBaseline(), outcomes);
  if (differences.length > 0) {
    process.stdout.write(`\n${formatRuntimeDiff(differences)}\n`);
    failed = true;
  }
}
process.exit(failed ? 1 : 0);
