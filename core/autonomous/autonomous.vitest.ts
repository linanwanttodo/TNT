import fs from "fs";
import os from "os";
import path from "path";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import {
  AutonomousGoalError,
  AutonomousGoalStore,
  budgetExhaustionReason,
  computeNextRunAt,
  MAX_STORED_REPORTS,
  remainingBudgetSummary,
} from "./index.js";

let tmpDir: string;
let nowMs: number;
let store: AutonomousGoalStore;

beforeEach(() => {
  tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-autonomous-"));
  nowMs = Date.parse("2026-12-20T10:00:00.000Z");
  store = new AutonomousGoalStore({
    dir: tmpDir,
    now: () => nowMs,
    intervalMinutes: 30,
  });
});

afterEach(() => {
  fs.rmSync(tmpDir, { recursive: true, force: true });
});

describe("AutonomousGoalStore", () => {
  it("persists a user goal as active and keeps one active per workspace", () => {
    const first = store.addGoal({
      title: "Improve TNT",
      detail: "Make the CLI faster without breaking tests",
      workspace: "/repo/a",
      budget: { maxRuns: 4, maxTokens: 1000 },
    });
    expect(first.status).toBe("active");
    expect(first.requiresConfirmation).toBe(false);
    const second = store.addGoal({
      title: "Second goal",
      detail: "Runs after the first finishes",
      workspace: "/repo/a",
    });
    expect(second.status).toBe("queued");
    expect(second.requiresConfirmation).toBe(false);
    const otherWorkspace = store.addGoal({
      title: "Other repo",
      detail: "Can run in parallel",
      workspace: "/repo/b",
    });
    expect(otherWorkspace.status).toBe("active");

    const reloaded = new AutonomousGoalStore({ dir: tmpDir }).listGoals();
    expect(reloaded.map((goal) => goal.id).sort()).toEqual(
      [first.id, second.id, otherWorkspace.id].sort(),
    );
    expect(store.pendingConfirmations()).toHaveLength(0);
  });

  it("queues agent proposals outside a direction and approves within one", () => {
    const outside = store.addGoal({
      title: "Proposal",
      detail: "Something new",
      source: "agent-proposed",
      workspace: "/repo/a",
    });
    expect(outside.status).toBe("queued");
    expect(outside.requiresConfirmation).toBe(true);
    expect(store.pendingConfirmations().map((goal) => goal.id)).toEqual([
      outside.id,
    ]);
    expect(store.approveGoal(outside.id).status).toBe("active");

    const direction = store.addGoal({
      title: "Direction",
      detail: "Optimize TNT",
      workspace: "/repo/dir",
    });
    const subgoal = store.addGoal({
      title: "Subgoal",
      detail: "Speed up startup",
      source: "agent-proposed",
      parentId: direction.id,
      workspace: "/repo/dir/sub",
    });
    expect(subgoal.requiresConfirmation).toBe(false);
    expect(subgoal.status).toBe("active");
    // Within the same workspace the direction is active, so the subgoal is
    // queued for exclusivity but does not need confirmation.
    const sameWorkspaceSubgoal = store.addGoal({
      title: "Same workspace subgoal",
      detail: "Refactor core",
      source: "agent-proposed",
      parentId: direction.id,
      workspace: "/repo/dir",
    });
    expect(sameWorkspaceSubgoal.requiresConfirmation).toBe(false);
    expect(sameWorkspaceSubgoal.status).toBe("queued");
    expect(() => store.approveGoal(sameWorkspaceSubgoal.id)).toThrow(
      AutonomousGoalError,
    );
    store.pauseGoal(direction.id);
    const promoted = store.promoteQueued();
    expect(promoted.map((goal) => goal.id)).toContain(sameWorkspaceSubgoal.id);
  });

  it("enforces due time, budget and running state on claimRun", () => {
    const goal = store.addGoal({
      title: "Budgeted goal",
      detail: "Check the build",
      workspace: "/repo/a",
      budget: { maxRuns: 1, maxTokens: 100, maxCostUsd: 1 },
    });
    const claimed = store.claimRun(goal.id, { force: true });
    expect(claimed.spent.runs).toBe(1);
    expect(claimed.runningSince).toBe(new Date(nowMs).toISOString());
    expect(() => store.claimRun(goal.id, { force: true })).toThrow(
      /already running/,
    );

    nowMs += 60_000;
    const settled = store.recordReport(goal.id, {
      summary: "tests pass",
      evidence: ["vitest run: 12 passed"],
      progress: true,
      tokens: 40,
      costUsd: 0.25,
    });
    expect(settled.spent.tokens).toBe(40);
    expect(settled.status).toBe("paused");
    expect(settled.blockers.join(" ")).toMatch(/run budget/);
    expect(budgetExhaustionReason(settled, nowMs)).toBe("run budget exhausted");
    expect(() => store.claimRun(goal.id)).toThrow(/not active/);
    expect(remainingBudgetSummary(settled, nowMs)).toContain("tokens 60/100");
  });

  it("pauses after two runs without progress and records structured reports", () => {
    const goal = store.addGoal({
      title: "Stuck goal",
      detail: "Try to move forward",
      workspace: "/repo/stuck",
    });
    store.claimRun(goal.id, { force: true });
    let updated = store.recordReport(goal.id, {
      summary: "looked around",
      evidence: [],
      progress: false,
    });
    expect(updated.status).toBe("active");
    expect(updated.consecutiveNoProgress).toBe(1);
    store.claimRun(goal.id, { force: true });
    updated = store.recordReport(goal.id, {
      summary: "still nothing",
      evidence: ["git status: clean"],
      progress: false,
    });
    expect(updated.status).toBe("paused");
    expect(updated.blockers[0]).toMatch(/without verified progress/);
    const reports = store.listReports(goal.id);
    expect(reports).toHaveLength(2);
    expect(reports[1].evidence).toEqual(["git status: clean"]);
    expect(store.dueGoals(nowMs + 10 * 60_000)).toHaveLength(0);
  });

  it("backs off failures, pauses after three and enforces rate-limit rest", () => {
    const goal = store.addGoal({
      title: "Flaky goal",
      detail: "May be rate limited",
      workspace: "/repo/rate",
    });
    const first = store.recordFailure(goal.id, {
      error: "rate limited",
      rateLimited: true,
    });
    const firstNext = Date.parse(first.nextRunAt ?? "");
    expect(firstNext - nowMs).toBeGreaterThanOrEqual(60 * 60_000);
    expect(first.status).toBe("active");
    nowMs += 2 * 60 * 60_000;
    const second = store.recordFailure(goal.id, { error: "timeout" });
    const secondNext = Date.parse(second.nextRunAt ?? "");
    expect(secondNext - nowMs).toBe(2 * 60 * 60_000);
    nowMs += 3 * 60 * 60_000;
    const third = store.recordFailure(goal.id, { error: "boom" });
    expect(third.status).toBe("paused");
    expect(third.blockers[0]).toMatch(/3 consecutive failures/);
    expect(store.listReports(goal.id)).toHaveLength(3);
  });

  it("supports pause, resume, redirect, stop-all and recovery", () => {
    const goal = store.addGoal({
      title: "Recoverable",
      detail: "Survives restart",
      workspace: "/repo/recover",
    });
    store.claimRun(goal.id, { force: true });
    const recovered = store.recoverInterrupted(nowMs + 1000);
    expect(recovered).toHaveLength(1);
    expect(recovered[0].runningSince).toBeUndefined();
    const reports = store.listReports(goal.id);
    expect(reports.at(-1)?.interrupted).toBe(true);

    store.redirectGoal(goal.id, {
      title: "Redirected",
      detail: "Focus on tests",
      nextRunAt: new Date(nowMs + 5000).toISOString(),
    });
    expect(store.getGoal(goal.id)?.title).toBe("Redirected");
    expect(store.dueGoals(nowMs + 4000)).toHaveLength(0);
    expect(store.dueGoals(nowMs + 5000)).toHaveLength(1);

    const paused = store.pauseGoal(goal.id);
    expect(paused.status).toBe("paused");
    const resumed = store.resumeGoal(goal.id);
    expect(resumed.status).toBe("active");
    expect(store.stopAll().map((entry) => entry.id)).toEqual([goal.id]);
    expect(store.getGoal(goal.id)?.status).toBe("paused");
    store.dropGoal(goal.id);
    expect(store.getGoal(goal.id)).toBeNull();
  });

  it("caps stored reports and writes private files", () => {
    const goal = store.addGoal({
      title: "Chatty goal",
      detail: "Many reports",
      workspace: "/repo/chatty",
    });
    for (let index = 0; index < MAX_STORED_REPORTS + 5; index += 1) {
      nowMs += 1000;
      store.recordReport(goal.id, {
        summary: `report ${index}`,
        evidence: [],
        progress: true,
      });
      if (store.getGoal(goal.id)?.status === "paused") {
        store.resumeGoal(goal.id);
      }
    }
    const reports = store.listReports(goal.id);
    expect(reports).toHaveLength(MAX_STORED_REPORTS);
    expect(reports[0].summary).toBe("report 5");
    const mode = fs.statSync(path.join(tmpDir, "goals.json")).mode & 0o777;
    expect(mode).toBe(0o600);
  });

  it("computes bounded exponential heartbeat delays", () => {
    const base = Date.parse("2026-12-20T00:00:00.000Z");
    expect(
      Date.parse(computeNextRunAt({ nowMs: base, intervalMinutes: 30 })) - base,
    ).toBe(30 * 60_000);
    expect(
      Date.parse(
        computeNextRunAt({
          nowMs: base,
          intervalMinutes: 30,
          consecutiveFailures: 2,
        }),
      ) - base,
    ).toBe(120 * 60_000);
    expect(
      Date.parse(
        computeNextRunAt({
          nowMs: base,
          intervalMinutes: 30,
          consecutiveFailures: 50,
        }),
      ) - base,
    ).toBe(24 * 60 * 60_000);
    expect(
      Date.parse(
        computeNextRunAt({
          nowMs: base,
          intervalMinutes: 5,
          rateLimited: true,
        }),
      ) - base,
    ).toBe(60 * 60_000);
  });
});
