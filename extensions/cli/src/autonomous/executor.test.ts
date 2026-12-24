import fs from "fs";
import os from "os";
import path from "path";

import {
  AutonomousGoalHost,
  AutonomousGoalStore,
  buildAutonomousWakeContext,
} from "core/autonomous/index.js";
import { SchedulerLock } from "core/scheduled/index.js";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { executeAutonomousGoal, parseAutonomousRunOutput } from "./executor.js";

let tmpDir: string;
let workspace: string;

beforeEach(() => {
  tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-goal-exec-"));
  workspace = path.join(tmpDir, "workspace");
  fs.mkdirSync(workspace, { recursive: true });
});

afterEach(() => {
  fs.rmSync(tmpDir, { recursive: true, force: true });
});

function fakeCli(name: string, body: string): string {
  const file = path.join(tmpDir, name);
  fs.writeFileSync(file, body);
  return file;
}

function contextFor(goalWorkspace: string) {
  const store = new AutonomousGoalStore({
    dir: path.join(tmpDir, "store"),
    now: () => Date.parse("2026-12-20T10:00:00.000Z"),
  });
  const goal = store.addGoal({
    title: "Ship feature",
    detail: "Implement the requested change",
    workspace: goalWorkspace,
  });
  return buildAutonomousWakeContext({
    goal,
    nowMs: Date.parse("2026-12-20T10:00:00.000Z"),
    timeZone: "UTC",
    runNumber: 1,
  });
}

describe("autonomous CLI executor", () => {
  it("parses progress evidence and usage from a stream-json result line", () => {
    const result = parseAutonomousRunOutput(
      [
        JSON.stringify({ type: "assistant", content: "working" }),
        JSON.stringify({
          type: "result",
          subtype: "success",
          content:
            "Fixed the bug\nEvidence: npm test; git commit abc123\nProgress: yes\nNext step: open PR",
          usage: { promptTokens: 100, completionTokens: 25, totalCost: 0.02 },
        }),
      ].join("\n"),
      0,
    );
    expect(result.summary).toBe("Fixed the bug");
    expect(result.evidence).toEqual(["npm test", "git commit abc123"]);
    expect(result.progress).toBe(true);
    expect(result.tokens).toBe(125);
    expect(result.costUsd).toBe(0.02);
    expect(result.nextStep).toBe("open PR");
  });

  it("treats a report without evidence as no verified progress", () => {
    const result = parseAutonomousRunOutput(
      JSON.stringify({
        type: "result",
        subtype: "success",
        content: "Looked around but tested nothing",
      }),
      0,
    );
    expect(result.progress).toBe(false);
    expect(result.evidence).toEqual([]);
  });

  it("rejects a non-zero run and surfaces the error result", () => {
    expect(() =>
      parseAutonomousRunOutput(
        JSON.stringify({
          type: "result",
          subtype: "error",
          error: "429 rate limit exceeded",
        }),
        1,
      ),
    ).toThrow(/429 rate limit exceeded/);
  });

  it("spawns a fake CLI in the goal workspace and records a verified report", async () => {
    const script = fakeCli(
      "fake-cli.mjs",
      `
import fs from "fs";
fs.writeFileSync("ran.txt", process.env.TNT_AUTONOMOUS_GOAL_ID ?? "missing");
process.stdout.write(JSON.stringify({
  type: "result",
  subtype: "success",
  content: "Implemented change\\nEvidence: npm test passed; commit deadbeef\\nProgress: yes",
  usage: { promptTokens: 80, completionTokens: 40, totalCost: 0.015 }
}) + "\\n");
`,
    );
    const goalDir = path.join(tmpDir, "goal-store");
    const goalStore = new AutonomousGoalStore({ dir: goalDir });
    const goal = goalStore.addGoal({
      title: "End to end",
      detail: "Runs a fake executor",
      workspace,
      budget: { maxRuns: 3 },
    });
    const host = new AutonomousGoalHost({
      store: goalStore,
      lock: new SchedulerLock(path.join(tmpDir, "locks")),
      owner: "e2e",
      runGoal: (context) => executeAutonomousGoal(context, { entry: script }),
      getPowerPolicy: async () => ({ pauseAutonomousGoals: false }),
    });
    expect(host.start()).toBe(true);
    await new Promise((resolve) => setTimeout(resolve, 400));
    host.stop();

    expect(fs.readFileSync(path.join(workspace, "ran.txt"), "utf8")).toBe(
      goal.id,
    );
    const updated = goalStore.getGoal(goal.id)!;
    expect(updated.status).toBe("active");
    expect(updated.spent.runs).toBe(1);
    expect(updated.spent.tokens).toBe(120);
    expect(updated.spent.costUsd).toBeCloseTo(0.015);
    expect(updated.nextRunAt).toBeTruthy();
    const reports = goalStore.listReports(goal.id);
    expect(reports).toHaveLength(1);
    expect(reports[0].summary).toBe("Implemented change");
    expect(reports[0].evidence).toEqual(["npm test passed", "commit deadbeef"]);
    expect(reports[0].progress).toBe(true);
  });

  it("rejects when the fake executor fails so failure backoff applies", async () => {
    const script = fakeCli(
      "failing-cli.mjs",
      `console.error(JSON.stringify({ type: "result", subtype: "error", error: "boom" }));
process.exit(1);
`,
    );
    const context = contextFor(workspace);
    await expect(
      executeAutonomousGoal(context, { entry: script }),
    ).rejects.toThrow(/boom/);
  });
});
