import fs from "fs";
import os from "os";
import path from "path";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { SchedulerLock } from "../scheduled/store.js";

import {
  AutonomousGoalHost,
  AutonomousGoalStore,
  type AutonomousHeartbeatContext,
  type AutonomousRunResult,
} from "./index.js";

let tmpDir: string;
let nowMs: number;
let store: AutonomousGoalStore;

beforeEach(() => {
  tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-autonomous-host-"));
  nowMs = Date.parse("2026-12-20T10:00:00.000Z");
  store = new AutonomousGoalStore({
    dir: tmpDir,
    now: () => nowMs,
    intervalMinutes: 20,
  });
});

afterEach(() => {
  fs.rmSync(tmpDir, { recursive: true, force: true });
});

function makeHost(
  runGoal: (
    context: AutonomousHeartbeatContext,
  ) => Promise<AutonomousRunResult>,
  options: {
    owner?: string;
    getPowerPolicy?: () => Promise<{ pauseAutonomousGoals: boolean }>;
    onPowerPaused?: (policy: { warning?: string }) => void;
  } = {},
): AutonomousGoalHost {
  return new AutonomousGoalHost({
    store,
    runGoal,
    lock: new SchedulerLock(tmpDir),
    owner: options.owner ?? "test-owner",
    now: () => nowMs,
    timeZone: "UTC",
    getPowerPolicy:
      options.getPowerPolicy ?? (async () => ({ pauseAutonomousGoals: false })),
    ...(options.onPowerPaused ? { onPowerPaused: options.onPowerPaused } : {}),
  });
}

async function runOneTick(
  runGoal: (
    context: AutonomousHeartbeatContext,
  ) => Promise<AutonomousRunResult>,
): Promise<void> {
  const host = makeHost(runGoal);
  expect(host.start()).toBe(true);
  await new Promise((resolve) => setTimeout(resolve, 30));
  host.stop();
}

describe("AutonomousGoalHost", () => {
  it("can restart after stop and run ticks again", async () => {
    store.addGoal({
      title: "Restarted work",
      detail: "Should run after restart",
      workspace: "/repo/a",
    });
    let runs = 0;
    const host = makeHost(async () => {
      runs += 1;
      return { summary: "done", progress: false };
    });
    expect(host.start()).toBe(true);
    host.stop();
    expect(host.start()).toBe(true);
    await new Promise((resolve) => setTimeout(resolve, 30));
    host.stop();
    expect(runs).toBeGreaterThan(0);
  });

  it("runs a queued goal, records verified progress and schedules the next run", async () => {
    const goal = store.addGoal({
      title: "Queued work",
      detail: "Finish after the active goal",
      workspace: "/repo/a",
      status: "queued",
    });
    expect(goal.status).toBe("queued");
    const seen: AutonomousHeartbeatContext[] = [];
    const host = makeHost(async (context) => {
      seen.push(context);
      return {
        summary: "Ran the test suite",
        evidence: ["npm test passed"],
        progress: true,
        tokens: 50,
        costUsd: 0.01,
      };
    });
    expect(host.start()).toBe(true);
    await new Promise((resolve) => setTimeout(resolve, 30));
    host.stop();

    const updated = store.getGoal(goal.id)!;
    expect(seen).toHaveLength(1);
    expect(seen[0].goal.status).toBe("active");
    expect(seen[0].runNumber).toBe(1);
    expect(updated.status).toBe("active");
    expect(updated.spent.runs).toBe(1);
    expect(updated.spent.tokens).toBe(50);
    expect(updated.consecutiveNoProgress).toBe(0);
    expect(updated.nextRunAt).toBe(new Date(nowMs + 20 * 60_000).toISOString());
    const reports = store.listReports(goal.id);
    expect(reports).toHaveLength(1);
    expect(reports[0].progress).toBe(true);
    expect(reports[0].evidence).toEqual(["npm test passed"]);
  });

  it("stalls and pauses after two runs without verified progress", async () => {
    const goal = store.addGoal({
      title: "Stalling work",
      detail: "Never reports evidence",
      workspace: "/repo/a",
    });
    const stalling = async () => ({
      summary: "Looked around",
      evidence: [],
      progress: false,
    });
    await runOneTick(stalling);
    const afterFirst = store.getGoal(goal.id)!;
    expect(afterFirst.status).toBe("active");
    expect(afterFirst.consecutiveNoProgress).toBe(1);

    nowMs = Date.parse(afterFirst.nextRunAt!);
    await runOneTick(stalling);
    const afterSecond = store.getGoal(goal.id)!;
    expect(afterSecond.status).toBe("paused");
    expect(afterSecond.consecutiveNoProgress).toBe(2);
    expect(afterSecond.blockers[0]).toContain("without verified progress");
    expect(afterSecond.nextRunAt).toBeUndefined();
  });

  it("pauses a goal once its run or token budget is exhausted", async () => {
    const runBudgeted = store.addGoal({
      title: "One run only",
      detail: "Budget is one heartbeat",
      workspace: "/repo/a",
      budget: { maxRuns: 1 },
    });
    const tokenBudgeted = store.addGoal({
      title: "Token cap",
      detail: "Stops when tokens run out",
      workspace: "/repo/b",
      budget: { maxTokens: 100 },
    });
    const host = makeHost(async (context) => ({
      summary: "Made progress",
      evidence: ["commit abc123"],
      progress: true,
      tokens: context.goal.title === "Token cap" ? 120 : 10,
    }));
    expect(host.start()).toBe(true);
    await new Promise((resolve) => setTimeout(resolve, 30));
    host.stop();

    const runsGoal = store.getGoal(runBudgeted.id)!;
    expect(runsGoal.status).toBe("paused");
    expect(runsGoal.blockers[0]).toBe("run budget exhausted");

    const tokensGoal = store.getGoal(tokenBudgeted.id)!;
    expect(tokensGoal.status).toBe("paused");
    expect(tokensGoal.blockers[0]).toBe("token budget exhausted");
  });

  it("backs off on failures and pauses after three consecutive failures", async () => {
    const goal = store.addGoal({
      title: "Flaky work",
      detail: "Executor keeps throwing",
      workspace: "/repo/a",
    });
    const failing = async () => {
      throw new Error("executor failed");
    };

    await runOneTick(failing);
    let current = store.getGoal(goal.id)!;
    expect(current.status).toBe("active");
    expect(current.consecutiveFailures).toBe(1);
    expect(current.nextRunAt).toBe(new Date(nowMs + 40 * 60_000).toISOString());

    nowMs = Date.parse(current.nextRunAt!);
    await runOneTick(failing);
    current = store.getGoal(goal.id)!;
    expect(current.consecutiveFailures).toBe(2);
    expect(current.nextRunAt).toBe(new Date(nowMs + 80 * 60_000).toISOString());

    nowMs = Date.parse(current.nextRunAt!);
    await runOneTick(failing);
    current = store.getGoal(goal.id)!;
    expect(current.status).toBe("paused");
    expect(current.consecutiveFailures).toBe(3);
    expect(current.blockers[0]).toContain("3 consecutive failures");
  });

  it("rests at least an hour after a rate-limit failure", async () => {
    const goal = store.addGoal({
      title: "Rate limited",
      detail: "Provider returns 429",
      workspace: "/repo/a",
    });
    await runOneTick(async () => {
      throw new Error("429 rate limit exceeded");
    });
    const updated = store.getGoal(goal.id)!;
    expect(updated.nextRunAt).toBe(new Date(nowMs + 60 * 60_000).toISOString());
  });

  it("lets only one leader host run goals and followers skip ticks", async () => {
    const goal = store.addGoal({
      title: "Single leader",
      detail: "Only the leader may claim",
      workspace: "/repo/a",
    });
    let leaderRuns = 0;
    let followerRuns = 0;
    const leader = makeHost(
      async () => {
        leaderRuns += 1;
        return { summary: "leader ran", evidence: ["ok"], progress: true };
      },
      { owner: "leader" },
    );
    const follower = makeHost(
      async () => {
        followerRuns += 1;
        return { summary: "follower ran", progress: false };
      },
      { owner: "follower" },
    );
    expect(leader.start()).toBe(true);
    await new Promise((resolve) => setTimeout(resolve, 30));
    await leader.tick();
    const followerTick = await follower.tick();
    leader.stop();
    expect(followerTick.skipped).toBe("not-leader");
    expect(leaderRuns).toBe(1);
    expect(followerRuns).toBe(0);
    expect(store.getGoal(goal.id)!.spent.runs).toBe(1);
  });

  it("does not claim goals while the battery policy pauses autonomous work", async () => {
    const goal = store.addGoal({
      title: "Battery guarded",
      detail: "Paused at critical battery",
      workspace: "/repo/a",
    });
    let paused = true;
    let pausedNotices = 0;
    const host = makeHost(
      async () => ({
        summary: "ran",
        evidence: ["ok"],
        progress: true,
      }),
      {
        getPowerPolicy: async () => ({ pauseAutonomousGoals: paused }),
        onPowerPaused: () => {
          pausedNotices += 1;
        },
      },
    );
    host.start();
    await new Promise((resolve) => setTimeout(resolve, 30));
    const first = await host.tick();
    const second = await host.tick();
    expect(first.pausedByPower).toBe(true);
    expect(first.skipped).toBe("paused-by-power");
    expect(second.pausedByPower).toBe(true);
    expect(pausedNotices).toBe(1);
    const untouched = store.getGoal(goal.id)!;
    expect(untouched.status).toBe("active");
    expect(untouched.spent.runs).toBe(0);
    expect(store.listReports(goal.id)).toHaveLength(0);

    paused = false;
    const resumed = await host.tick();
    host.stop();
    expect(resumed.pausedByPower).toBe(false);
    expect(store.getGoal(goal.id)!.spent.runs).toBe(1);
  });
});
