import {
  computeNextRun,
  RunRecord,
  ScheduledStore,
  ScheduledTask,
  SchedulerLock,
} from "./store.js";

export type TaskExecutor = (
  task: ScheduledTask,
  trigger: RunRecord["trigger"],
) => Promise<{ exitCode: number; sessionId?: string; outputTail?: string }>;

export interface SchedulerOptions {
  store?: ScheduledStore;
  lock?: SchedulerLock;
  owner: string;
  execute: TaskExecutor;
  onRunFinished?: (record: RunRecord) => void;
  tickMs?: number;
  now?: () => Date;
}

/**
 * Local scheduler. It only fires while a host process is alive:
 * the VS Code extension host, an open CLI TUI, or `tnt schedule daemon`.
 * There is no cloud component; when nothing is running, tasks do not
 * fire, and the missed-run policy decides what happens on next start:
 * "skip" records a skipped-missed entry and moves on, "run-once"
 * executes a single catch-up run no matter how many slots were missed.
 */
export class Scheduler {
  private timer: ReturnType<typeof setInterval> | undefined;
  private running = new Set<string>();
  private store: ScheduledStore;
  private lock: SchedulerLock;
  private now: () => Date;

  constructor(private opts: SchedulerOptions) {
    this.store = opts.store ?? new ScheduledStore();
    this.lock = opts.lock ?? new SchedulerLock();
    this.now = opts.now ?? (() => new Date());
  }

  get isLeader() {
    return this.lock.isHeld;
  }

  start(): boolean {
    if (!this.lock.tryAcquire(this.opts.owner)) return false;
    this.recoverMissed();
    const tickMs = this.opts.tickMs ?? 20_000;
    this.timer = setInterval(() => {
      this.lock.heartbeat(this.opts.owner);
      void this.tick();
    }, tickMs);
    (this.timer as any).unref?.();
    void this.tick();
    return true;
  }

  stop() {
    if (this.timer) clearInterval(this.timer);
    this.timer = undefined;
    this.lock.release();
  }

  /** On startup, apply each enabled task's missed-run policy once. */
  recoverMissed() {
    const now = this.now();
    for (const task of this.store.list()) {
      if (!task.enabled || !task.nextRunAt) continue;
      const due = new Date(task.nextRunAt);
      if (due.getTime() > now.getTime()) continue;
      // The scheduled slot passed while no host was running. A slot due
      // within the last tick window is handled by tick(), not as missed.
      if (now.getTime() - due.getTime() < 90_000) continue;
      if (task.missedPolicy === "run-once") {
        void this.runTask(task, "missed-catchup");
      } else {
        const record: RunRecord = {
          taskId: task.id,
          taskName: task.name,
          startedAt: now.toISOString(),
          finishedAt: now.toISOString(),
          status: "skipped-missed",
          trigger: "schedule",
          error: `missed slot ${task.nextRunAt} while no host was running; policy=skip`,
        };
        this.store.appendHistory(record);
        this.opts.onRunFinished?.(record);
        this.store.patch(task.id, {
          nextRunAt: computeNextRun(task, now).toISOString(),
        });
      }
    }
  }

  async tick() {
    if (!this.lock.isHeld) return;
    const now = this.now();
    for (const task of this.store.list()) {
      if (!task.enabled || this.running.has(task.id)) continue;
      if (!task.nextRunAt) {
        this.store.patch(task.id, {
          nextRunAt: computeNextRun(task, now).toISOString(),
        });
        continue;
      }
      if (new Date(task.nextRunAt).getTime() <= now.getTime()) {
        void this.runTask(task, "schedule");
      }
    }
  }

  async runTask(
    task: ScheduledTask,
    trigger: RunRecord["trigger"],
  ): Promise<RunRecord> {
    if (this.running.has(task.id)) {
      throw new Error(`task ${task.name} is already running`);
    }
    this.running.add(task.id);
    const startedAt = this.now();
    const record: RunRecord = {
      taskId: task.id,
      taskName: task.name,
      startedAt: startedAt.toISOString(),
      status: "running",
      trigger,
    };
    this.store.appendHistory(record);
    // Advance nextRunAt before executing so a crash mid-run cannot
    // re-fire the same slot on restart.
    this.store.patch(task.id, {
      lastRunAt: startedAt.toISOString(),
      nextRunAt: task.enabled
        ? computeNextRun(task, startedAt).toISOString()
        : task.nextRunAt,
    });
    try {
      const result = await this.opts.execute(task, trigger);
      record.exitCode = result.exitCode;
      record.sessionId = result.sessionId;
      record.outputTail = result.outputTail?.slice(-2000);
      record.status = result.exitCode === 0 ? "succeeded" : "failed";
      if (result.exitCode !== 0) record.error = `exit code ${result.exitCode}`;
    } catch (e: any) {
      record.status = "failed";
      record.error = e?.message ?? String(e);
    } finally {
      record.finishedAt = this.now().toISOString();
      this.running.delete(task.id);
      this.store.appendHistory(record);
      this.opts.onRunFinished?.(record);
    }
    return record;
  }
}
