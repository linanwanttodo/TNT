import * as fs from "fs";
import * as os from "os";
import * as path from "path";

import { isPermissionMode, type PermissionMode } from "../permissions/types.js";
import { isValidTimeZone, nextCronRun, parseCron } from "./cron.js";

export type MissedPolicy = "skip" | "run-once";

export interface ScheduledTask {
  id: string;
  name: string;
  prompt: string;
  workspace: string;
  model?: string;
  kernelId?: string;
  permissionMode: PermissionMode;
  enabled: boolean;
  /** Exactly one of cron / intervalMinutes. */
  cron?: string;
  intervalMinutes?: number;
  timeZone: string;
  missedPolicy: MissedPolicy;
  createdAt: string;
  updatedAt: string;
  lastRunAt?: string;
  nextRunAt?: string;
}

export interface RunRecord {
  taskId: string;
  taskName: string;
  startedAt: string;
  finishedAt?: string;
  status: "running" | "succeeded" | "failed" | "skipped-missed";
  trigger: "schedule" | "manual" | "missed-catchup";
  exitCode?: number;
  sessionId?: string;
  error?: string;
  outputTail?: string;
}

export function scheduledDir(): string {
  return (
    process.env.TNT_SCHEDULED_DIR ??
    path.join(os.homedir(), ".tnt", "scheduled")
  );
}

function tasksFile(dir: string) {
  return path.join(dir, "tasks.json");
}
function historyFile(dir: string) {
  return path.join(dir, "history.jsonl");
}

function ensureDir(dir: string) {
  fs.mkdirSync(dir, { recursive: true, mode: 0o700 });
}

const LEGACY_PERMISSION_MODES: Record<string, PermissionMode> = {
  manual: "default",
  bypass: "bypassPermissions",
};

/** Accept the two legacy spellings written by older hosts. */
export function normalizePermissionMode(value: unknown): PermissionMode {
  if (typeof value === "string" && value in LEGACY_PERMISSION_MODES) {
    return LEGACY_PERMISSION_MODES[value];
  }
  return isPermissionMode(value) ? value : "auto";
}

function validateTrigger(input: {
  cron?: string;
  intervalMinutes?: number;
  timeZone?: string;
}): void {
  const hasCron = !!input.cron?.trim();
  const hasInterval = input.intervalMinutes !== undefined;
  if (hasCron === hasInterval) {
    throw new Error(
      "task needs exactly one of cron expression or intervalMinutes",
    );
  }
  if (hasCron) parseCron(input.cron!);
  if (
    hasInterval &&
    (!Number.isFinite(input.intervalMinutes) || input.intervalMinutes! < 1)
  ) {
    throw new Error("intervalMinutes must be >= 1");
  }
  if (input.timeZone && !isValidTimeZone(input.timeZone)) {
    throw new Error(`invalid time zone: ${input.timeZone}`);
  }
}

export function validateTaskInput(input: Partial<ScheduledTask>): void {
  if (!input.name?.trim()) throw new Error("task name is required");
  if (!input.prompt?.trim()) throw new Error("task prompt is required");
  if (!input.workspace?.trim()) throw new Error("task workspace is required");
  validateTrigger(input);
  if (
    input.permissionMode !== undefined &&
    !isPermissionMode(input.permissionMode) &&
    !(input.permissionMode in LEGACY_PERMISSION_MODES)
  ) {
    throw new Error(`invalid permission mode: ${input.permissionMode}`);
  }
}

export function computeNextRun(task: ScheduledTask, from: Date): Date {
  if (task.cron) return nextCronRun(parseCron(task.cron), from, task.timeZone);
  return new Date(from.getTime() + task.intervalMinutes! * 60_000);
}

export interface SchedulePreviewInput {
  cron?: string;
  intervalMinutes?: number;
  timeZone?: string;
  from?: Date | string;
  count?: number;
}

/**
 * Validate a trigger and project its next runs, using the same parser the
 * scheduler fires with. Shared by the editor form so its preview cannot
 * drift from what the host actually schedules.
 */
export function previewSchedule(input: SchedulePreviewInput): string[] {
  validateTrigger(input);
  const timeZone =
    input.timeZone ?? Intl.DateTimeFormat().resolvedOptions().timeZone;
  if (!isValidTimeZone(timeZone)) {
    throw new Error(`invalid time zone: ${timeZone}`);
  }
  const count = Math.min(Math.max(input.count ?? 3, 1), 10);
  const from =
    input.from instanceof Date
      ? input.from
      : new Date(input.from ?? Date.now());
  const runs: Date[] = [];
  if (input.cron?.trim()) {
    const spec = parseCron(input.cron);
    let cursor = from;
    for (let i = 0; i < count; i++) {
      cursor = nextCronRun(spec, cursor, timeZone);
      runs.push(cursor);
    }
  } else {
    let cursor = from;
    for (let i = 0; i < count; i++) {
      cursor = new Date(cursor.getTime() + input.intervalMinutes! * 60_000);
      runs.push(cursor);
    }
  }
  return runs.map((run) => run.toISOString());
}

export class ScheduledStore {
  constructor(private dir: string = scheduledDir()) {}

  list(): ScheduledTask[] {
    try {
      const raw = fs.readFileSync(tasksFile(this.dir), "utf8");
      const parsed = JSON.parse(raw);
      return Array.isArray(parsed)
        ? parsed.map((task) => ({
            ...task,
            permissionMode: normalizePermissionMode(task.permissionMode),
          }))
        : [];
    } catch (e: any) {
      if (e?.code === "ENOENT") return [];
      throw new Error(
        `scheduled tasks file is corrupt, refusing to overwrite: ${e.message}`,
      );
    }
  }

  private writeAll(tasks: ScheduledTask[]) {
    ensureDir(this.dir);
    const file = tasksFile(this.dir);
    const tmp = `${file}.tmp-${process.pid}`;
    fs.writeFileSync(tmp, JSON.stringify(tasks, null, 2), { mode: 0o600 });
    fs.renameSync(tmp, file);
    try {
      fs.chmodSync(file, 0o600);
    } catch {
      /* windows */
    }
  }

  upsert(input: Partial<ScheduledTask> & { id?: string }): ScheduledTask {
    validateTaskInput(input);
    const tasks = this.list();
    const now = new Date();
    const existing = input.id
      ? tasks.find((t) => t.id === input.id)
      : // Saving the same new task twice (double-click, re-import) updates the
        // existing one instead of scheduling a duplicate timer for it.
        tasks.find(
          (t) =>
            t.name === input.name!.trim() &&
            t.prompt === input.prompt &&
            t.workspace === input.workspace &&
            (t.cron?.trim() || undefined) ===
              (input.cron?.trim() || undefined) &&
            t.intervalMinutes === input.intervalMinutes,
        );
    const task: ScheduledTask = {
      id:
        existing?.id ??
        input.id ??
        `task-${now.getTime().toString(36)}-${Math.random().toString(36).slice(2, 8)}`,
      name: input.name!.trim(),
      prompt: input.prompt!,
      workspace: input.workspace!,
      model: input.model || undefined,
      kernelId: input.kernelId || undefined,
      permissionMode: normalizePermissionMode(input.permissionMode),
      enabled: input.enabled ?? true,
      cron: input.cron?.trim() || undefined,
      intervalMinutes: input.intervalMinutes,
      timeZone:
        input.timeZone ?? Intl.DateTimeFormat().resolvedOptions().timeZone,
      missedPolicy: input.missedPolicy ?? "skip",
      createdAt: existing?.createdAt ?? now.toISOString(),
      updatedAt: now.toISOString(),
      lastRunAt: existing?.lastRunAt,
      nextRunAt: undefined,
    };
    task.nextRunAt = task.enabled
      ? computeNextRun(task, now).toISOString()
      : undefined;
    const next = existing
      ? tasks.map((t) => (t.id === task.id ? task : t))
      : [...tasks, task];
    this.writeAll(next);
    return task;
  }

  remove(id: string): boolean {
    const tasks = this.list();
    const next = tasks.filter((t) => t.id !== id);
    if (next.length === tasks.length) return false;
    this.writeAll(next);
    return true;
  }

  patch(id: string, patch: Partial<ScheduledTask>): ScheduledTask | undefined {
    const tasks = this.list();
    const task = tasks.find((t) => t.id === id);
    if (!task) return undefined;
    Object.assign(task, patch, { updatedAt: new Date().toISOString() });
    this.writeAll(tasks);
    return task;
  }

  appendHistory(record: RunRecord) {
    ensureDir(this.dir);
    fs.appendFileSync(historyFile(this.dir), JSON.stringify(record) + "\n", {
      mode: 0o600,
    });
  }

  history(limit = 100, taskId?: string): RunRecord[] {
    let raw: string;
    try {
      raw = fs.readFileSync(historyFile(this.dir), "utf8");
    } catch {
      return [];
    }
    const records: RunRecord[] = [];
    for (const line of raw.split("\n")) {
      if (!line.trim()) continue;
      try {
        records.push(JSON.parse(line));
      } catch {
        /* skip torn line */
      }
    }
    return records
      .filter((r) => !taskId || r.taskId === taskId)
      .slice(-limit)
      .reverse();
  }
}

/**
 * Single-instance lock so multiple VS Code windows / a CLI daemon do not
 * double-fire the same task. Stale locks (dead pid or >2min without
 * heartbeat refresh) may be taken over.
 */
export class SchedulerLock {
  private lockFile: string;
  private held = false;
  constructor(dir: string = scheduledDir()) {
    this.lockFile = path.join(dir, "scheduler.lock");
    ensureDir(dir);
  }

  tryAcquire(owner: string): boolean {
    const payload = JSON.stringify({ pid: process.pid, owner, at: Date.now() });
    for (let attempt = 0; attempt < 4; attempt++) {
      try {
        fs.writeFileSync(this.lockFile, payload, { flag: "wx", mode: 0o600 });
        this.held = true;
        return true;
      } catch (e: any) {
        if (e?.code !== "EEXIST") throw e;
      }
      // Inspect existing lock for staleness.
      let existingRaw: string | undefined;
      let existing: { pid?: number; at?: number } | undefined;
      try {
        existingRaw = fs.readFileSync(this.lockFile, "utf8");
      } catch {
        existingRaw = undefined;
      }
      if (existingRaw !== undefined) {
        try {
          existing = JSON.parse(existingRaw) as { pid?: number; at?: number };
        } catch {
          existing = undefined;
        }
      }
      const alive = (() => {
        if (typeof existing?.pid !== "number") return false;
        try {
          process.kill(existing.pid, 0);
          return true;
        } catch {
          return false;
        }
      })();
      const stale =
        !existing ||
        !alive ||
        typeof existing.at !== "number" ||
        Date.now() - existing.at > 120_000;
      if (!stale) return false;
      // Move the stale lock aside atomically, then confirm it is the stale
      // lock that was inspected: if another process replaced it in between,
      // put the fresh lock back instead of deleting it.
      const aside = `${this.lockFile}.stale-${process.pid}-${Math.random().toString(36).slice(2, 8)}`;
      try {
        fs.renameSync(this.lockFile, aside);
      } catch {
        continue;
      }
      let movedRaw: string | undefined;
      try {
        movedRaw = fs.readFileSync(aside, "utf8");
      } catch {
        movedRaw = undefined;
      }
      try {
        fs.unlinkSync(aside);
      } catch {
        /* already gone */
      }
      if (movedRaw !== existingRaw) {
        try {
          fs.writeFileSync(this.lockFile, movedRaw ?? "", {
            flag: "wx",
            mode: 0o600,
          });
        } catch {
          /* another process took the lock meanwhile */
        }
        return false;
      }
    }
    return false;
  }

  heartbeat(owner: string) {
    if (!this.held) return;
    try {
      fs.writeFileSync(
        this.lockFile,
        JSON.stringify({ pid: process.pid, owner, at: Date.now() }),
        { mode: 0o600 },
      );
    } catch {
      /* best effort */
    }
  }

  release() {
    if (!this.held) return;
    this.held = false;
    try {
      const existing = JSON.parse(fs.readFileSync(this.lockFile, "utf8"));
      if (existing.pid === process.pid) fs.unlinkSync(this.lockFile);
    } catch {
      /* already gone */
    }
  }

  get isHeld() {
    return this.held;
  }
}
