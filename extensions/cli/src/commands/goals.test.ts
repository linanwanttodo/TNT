import fs from "fs";
import os from "os";
import path from "path";

import { AutonomousGoalStore } from "core/autonomous/index.js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { autonomousGoalStore } from "../autonomous/host.js";

import { goalsCommand } from "./goals.js";

let tmpDir: string;
let previousGlobalDir: string | undefined;
let logSpy: ReturnType<typeof vi.spyOn>;
let errorSpy: ReturnType<typeof vi.spyOn>;

beforeEach(() => {
  tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-goals-cmd-"));
  previousGlobalDir = process.env.TNT_GLOBAL_DIR;
  process.env.TNT_GLOBAL_DIR = tmpDir;
  logSpy = vi.spyOn(console, "log").mockImplementation(() => {});
  errorSpy = vi.spyOn(console, "error").mockImplementation(() => {});
  process.exitCode = 0;
});

afterEach(() => {
  logSpy.mockRestore();
  errorSpy.mockRestore();
  process.exitCode = 0;
  if (previousGlobalDir === undefined) {
    delete process.env.TNT_GLOBAL_DIR;
  } else {
    process.env.TNT_GLOBAL_DIR = previousGlobalDir;
  }
  fs.rmSync(tmpDir, { recursive: true, force: true });
});

function output(): string {
  return logSpy.mock.calls.map((call) => call.join(" ")).join("\n");
}

describe("tnt goals command", () => {
  it("adds a goal and keeps its data under globalDir/autonomous", async () => {
    await goalsCommand("add", [], {
      title: "Improve startup",
      detail: "Cut cold start time",
      workspace: process.cwd(),
      maxRuns: "4",
    });
    expect(output()).toContain("Improve startup");
    expect(output()).toContain("tnt serve");
    expect(fs.existsSync(path.join(tmpDir, "autonomous", "goals.json"))).toBe(
      true,
    );
    const goals = autonomousGoalStore().listGoals();
    expect(goals).toHaveLength(1);
    expect(goals[0].status).toBe("active");
    expect(goals[0].budget.maxRuns).toBe(4);
  });

  it("lists budget and the latest verification, and shows recent reports", async () => {
    const store = autonomousGoalStore();
    const goal = store.addGoal({
      title: "Stabilize build",
      detail: "Fix flaky tests",
      workspace: process.cwd(),
      budget: { maxRuns: 5, maxTokens: 1000 },
    });
    store.recordReport(goal.id, {
      summary: "Ran the suite",
      evidence: ["npm test passed"],
      progress: true,
      tokens: 100,
      costUsd: 0.02,
    });

    await goalsCommand("list", [], {});
    const listText = output();
    expect(listText).toContain("Stabilize build");
    expect(listText).toContain("active");
    expect(listText).toContain("npm test passed");
    expect(listText).toContain("remaining");

    logSpy.mockClear();
    await goalsCommand("show", [goal.id], {});
    expect(output()).toContain("Ran the suite");
    expect(output()).toContain("recent reports");
  });

  it("supports json output with the last report attached", async () => {
    const store = autonomousGoalStore();
    const goal = store.addGoal({
      title: "JSON goal",
      detail: "Inspectable",
      workspace: process.cwd(),
    });
    store.recordReport(goal.id, {
      summary: "Verified",
      evidence: ["check"],
      progress: true,
    });
    logSpy.mockImplementation(() => {});
    await goalsCommand("list", [], { json: true });
    const raw = logSpy.mock.calls[0][0] as string;
    const parsed = JSON.parse(raw) as Array<{
      id: string;
      lastReport: { summary: string };
    }>;
    expect(parsed[0].id).toBe(goal.id);
    expect(parsed[0].lastReport.summary).toBe("Verified");
  });

  it("pauses, resumes and stops all runnable goals", async () => {
    const store = autonomousGoalStore();
    const goal = store.addGoal({
      title: "Toggle me",
      detail: "Pause and resume",
      workspace: "/repo/a",
    });
    await goalsCommand("pause", [goal.id], {});
    expect(store.getGoal(goal.id)!.status).toBe("paused");
    await goalsCommand("resume", [goal.id], {});
    expect(store.getGoal(goal.id)!.status).toBe("active");
    await goalsCommand("stop-all", [], {});
    expect(store.getGoal(goal.id)!.status).toBe("paused");
  });

  it("reports a missing goal with a non-zero exit code", async () => {
    await goalsCommand("pause", ["missing-id"], {});
    expect(errorSpy).toHaveBeenCalled();
    expect(process.exitCode).toBe(1);
  });

  it("refuses to pause a dropped goal and prints the store error", async () => {
    const store = new AutonomousGoalStore({
      dir: path.join(tmpDir, "autonomous"),
    });
    const goal = store.addGoal({
      title: "Gone",
      detail: "Dropped",
      workspace: "/repo/a",
    });
    await goalsCommand("drop", [goal.id], {});
    expect(store.getGoal(goal.id)).toBeNull();
    await goalsCommand("approve", [goal.id], {});
    expect(process.exitCode).toBe(1);
  });
});
