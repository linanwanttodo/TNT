import { afterAll, describe, expect, it } from "vitest";

import { formatReport, runAgentTask } from "./harness.js";
import { TASKS } from "./tasks.js";
import type { TaskOutcome } from "./types.js";

/**
 * The guard: a task that regresses the agent loop turns this red, with the
 * failure text naming the call or the file that moved. The report is printed
 * once at the end so `npx vitest run eval/agent` shows the pass rate.
 */
const outcomes: TaskOutcome[] = [];

afterAll(() => {
  console.log(formatReport(outcomes));
});

describe("agent eval baseline", () => {
  it("has one id per task", () => {
    const ids = TASKS.map((task) => task.id);
    expect(new Set(ids).size).toBe(ids.length);
    expect(ids.length).toBeGreaterThanOrEqual(5);
  });

  for (const task of TASKS) {
    it(`${task.id}: ${task.title}`, async () => {
      const outcome = await runAgentTask(task);
      outcomes.push(outcome);
      expect(
        outcome.failures,
        `${task.id} failed:\n${outcome.failures.join("\n")}`,
      ).toEqual([]);
    }, 120_000);
  }
});
