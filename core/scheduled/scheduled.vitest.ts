import * as fs from "fs";
import * as os from "os";
import * as path from "path";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { nextCronRun, parseCron } from "./cron.js";
import { Scheduler } from "./scheduler.js";
import { previewSchedule, ScheduledStore, SchedulerLock } from "./store.js";

describe("cron parsing", () => {
  it("parses steps, ranges, lists and names", () => {
    const spec = parseCron("*/15 9-17 * jan-mar mon-fri");
    expect([...spec.minute]).toEqual([0, 15, 30, 45]);
    expect(spec.hour.has(9) && spec.hour.has(17) && !spec.hour.has(18)).toBe(
      true,
    );
    expect([...spec.month]).toEqual([1, 2, 3]);
    expect([...spec.dayOfWeek].sort()).toEqual([1, 2, 3, 4, 5]);
  });

  it("rejects invalid expressions", () => {
    expect(() => parseCron("* * * *")).toThrow();
    expect(() => parseCron("61 * * * *")).toThrow();
    expect(() => parseCron("*/0 * * * *")).toThrow();
    expect(() => parseCron("5-2 * * * *")).toThrow();
  });

  it("computes next run in a timezone", () => {
    // 09:00 Asia/Shanghai == 01:00 UTC.
    const spec = parseCron("0 9 * * *");
    const next = nextCronRun(
      spec,
      new Date("2026-12-19T00:30:00Z"),
      "Asia/Shanghai",
    );
    expect(next.toISOString()).toBe("2026-12-19T01:00:00.000Z");
    const after = nextCronRun(spec, next, "Asia/Shanghai");
    expect(after.toISOString()).toBe("2026-12-20T01:00:00.000Z");
  });

  it("dom/dow both restricted means either matches", () => {
    // 1st of month OR Monday, at 00:00 UTC. 2026-12-19 is a Saturday;
    // next Monday is 2026-12-21, before Jan 1.
    const spec = parseCron("0 0 1 * mon");
    const next = nextCronRun(spec, new Date("2026-12-19T12:00:00Z"), "UTC");
    expect(next.toISOString()).toBe("2026-12-21T00:00:00.000Z");
  });
});

describe("schedule preview", () => {
  it("projects the next three cron runs in the task timezone", () => {
    const runs = previewSchedule({
      cron: "0 9 * * mon-fri",
      timeZone: "Asia/Shanghai",
      from: "2026-12-18T02:00:00Z", // Friday 10:00 in Shanghai
      count: 3,
    });
    expect(runs).toEqual([
      "2026-12-21T01:00:00.000Z",
      "2026-12-22T01:00:00.000Z",
      "2026-12-23T01:00:00.000Z",
    ]);
  });

  it("projects interval runs and rejects invalid schedules", () => {
    const runs = previewSchedule({
      intervalMinutes: 45,
      from: "2026-12-18T00:00:00Z",
      count: 3,
    });
    expect(runs).toEqual([
      "2026-12-18T00:45:00.000Z",
      "2026-12-18T01:30:00.000Z",
      "2026-12-18T02:15:00.000Z",
    ]);
    expect(() => previewSchedule({})).toThrow();
    expect(() => previewSchedule({ cron: "61 * * * *" })).toThrow();
    expect(() =>
      previewSchedule({ cron: "* * * * *", timeZone: "Nowhere/Nope" }),
    ).toThrow();
  });
});

describe("store + scheduler", () => {
  let dir: string;
  let store: ScheduledStore;
  beforeEach(() => {
    dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-sched-"));
    store = new ScheduledStore(dir);
  });
  afterEach(() => fs.rmSync(dir, { recursive: true, force: true }));

  it("persists tasks with 600 permissions and computes next run", () => {
    const task = store.upsert({
      name: "daily",
      prompt: "hi",
      workspace: "/tmp",
      cron: "0 9 * * *",
      timeZone: "UTC",
    });
    expect(task.permissionMode).toBe("auto");
    expect(task.nextRunAt).toBeTruthy();
    const mode = fs.statSync(path.join(dir, "tasks.json")).mode & 0o777;
    if (process.platform !== "win32") expect(mode).toBe(0o600);
    expect(new ScheduledStore(dir).list()).toHaveLength(1);
  });

  it("validates exactly one trigger", () => {
    expect(() =>
      store.upsert({ name: "x", prompt: "p", workspace: "/tmp" }),
    ).toThrow();
    expect(() =>
      store.upsert({
        name: "x",
        prompt: "p",
        workspace: "/tmp",
        cron: "* * * * *",
        intervalMinutes: 5,
      }),
    ).toThrow();
  });

  it("saving the same new task twice updates it instead of duplicating", () => {
    const input = {
      name: "daily",
      prompt: "hi",
      workspace: "/tmp",
      cron: "0 9 * * *",
      timeZone: "UTC",
    };
    const first = store.upsert(input);
    const second = store.upsert(input);
    expect(second.id).toBe(first.id);
    expect(store.list()).toHaveLength(1);
  });

  it("lock prevents a second leader and stale lock can be taken over", () => {
    const a = new SchedulerLock(dir);
    const b = new SchedulerLock(dir);
    expect(a.tryAcquire("a")).toBe(true);
    expect(b.tryAcquire("b")).toBe(false);
    a.release();
    expect(b.tryAcquire("b")).toBe(true);
    b.release();
    // Dead pid lock is stale.
    fs.writeFileSync(
      path.join(dir, "scheduler.lock"),
      JSON.stringify({ pid: 99999999, owner: "dead", at: Date.now() }),
    );
    expect(new SchedulerLock(dir).tryAcquire("c")).toBe(true);
    expect(
      fs.readdirSync(dir).filter((name) => name.startsWith("scheduler.lock.")),
    ).toEqual([]);
  });

  it("missed policy skip records and reschedules; run-once executes once", async () => {
    const past = new Date(Date.now() - 3600_000).toISOString();
    const skip = store.upsert({
      name: "skip",
      prompt: "p",
      workspace: "/tmp",
      intervalMinutes: 60,
      missedPolicy: "skip",
    });
    store.patch(skip.id, { nextRunAt: past });
    const once = store.upsert({
      name: "once",
      prompt: "p",
      workspace: "/tmp",
      intervalMinutes: 60,
      missedPolicy: "run-once",
    });
    store.patch(once.id, { nextRunAt: past });

    const executed: string[] = [];
    const scheduler = new Scheduler({
      store,
      lock: new SchedulerLock(dir),
      owner: "test",
      execute: async (task) => {
        executed.push(task.name);
        return { exitCode: 0 };
      },
    });
    expect(scheduler.start()).toBe(true);
    await new Promise((r) => setTimeout(r, 50));
    scheduler.stop();

    expect(executed).toEqual(["once"]);
    const history = store.history(10);
    expect(
      history.some(
        (h) => h.taskName === "skip" && h.status === "skipped-missed",
      ),
    ).toBe(true);
    expect(
      history.some(
        (h) =>
          h.taskName === "once" &&
          h.status === "succeeded" &&
          h.trigger === "missed-catchup",
      ),
    ).toBe(true);
    for (const t of store.list()) {
      expect(new Date(t.nextRunAt!).getTime()).toBeGreaterThan(Date.now());
    }
  });

  it("due task fires on tick and advances nextRunAt before execution", async () => {
    const task = store.upsert({
      name: "due",
      prompt: "p",
      workspace: "/tmp",
      intervalMinutes: 30,
    });
    store.patch(task.id, {
      nextRunAt: new Date(Date.now() - 1000).toISOString(),
    });
    let nextDuringRun: string | undefined;
    const scheduler = new Scheduler({
      store,
      lock: new SchedulerLock(dir),
      owner: "test",
      execute: async () => {
        nextDuringRun = store.list()[0].nextRunAt;
        return { exitCode: 0, outputTail: "done" };
      },
    });
    scheduler.start();
    await new Promise((r) => setTimeout(r, 50));
    scheduler.stop();
    expect(new Date(nextDuringRun!).getTime()).toBeGreaterThan(Date.now());
    expect(store.history(5)[0].status).toBe("succeeded");
  });
});
