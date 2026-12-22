import { afterAll, describe, expect, it } from "vitest";

import {
  COVERED_CATEGORIES,
  EVAL_CATEGORIES,
  tasksByCategory,
  uncoveredCategories,
} from "./catalog.js";
import { formatReport, runAgentTask } from "./harness.js";
import {
  compareRuntimeBaseline,
  formatRuntimeDiff,
  loadRuntimeBaseline,
} from "./runtimeBaseline.js";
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

  it("keeps a task for every covered category", () => {
    const grouped = tasksByCategory();
    for (const category of COVERED_CATEGORIES) {
      expect(grouped[category].length, category).toBeGreaterThan(0);
    }
    expect(uncoveredCategories()).toEqual(
      EVAL_CATEGORIES.filter(
        (category) => !COVERED_CATEGORIES.includes(category),
      ),
    );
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

  it("costs the same turns and drives the same tools as the recorded baseline", () => {
    const differences = compareRuntimeBaseline(loadRuntimeBaseline(), outcomes);
    expect(formatRuntimeDiff(differences)).toBe(
      "the run matches the runtime baseline",
    );
  });
});
