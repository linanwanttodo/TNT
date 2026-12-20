import fs from "fs";
import os from "os";
import path from "path";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  AutonomousGoalStore,
  AutonomousHeartbeatRunner,
  buildAutonomousWakeContext,
  buildAutonomousWakePrompt,
  type AutonomousHeartbeatContext,
  type AutonomousReport,
  type AutonomousRunResult,
} from "./index.js";

let tmpDir: string;
let nowMs: number;
let store: AutonomousGoalStore;

beforeEach(() => {
  tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-heartbeat-"));
  nowMs = Date.parse("2026-12-20T10:00:00.000Z");
  store = new AutonomousGoalStore({
    dir: tmpDir,
    now: () => nowMs,
    intervalMinutes: 20,
  });
});

afterEach(() => {
  vi.useRealTimers();
  fs.rmSync(tmpDir, { recursive: true, force: true });
});

function makeRunner(
  runGoal: (
    context: AutonomousHeartbeatContext,
  ) => Promise<AutonomousRunResult>,
  overrides: { intervalMs?: number } = {},
): AutonomousHeartbeatRunner {
  return new AutonomousHeartbeatRunner({
    store,
    runGoal,
    now: () => nowMs,
    timeZone: "UTC",
    ...overrides,
  });
}

describe("buildAutonomousWakePrompt / buildAutonomousWakeContext", () => {
  it("includes time, goal, budget, last five reports and safety rules", () => {
    const goal = store.addGoal({
      title: "Stabilize build",
      detail: "Fix flaky core tests without widening scope",
      workspace: "/repo/build",
      budget: { maxTokens: 1000, maxRuns: 5 },
    });
    nowMs += 1000;
    const reports: AutonomousReport[] = Array.from(
      { length: 6 },
      (_, index) => ({
        goalId: goal.id,
        at: new Date(nowMs + index * 1000).toISOString(),
        summary: `report ${index}`,
        evidence: [`evidence ${index}`],
        progress: index % 2 === 0,
        nextStep: `next ${index}`,
        blockers: index === 5 ? ["needs user approval"] : undefined,
      }),
    );
    const context = buildAutonomousWakeContext({
      goal: { ...goal, spent: { tokens: 100, costUsd: 0.25, runs: 2 } },
      runNumber: 2,
      recentReports: reports,
      nowMs: Date.parse("2026-12-20T10:00:00.000Z"),
      timeZone: "UTC",
      existingPrompt: "Existing turn prefix\nmust stay first.",
    });

    expect(context.runNumber).toBe(2);
    expect(context.attempt).toBe(2);
    expect(context.budgetSummary).toBe("tokens 900/1000, runs 3/5");
    expect(context.recentReports).toHaveLength(5);
    expect(context.recentReports[0].summary).toBe("report 1");
    expect(context.recentReports.map((report) => report.summary)).not.toContain(
      "report 0",
    );

    const prompt = context.wakePrompt;
    expect(prompt.startsWith("Existing turn prefix\nmust stay first.")).toBe(
      true,
    );
    expect(prompt).toContain("Current local time: 2026-12-20 10:00 (UTC)");
    expect(prompt).toContain("Stabilize build");
    expect(prompt).toContain("Fix flaky core tests without widening scope");
    expect(prompt).toContain("/repo/build");
    expect(prompt).toContain("tokens 900/1000");
    expect(prompt).toContain("Spent: tokens 100, cost $0.2500, runs 2");
    expect(prompt).toContain("evidence 5");
    expect(prompt).toContain("Next step: next 5");
    expect(prompt).toContain("Blockers: needs user approval");
    expect(prompt).not.toContain("evidence 0");
    expect(prompt).toMatch(/verify evidence.*before claiming progress/i);
    expect(prompt).toMatch(/do not bypass permissions/i);
    expect(prompt).toMatch(/requiring user input must stay blocked or queued/i);
    expect(prompt).toMatch(/do not push to main unless the goal explicitly/i);
    expect(prompt).toMatch(/output bounded/i);
    expect(context.signal.aborted).toBe(false);

    // The context holds a snapshot, not live references into the store.
    context.goal.title = "mutated";
    expect(goal.title).toBe("Stabilize build");
  });

  it("builds a prompt directly without an existing prefix", () => {
    const goal = store.addGoal({
      title: "Standalone",
      detail: "No prior prompt",
      workspace: "/repo/solo",
    });
    const prompt = buildAutonomousWakePrompt({
      goal,
      nowMs: Date.parse("2026-12-20T10:00:00.000Z"),
      timeZone: "UTC",
    });
    expect(prompt).toContain("run 1");
    expect(prompt).toContain("No previous reports");
    expect(prompt).toMatch(/Remaining: unbounded/);
    expect(prompt).toMatch(/Do not push to main/);
  });
});

describe("AutonomousHeartbeatRunner", () => {
  it("wakes a due goal and persists its report, evidence and budget spend", async () => {
    const goal = store.addGoal({
      title: "Improve startup",
      detail: "Measure and reduce startup time",
      workspace: "/repo/startup",
      budget: { maxTokens: 1000, maxCostUsd: 1, maxRuns: 5 },
    });
    let seenContext: AutonomousHeartbeatContext | undefined;
    const runGoal = vi.fn(
      async (
        context: AutonomousHeartbeatContext,
      ): Promise<AutonomousRunResult> => {
        seenContext = context;
        return {
          summary: "profiled startup and removed eager import",
          evidence: ["vitest core: 12 passed", "git show --stat: abc123"],
          progress: true,
          tokens: 120,
          costUsd: 0.5,
          nextStep: "split another module",
        };
      },
    );
    const runner = makeRunner(runGoal);
    const result = await runner.runOnce();

    expect(result.skipped).toBeUndefined();
    expect(result.outcomes).toHaveLength(1);
    expect(result.outcomes[0]).toMatchObject({
      goalId: goal.id,
      outcome: "reported",
      reportRecorded: true,
      status: "active",
    });
    expect(runGoal).toHaveBeenCalledTimes(1);
    expect(seenContext?.runNumber).toBe(1);
    expect(seenContext?.budgetSummary).toBe(
      "tokens 1000/1000, cost $1.0000/$1.0000, runs 4/5",
    );
    expect(seenContext?.wakePrompt).toContain("Current local time:");
    expect(seenContext?.wakePrompt).toContain("Improve startup");
    expect(seenContext?.recentReports).toHaveLength(0);
    expect(seenContext?.signal.aborted).toBe(false);

    const updated = store.getGoal(goal.id);
    expect(updated?.spent).toMatchObject({
      tokens: 120,
      costUsd: 0.5,
      runs: 1,
    });
    expect(updated?.nextRunAt).toBe(
      new Date(nowMs + 20 * 60_000).toISOString(),
    );
    const reports = store.listReports(goal.id);
    expect(reports).toHaveLength(1);
    expect(reports[0]).toMatchObject({
      summary: "profiled startup and removed eager import",
      evidence: ["vitest core: 12 passed", "git show --stat: abc123"],
      progress: true,
      nextStep: "split another module",
      spent: { tokens: 120, costUsd: 0.5 },
    });
  });

  it("skips goals that are not due yet", async () => {
    const goal = store.addGoal({
      title: "Later",
      detail: "Scheduled in the future",
      workspace: "/repo/later",
    });
    store.redirectGoal(goal.id, {
      nextRunAt: new Date(nowMs + 10 * 60_000).toISOString(),
    });
    const runGoal = vi.fn(async (): Promise<AutonomousRunResult> => ({
      summary: "should not run",
      progress: true,
    }));
    const runner = makeRunner(runGoal);
    const result = await runner.runOnce();

    expect(result.outcomes).toEqual([]);
    expect(runGoal).not.toHaveBeenCalled();
  });

  it("handles budget exhaustion gracefully and pauses the goal", async () => {
    const goal = store.addGoal({
      title: "Exhausted",
      detail: "No runs left",
      workspace: "/repo/exhausted",
      budget: { maxRuns: 0 },
    });
    const runGoal = vi.fn(async (): Promise<AutonomousRunResult> => ({
      summary: "never called",
      progress: true,
    }));
    const runner = makeRunner(runGoal);
    const result = await runner.runOnce();

    expect(runGoal).not.toHaveBeenCalled();
    expect(result.outcomes).toHaveLength(1);
    expect(result.outcomes[0]).toMatchObject({
      goalId: goal.id,
      outcome: "skipped",
      reportRecorded: true,
      status: "paused",
    });
    expect(result.outcomes[0].reason).toMatch(/budgetExhausted: run budget/);
    const updated = store.getGoal(goal.id);
    expect(updated?.status).toBe("paused");
    expect(updated?.blockers.join(" ")).toMatch(/run budget exhausted/);
    const reports = store.listReports(goal.id);
    expect(reports).toHaveLength(1);
    expect(reports[0].summary).toMatch(/heartbeat skipped/);
    expect(reports[0].blockers?.join(" ")).toMatch(/run budget exhausted/);
    expect(await runner.runOnce()).toMatchObject({ outcomes: [] });
  });

  it("records thrown errors as failures with backoff and rate-limit rest", async () => {
    const failing = store.addGoal({
      title: "Failing",
      detail: "Provider error",
      workspace: "/repo/failing",
    });
    const limited = store.addGoal({
      title: "Limited",
      detail: "Provider rate limit",
      workspace: "/repo/limited",
    });
    const runGoal = vi.fn(
      async (
        context: AutonomousHeartbeatContext,
      ): Promise<AutonomousRunResult> => {
        if (context.goal.id === failing.id) {
          throw new Error("boom");
        }
        throw Object.assign(new Error("too many requests"), { status: 429 });
      },
    );
    const runner = makeRunner(runGoal);
    const result = await runner.runOnce();

    expect(result.outcomes).toHaveLength(2);
    const failingOutcome = result.outcomes.find(
      (entry) => entry.goalId === failing.id,
    );
    expect(failingOutcome).toMatchObject({
      outcome: "failed",
      error: "boom",
      reportRecorded: true,
      status: "active",
    });
    expect(failingOutcome?.rateLimited).toBeUndefined();
    expect(Date.parse(failingOutcome?.nextRunAt ?? "")).toBe(
      nowMs + 40 * 60_000,
    );
    const limitedOutcome = result.outcomes.find(
      (entry) => entry.goalId === limited.id,
    );
    expect(limitedOutcome).toMatchObject({
      outcome: "failed",
      rateLimited: true,
      status: "active",
    });
    expect(Date.parse(limitedOutcome?.nextRunAt ?? "")).toBe(
      nowMs + 60 * 60_000,
    );

    const updated = store.getGoal(failing.id);
    expect(updated?.consecutiveFailures).toBe(1);
    expect(updated?.runningSince).toBeUndefined();
    expect(store.listReports(failing.id)[0]).toMatchObject({
      summary: "boom",
      evidence: [],
      progress: false,
    });
    expect(await runner.runOnce(nowMs + 60_000)).toMatchObject({
      outcomes: [],
    });
  });

  it("keeps processing other goals when one goal fails", async () => {
    const first = store.addGoal({
      title: "Broken goal",
      detail: "Throws",
      workspace: "/repo/broken",
      priority: 10,
    });
    const second = store.addGoal({
      title: "Healthy goal",
      detail: "Succeeds",
      workspace: "/repo/healthy",
      priority: 1,
    });
    const runGoal = vi.fn(
      async (
        context: AutonomousHeartbeatContext,
      ): Promise<AutonomousRunResult> => {
        if (context.goal.id === first.id) {
          throw new Error("broken");
        }
        return {
          summary: "healthy run",
          evidence: ["test passed"],
          progress: true,
        };
      },
    );
    const runner = makeRunner(runGoal);
    const result = await runner.runOnce();

    expect(result.outcomes).toHaveLength(2);
    expect(
      result.outcomes.find((entry) => entry.goalId === first.id)?.outcome,
    ).toBe("failed");
    expect(
      result.outcomes.find((entry) => entry.goalId === second.id)?.outcome,
    ).toBe("reported");
    expect(store.listReports(second.id)[0].summary).toBe("healthy run");
    expect(store.getGoal(second.id)?.spent.runs).toBe(1);
  });

  it("does not double-run a concurrent tick", async () => {
    const goal = store.addGoal({
      title: "Slow",
      detail: "Takes a while",
      workspace: "/repo/slow",
    });
    let resolveRun: ((result: AutonomousRunResult) => void) | undefined;
    const runGoal = vi.fn(
      () =>
        new Promise<AutonomousRunResult>((resolve) => {
          resolveRun = resolve;
        }),
    );
    const runner = makeRunner(runGoal);

    const first = runner.runOnce();
    const concurrent = await runner.runOnce();
    expect(concurrent.skipped).toBe("already-running");
    expect(concurrent.outcomes).toEqual([]);
    expect(runGoal).toHaveBeenCalledTimes(1);

    resolveRun?.({
      summary: "finished once",
      evidence: ["one report"],
      progress: true,
    });
    const finished = await first;
    expect(finished.outcomes[0].outcome).toBe("reported");
    expect(runGoal).toHaveBeenCalledTimes(1);
    expect(store.listReports(goal.id)).toHaveLength(1);
  });

  it("skips paused and stop-all goals", async () => {
    const paused = store.addGoal({
      title: "Paused",
      detail: "Already paused",
      workspace: "/repo/paused",
    });
    store.pauseGoal(paused.id);
    const stopped = store.addGoal({
      title: "Stopped",
      detail: "Stopped by user",
      workspace: "/repo/stopped",
    });
    store.stopAll();
    const runGoal = vi.fn(async (): Promise<AutonomousRunResult> => ({
      summary: "should not run",
      progress: true,
    }));
    const runner = makeRunner(runGoal);
    const result = await runner.runOnce();

    expect(result.outcomes).toEqual([]);
    expect(runGoal).not.toHaveBeenCalled();
    expect(store.getGoal(stopped.id)?.status).toBe("paused");
  });

  it("aborts in-flight runs on stop and refuses later ticks", async () => {
    const goal = store.addGoal({
      title: "Abortable",
      detail: "Waits for signal",
      workspace: "/repo/abort",
    });
    let seenSignal: AbortSignal | undefined;
    const runGoal = vi.fn(
      (context: AutonomousHeartbeatContext) =>
        new Promise<AutonomousRunResult>((_resolve, reject) => {
          seenSignal = context.signal;
          context.signal.addEventListener(
            "abort",
            () => reject(new Error("aborted by runner stop")),
            { once: true },
          );
        }),
    );
    const runner = makeRunner(runGoal);
    const pending = runner.runOnce();
    expect(seenSignal?.aborted).toBe(false);

    runner.stop();
    expect(seenSignal?.aborted).toBe(true);
    const result = await pending;
    expect(result.outcomes[0]).toMatchObject({
      goalId: goal.id,
      outcome: "aborted",
      reportRecorded: true,
    });
    expect(store.getGoal(goal.id)?.runningSince).toBeUndefined();
    expect(store.getGoal(goal.id)?.consecutiveFailures).toBe(1);

    const afterStop = await runner.runOnce();
    expect(afterStop.skipped).toBe("stopped");
    expect(runGoal).toHaveBeenCalledTimes(1);
  });

  it("promotes queued goals before selecting due goals", async () => {
    const active = store.addGoal({
      title: "Active",
      detail: "Blocks workspace",
      workspace: "/repo/queue",
    });
    const queued = store.addGoal({
      title: "Queued",
      detail: "Waits for workspace",
      workspace: "/repo/queue",
    });
    expect(queued.status).toBe("queued");
    store.pauseGoal(active.id);
    const runGoal = vi.fn(async (): Promise<AutonomousRunResult> => ({
      summary: "promoted run",
      evidence: ["ran after promotion"],
      progress: true,
    }));
    const runner = makeRunner(runGoal);
    const result = await runner.runOnce();

    expect(result.promotedGoalIds).toEqual([queued.id]);
    expect(result.outcomes).toHaveLength(1);
    expect(result.outcomes[0]).toMatchObject({
      goalId: queued.id,
      outcome: "reported",
    });
    expect(store.getGoal(queued.id)?.status).toBe("active");
  });

  it("recovers interrupted runs only through recoverOnStartup", async () => {
    const goal = store.addGoal({
      title: "Interrupted",
      detail: "Left running by crash",
      workspace: "/repo/recover",
    });
    store.claimRun(goal.id);
    const runGoal = vi.fn(async (): Promise<AutonomousRunResult> => ({
      summary: "should not run",
      progress: true,
    }));
    const runner = makeRunner(runGoal);

    const tick = await runner.runOnce();
    expect(tick.outcomes).toEqual([]);
    expect(store.listReports(goal.id)).toHaveLength(0);

    const recovered = runner.recoverOnStartup();
    expect(recovered.map((entry) => entry.id)).toEqual([goal.id]);
    const reports = store.listReports(goal.id);
    expect(reports).toHaveLength(1);
    expect(reports[0].interrupted).toBe(true);
    expect(store.getGoal(goal.id)?.runningSince).toBeUndefined();
  });

  it("runs on interval ticks and stops cleanly", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-12-20T10:00:00.000Z"));
    const timerDir = fs.mkdtempSync(
      path.join(os.tmpdir(), "tnt-heartbeat-timer-"),
    );
    try {
      const timerStore = new AutonomousGoalStore({
        dir: timerDir,
        now: () => Date.now(),
        intervalMinutes: 20,
      });
      const goal = timerStore.addGoal({
        title: "Timed",
        detail: "Runs from interval",
        workspace: "/repo/timed",
      });
      const runGoal = vi.fn(async (): Promise<AutonomousRunResult> => ({
        summary: "timer run",
        evidence: ["timer evidence"],
        progress: true,
      }));
      const runner = new AutonomousHeartbeatRunner({
        store: timerStore,
        runGoal,
        now: () => Date.now(),
        timeZone: "UTC",
        intervalMs: 1000,
      });
      runner.start();
      await vi.advanceTimersByTimeAsync(1000);
      expect(runGoal).toHaveBeenCalledTimes(1);
      expect(timerStore.listReports(goal.id)[0].summary).toBe("timer run");

      runner.stop();
      await vi.advanceTimersByTimeAsync(5000);
      expect(runGoal).toHaveBeenCalledTimes(1);
      const manual = await runner.runOnce();
      expect(manual.skipped).toBe("stopped");
    } finally {
      vi.useRealTimers();
      fs.rmSync(timerDir, { recursive: true, force: true });
    }
  });
});
