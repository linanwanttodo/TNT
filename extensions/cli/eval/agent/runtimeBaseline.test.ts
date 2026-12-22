import { describe, expect, it } from "vitest";

import {
  compareRuntimeBaseline,
  formatRuntimeDiff,
  loadRuntimeBaseline,
  runtimeBaselineFromOutcomes,
} from "./runtimeBaseline.js";
import { TASKS } from "./tasks.js";
import type { TaskOutcome } from "./types.js";

function outcome(
  id: string,
  overrides: Partial<TaskOutcome> = {},
): TaskOutcome {
  return {
    id,
    title: id,
    passed: true,
    durationMs: 1,
    mainRequests: 2,
    toolCalls: ["Read"],
    failures: [],
    stdout: "",
    stderr: "",
    ...overrides,
  };
}

describe("agent eval runtime baseline", () => {
  it("records the outcome shape of every task", () => {
    const baseline = runtimeBaselineFromOutcomes([outcome("a"), outcome("b")]);
    expect(baseline.tasks).toHaveLength(2);
    expect(baseline.tasks[0]).toEqual({
      id: "a",
      passed: true,
      mainRequests: 2,
      tools: ["Read"],
    });
  });

  it("matches the recorded baseline file", () => {
    const baseline = loadRuntimeBaseline();
    expect(baseline.tasks.length).toBeGreaterThan(0);
    for (const task of baseline.tasks) {
      expect(task.id).not.toBe("");
    }
  });

  it("records every task in the suite", () => {
    const baseline = loadRuntimeBaseline();
    expect(baseline.tasks.map((task) => task.id)).toEqual(
      TASKS.map((task) => task.id),
    );
  });

  it("reports a task that used to pass and fails now", () => {
    const baseline = {
      tasks: [{ id: "a", passed: true, mainRequests: 2, tools: ["Read"] }],
    };
    const differences = compareRuntimeBaseline(baseline, [
      outcome("a", { passed: false }),
    ]);
    expect(differences).toHaveLength(1);
    expect(differences[0]).toMatchObject({ id: "a", kind: "regressed" });
    expect(formatRuntimeDiff(differences)).toContain("regressed");
  });

  it("reports a task that costs more turns", () => {
    const baseline = {
      tasks: [{ id: "a", passed: true, mainRequests: 2, tools: ["Read"] }],
    };
    const differences = compareRuntimeBaseline(baseline, [
      outcome("a", { mainRequests: 5 }),
    ]);
    expect(differences).toHaveLength(1);
    expect(differences[0].detail).toContain("model turns");
  });

  it("reports a task that drives different tools", () => {
    const baseline = {
      tasks: [{ id: "a", passed: true, mainRequests: 2, tools: ["Read"] }],
    };
    const differences = compareRuntimeBaseline(baseline, [
      outcome("a", { toolCalls: ["Read", "Edit"] }),
    ]);
    expect(differences).toHaveLength(1);
    expect(differences[0].detail).toContain("Read, Edit");
  });

  it("reports a task that appeared or vanished", () => {
    const added = compareRuntimeBaseline({ tasks: [] }, [outcome("a")]);
    expect(added[0]).toMatchObject({ id: "a", kind: "added" });

    const removed = compareRuntimeBaseline(
      { tasks: [{ id: "a", passed: true, mainRequests: 2, tools: [] }] },
      [],
    );
    expect(removed[0]).toMatchObject({ id: "a", kind: "removed" });
  });
});
