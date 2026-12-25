import { randomUUID } from "crypto";
import fs from "fs";
import path from "path";

import { writeFileAtomically } from "../util/atomicWrite.js";
import {
  budgetExhaustionReason,
  computeNextRunAt,
  DEFAULT_HEARTBEAT_INTERVAL_MINUTES,
  isGoalDue,
  MAX_CONSECUTIVE_FAILURES,
  MAX_CONSECUTIVE_NO_PROGRESS,
} from "./schedule.js";
import {
  AutonomousGoalError,
  type AddAutonomousGoalInput,
  type AutonomousGoal,
  type AutonomousGoalBudget,
  type AutonomousReport,
  type RecordReportInput,
  type RedirectAutonomousGoalInput,
} from "./types.js";

export const MAX_STORED_REPORTS = 200;

export interface AutonomousGoalStoreOptions {
  /** Directory holding goals.json and reports/ (one per workspace-independent store). */
  dir: string;
  /** Injectable clock in milliseconds, for deterministic tests. */
  now?: () => number;
  /** Base heartbeat interval in minutes. */
  intervalMinutes?: number;
}

function clampNumber(value: number | undefined): number | undefined {
  if (value === undefined) {
    return undefined;
  }
  if (!Number.isFinite(value) || value < 0) {
    throw new AutonomousGoalError(
      "invalid",
      "budget values must be non-negative numbers",
    );
  }
  return value;
}

function normalizeBudget(
  budget: AutonomousGoalBudget = {},
): AutonomousGoalBudget {
  return {
    ...(clampNumber(budget.maxTokens) !== undefined
      ? { maxTokens: budget.maxTokens }
      : {}),
    ...(clampNumber(budget.maxCostUsd) !== undefined
      ? { maxCostUsd: budget.maxCostUsd }
      : {}),
    ...(clampNumber(budget.maxWallMinutes) !== undefined
      ? { maxWallMinutes: budget.maxWallMinutes }
      : {}),
    ...(budget.maxRuns !== undefined
      ? { maxRuns: Math.floor(clampNumber(budget.maxRuns) ?? 0) }
      : {}),
  };
}

function safeId(id: string): string {
  if (!/^[A-Za-z0-9._-]+$/.test(id)) {
    throw new AutonomousGoalError("invalid", "invalid goal id");
  }
  return id;
}

function emptySpent(): AutonomousGoal["spent"] {
  return { tokens: 0, costUsd: 0, runs: 0 };
}

/**
 * File-backed autonomous goal queue. Writes are atomic and 0600; reports
 * roll over after MAX_STORED_REPORTS lines so repeated heartbeats cannot
 * grow a goal's log without bound.
 */
export class AutonomousGoalStore {
  private readonly dir: string;
  private readonly now: () => number;
  private readonly intervalMinutes: number;

  constructor(options: AutonomousGoalStoreOptions) {
    if (!options.dir) {
      throw new AutonomousGoalError("invalid", "store directory is required");
    }
    this.dir = options.dir;
    this.now = options.now ?? Date.now;
    this.intervalMinutes =
      options.intervalMinutes ?? DEFAULT_HEARTBEAT_INTERVAL_MINUTES;
  }

  private get goalsPath(): string {
    return path.join(this.dir, "goals.json");
  }

  private reportPath(goalId: string): string {
    return path.join(this.dir, "reports", `${safeId(goalId)}.jsonl`);
  }

  private ensureDir(dir: string): void {
    fs.mkdirSync(dir, { recursive: true, mode: 0o700 });
  }

  private writePrivate(filePath: string, contents: string): void {
    this.ensureDir(path.dirname(filePath));
    writeFileAtomically(filePath, contents);
    try {
      fs.chmodSync(filePath, 0o600);
    } catch {
      // Best effort: filesystems without POSIX modes keep the default.
    }
  }

  private loadGoals(): AutonomousGoal[] {
    let raw: string;
    try {
      raw = fs.readFileSync(this.goalsPath, "utf8");
    } catch {
      return [];
    }
    let parsed: unknown;
    try {
      parsed = JSON.parse(raw);
    } catch {
      return [];
    }
    if (!Array.isArray(parsed)) {
      return [];
    }
    return parsed.filter(
      (item): item is AutonomousGoal =>
        typeof item === "object" &&
        item !== null &&
        typeof item.id === "string",
    );
  }

  private saveGoals(goals: AutonomousGoal[]): void {
    this.writePrivate(this.goalsPath, `${JSON.stringify(goals, null, 2)}\n`);
  }

  private requireGoal(goals: AutonomousGoal[], id: string): AutonomousGoal {
    const goal = goals.find((candidate) => candidate.id === id);
    if (!goal) {
      throw new AutonomousGoalError(
        "notFound",
        `unknown autonomous goal: ${id}`,
      );
    }
    return goal;
  }

  private activeInWorkspace(
    goals: AutonomousGoal[],
    workspace: string,
    exceptId?: string,
  ): AutonomousGoal | undefined {
    return goals.find(
      (goal) =>
        goal.id !== exceptId &&
        goal.workspace === workspace &&
        goal.status === "active",
    );
  }

  private isWithinDirection(
    goals: AutonomousGoal[],
    parentId: string | undefined,
  ): boolean {
    if (!parentId) {
      return false;
    }
    const parent = goals.find((goal) => goal.id === parentId);
    return (
      parent !== undefined &&
      parent.source === "user" &&
      parent.status === "active"
    );
  }

  private touch(goal: AutonomousGoal, nowIso: string): void {
    goal.updatedAt = nowIso;
  }

  listGoals(): AutonomousGoal[] {
    return this.loadGoals()
      .slice()
      .sort(
        (a, b) =>
          b.priority - a.priority || a.createdAt.localeCompare(b.createdAt),
      );
  }

  getGoal(id: string): AutonomousGoal | null {
    return this.loadGoals().find((goal) => goal.id === id) ?? null;
  }

  pendingConfirmations(): AutonomousGoal[] {
    return this.listGoals().filter(
      (goal) => goal.status === "queued" && goal.requiresConfirmation,
    );
  }

  addGoal(input: AddAutonomousGoalInput): AutonomousGoal {
    const title = input.title?.trim();
    const detail = input.detail?.trim();
    const workspace = input.workspace?.trim();
    if (!title || !detail || !workspace) {
      throw new AutonomousGoalError(
        "invalid",
        "title, detail and workspace are required",
      );
    }
    const goals = this.loadGoals();
    const nowMs = this.now();
    const nowIso = new Date(nowMs).toISOString();
    const source = input.source ?? "user";
    const parent = input.parentId
      ? goals.find((goal) => goal.id === input.parentId)
      : undefined;
    if (input.parentId && !parent) {
      throw new AutonomousGoalError("invalid", "parent goal not found");
    }
    const withinDirection =
      source === "agent-proposed" &&
      this.isWithinDirection(goals, input.parentId);
    const requiresConfirmation =
      source === "agent-proposed" && !withinDirection;
    const wantsActive =
      source === "user"
        ? (input.status ?? "active") === "active"
        : withinDirection;
    const workspaceBusy =
      this.activeInWorkspace(goals, workspace) !== undefined;
    const goal: AutonomousGoal = {
      id: randomUUID(),
      title,
      detail,
      source,
      status: wantsActive && !workspaceBusy ? "active" : "queued",
      priority: Number.isFinite(input.priority) ? (input.priority ?? 0) : 0,
      workspace,
      budget: normalizeBudget(input.budget),
      spent: emptySpent(),
      blockers: [],
      ...(parent ? { parentId: parent.id } : {}),
      requiresConfirmation,
      consecutiveFailures: 0,
      consecutiveNoProgress: 0,
      createdAt: nowIso,
      updatedAt: nowIso,
    };
    goals.push(goal);
    this.saveGoals(goals);
    return goal;
  }

  /** Approve a queued proposal, or promote an already-approved queued goal. */
  approveGoal(id: string): AutonomousGoal {
    const goals = this.loadGoals();
    const goal = this.requireGoal(goals, id);
    if (goal.status !== "queued") {
      throw new AutonomousGoalError(
        "cannotStart",
        `goal is ${goal.status}, not queued`,
      );
    }
    const busy = this.activeInWorkspace(goals, goal.workspace, goal.id);
    if (busy) {
      throw new AutonomousGoalError(
        "workspaceBusy",
        `workspace already has active goal ${busy.id}`,
      );
    }
    goal.status = "active";
    goal.requiresConfirmation = false;
    goal.blockers = [];
    this.touch(goal, new Date(this.now()).toISOString());
    this.saveGoals(goals);
    return goal;
  }

  /** Promote queued goals that do not need confirmation when their workspace frees up. */
  promoteQueued(nowMs: number = this.now()): AutonomousGoal[] {
    const goals = this.loadGoals();
    const promoted: AutonomousGoal[] = [];
    const sorted = goals
      .filter((goal) => goal.status === "queued" && !goal.requiresConfirmation)
      .sort(
        (a, b) =>
          b.priority - a.priority || a.createdAt.localeCompare(b.createdAt),
      );
    const nowIso = new Date(nowMs).toISOString();
    for (const goal of sorted) {
      if (this.activeInWorkspace(goals, goal.workspace, goal.id)) {
        continue;
      }
      goal.status = "active";
      goal.blockers = [];
      this.touch(goal, nowIso);
      promoted.push(goal);
    }
    if (promoted.length > 0) {
      this.saveGoals(goals);
    }
    return promoted;
  }

  pauseGoal(id: string): AutonomousGoal {
    const goals = this.loadGoals();
    const goal = this.requireGoal(goals, id);
    if (goal.status === "done" || goal.status === "dropped") {
      throw new AutonomousGoalError(
        "cannotStart",
        `goal is ${goal.status}, cannot pause`,
      );
    }
    goal.status = "paused";
    this.touch(goal, new Date(this.now()).toISOString());
    this.saveGoals(goals);
    return goal;
  }

  resumeGoal(id: string): AutonomousGoal {
    const goals = this.loadGoals();
    const goal = this.requireGoal(goals, id);
    if (goal.status !== "paused" && goal.status !== "blocked") {
      throw new AutonomousGoalError(
        "cannotStart",
        `goal is ${goal.status}, cannot resume`,
      );
    }
    const busy = this.activeInWorkspace(goals, goal.workspace, goal.id);
    goal.status = busy ? "queued" : "active";
    goal.blockers = [];
    goal.consecutiveNoProgress = 0;
    goal.nextRunAt = undefined;
    this.touch(goal, new Date(this.now()).toISOString());
    this.saveGoals(goals);
    return goal;
  }

  /** Emergency stop: pause every runnable goal immediately. */
  stopAll(): AutonomousGoal[] {
    const goals = this.loadGoals();
    const nowIso = new Date(this.now()).toISOString();
    const stopped: AutonomousGoal[] = [];
    for (const goal of goals) {
      if (goal.status === "active" || goal.status === "queued") {
        goal.status = "paused";
        this.touch(goal, nowIso);
        stopped.push(goal);
      }
    }
    if (stopped.length > 0) {
      this.saveGoals(goals);
    }
    return stopped;
  }

  redirectGoal(id: string, patch: RedirectAutonomousGoalInput): AutonomousGoal {
    const goals = this.loadGoals();
    const goal = this.requireGoal(goals, id);
    if (patch.title !== undefined) {
      const title = patch.title.trim();
      if (!title) {
        throw new AutonomousGoalError("invalid", "title cannot be empty");
      }
      goal.title = title;
    }
    if (patch.detail !== undefined) {
      const detail = patch.detail.trim();
      if (!detail) {
        throw new AutonomousGoalError("invalid", "detail cannot be empty");
      }
      goal.detail = detail;
    }
    if (patch.priority !== undefined && Number.isFinite(patch.priority)) {
      goal.priority = patch.priority;
    }
    if (patch.budget !== undefined) {
      goal.budget = normalizeBudget({ ...goal.budget, ...patch.budget });
    }
    if (patch.nextRunAt !== undefined) {
      if (Number.isNaN(Date.parse(patch.nextRunAt))) {
        throw new AutonomousGoalError(
          "invalid",
          "nextRunAt must be an ISO date",
        );
      }
      goal.nextRunAt = new Date(patch.nextRunAt).toISOString();
    }
    this.touch(goal, new Date(this.now()).toISOString());
    this.saveGoals(goals);
    return goal;
  }

  /** Mark an active goal's heartbeat as started; enforces due time and budget. */
  claimRun(id: string, options: { force?: boolean } = {}): AutonomousGoal {
    const goals = this.loadGoals();
    const goal = this.requireGoal(goals, id);
    if (goal.status !== "active") {
      throw new AutonomousGoalError(
        "cannotStart",
        `goal is ${goal.status}, not active`,
      );
    }
    if (goal.runningSince) {
      throw new AutonomousGoalError("cannotStart", "goal is already running");
    }
    if (goal.blockers.length > 0) {
      throw new AutonomousGoalError(
        "cannotStart",
        "goal is waiting on blockers and needs user input",
      );
    }
    const nowMs = this.now();
    if (!options.force && !isGoalDue(goal, nowMs)) {
      throw new AutonomousGoalError("cannotStart", "goal is not due yet");
    }
    const exhausted = budgetExhaustionReason(goal, nowMs);
    if (exhausted) {
      throw new AutonomousGoalError("budgetExhausted", exhausted);
    }
    const nowIso = new Date(nowMs).toISOString();
    goal.runningSince = nowIso;
    goal.spent.runs += 1;
    goal.spent.startedAt ??= nowIso;
    this.touch(goal, nowIso);
    this.saveGoals(goals);
    return goal;
  }

  recordReport(id: string, input: RecordReportInput): AutonomousGoal {
    const goals = this.loadGoals();
    const goal = this.requireGoal(goals, id);
    if (goal.status === "done" || goal.status === "dropped") {
      throw new AutonomousGoalError(
        "cannotStart",
        `goal is ${goal.status}, cannot record a report`,
      );
    }
    const nowMs = this.now();
    const nowIso = new Date(nowMs).toISOString();
    // A goal paused by the user or by an emergency stop must stay paused even
    // when a run that was already in flight reports afterwards: the report is
    // history, not permission to schedule again.
    const pausedBeforeReport = goal.status === "paused";
    const tokens = Math.max(0, Math.floor(input.tokens ?? 0));
    const costUsd = Math.max(0, input.costUsd ?? 0);
    goal.spent.tokens += tokens;
    goal.spent.costUsd += costUsd;
    goal.runningSince = undefined;
    goal.lastReportAt = nowIso;
    const blockers = (input.blockers ?? [])
      .map((item) => item.trim())
      .filter(Boolean);
    goal.blockers = blockers;

    if (input.failed) {
      goal.consecutiveFailures += 1;
    } else {
      goal.consecutiveFailures = 0;
    }
    if (input.progress) {
      goal.consecutiveNoProgress = 0;
    } else {
      goal.consecutiveNoProgress += 1;
    }

    const pausedReason = this.settleStatus(goal, nowMs, input.failed === true);
    if (pausedBeforeReport && goal.status === "active") {
      goal.status = "paused";
      goal.nextRunAt = undefined;
    }
    const report: AutonomousReport = {
      goalId: goal.id,
      at: nowIso,
      summary: input.summary.trim() || "no summary",
      evidence: (input.evidence ?? [])
        .map((item) => item.trim())
        .filter(Boolean),
      progress: input.progress,
      ...(input.tokens !== undefined || input.costUsd !== undefined
        ? { spent: { tokens, costUsd } }
        : {}),
      ...(input.nextStep ? { nextStep: input.nextStep } : {}),
      ...(blockers.length > 0
        ? { blockers: pausedReason ? [...blockers, pausedReason] : blockers }
        : pausedReason
          ? { blockers: [pausedReason] }
          : {}),
    };
    this.appendReport(goal.id, report);
    this.touch(goal, nowIso);
    this.saveGoals(goals);
    return goal;
  }

  private settleStatus(
    goal: AutonomousGoal,
    nowMs: number,
    failed: boolean,
  ): string | undefined {
    if (goal.blockers.length > 0) {
      goal.status = "blocked";
      goal.nextRunAt = undefined;
      return undefined;
    }
    if (goal.consecutiveFailures >= MAX_CONSECUTIVE_FAILURES) {
      goal.status = "paused";
      goal.nextRunAt = undefined;
      const reason = `paused after ${MAX_CONSECUTIVE_FAILURES} consecutive failures`;
      goal.blockers = [reason];
      return reason;
    }
    if (goal.consecutiveNoProgress >= MAX_CONSECUTIVE_NO_PROGRESS) {
      goal.status = "paused";
      goal.nextRunAt = undefined;
      const reason = `paused after ${MAX_CONSECUTIVE_NO_PROGRESS} runs without verified progress`;
      goal.blockers = [reason];
      return reason;
    }
    const exhausted = budgetExhaustionReason(goal, nowMs);
    if (exhausted) {
      goal.status = "paused";
      goal.nextRunAt = undefined;
      goal.blockers = [exhausted];
      return exhausted;
    }
    goal.status = "active";
    goal.blockers = [];
    goal.nextRunAt = computeNextRunAt({
      nowMs,
      intervalMinutes: this.intervalMinutes,
      consecutiveFailures: failed ? goal.consecutiveFailures : 0,
      rateLimited: false,
    });
    return undefined;
  }

  recordFailure(
    id: string,
    options: { error: string; rateLimited?: boolean },
  ): AutonomousGoal {
    const goals = this.loadGoals();
    const goal = this.requireGoal(goals, id);
    const nowMs = this.now();
    const nowIso = new Date(nowMs).toISOString();
    goal.runningSince = undefined;
    goal.consecutiveFailures += 1;
    goal.lastReportAt = nowIso;
    if (goal.consecutiveFailures >= MAX_CONSECUTIVE_FAILURES) {
      goal.status = "paused";
      goal.nextRunAt = undefined;
      const reason = `paused after ${MAX_CONSECUTIVE_FAILURES} consecutive failures`;
      goal.blockers = [reason];
    } else {
      goal.nextRunAt = computeNextRunAt({
        nowMs,
        intervalMinutes: this.intervalMinutes,
        consecutiveFailures: goal.consecutiveFailures,
        rateLimited: options.rateLimited,
      });
    }
    this.appendReport(goal.id, {
      goalId: goal.id,
      at: nowIso,
      summary: options.error.trim() || "heartbeat failed",
      evidence: [],
      progress: false,
      ...(goal.status === "paused" ? { blockers: [...goal.blockers] } : {}),
    });
    this.touch(goal, nowIso);
    this.saveGoals(goals);
    return goal;
  }

  /** Goals ready to wake at `nowMs` (validated, running and not blocked). */
  dueGoals(nowMs: number = this.now()): AutonomousGoal[] {
    return this.listGoals().filter((goal) => isGoalDue(goal, nowMs));
  }

  /**
   * Startup recovery: clear in-flight markers left by a killed process and
   * note the interruption in the goal's report log exactly once.
   */
  recoverInterrupted(nowMs: number = this.now()): AutonomousGoal[] {
    const goals = this.loadGoals();
    const nowIso = new Date(nowMs).toISOString();
    const recovered: AutonomousGoal[] = [];
    for (const goal of goals) {
      if (!goal.runningSince) {
        continue;
      }
      goal.runningSince = undefined;
      goal.lastReportAt = nowIso;
      this.touch(goal, nowIso);
      this.appendReport(goal.id, {
        goalId: goal.id,
        at: nowIso,
        summary: "previous run was interrupted; recovered after restart",
        evidence: [],
        progress: false,
        interrupted: true,
      });
      recovered.push(goal);
    }
    if (recovered.length > 0) {
      this.saveGoals(goals);
    }
    return recovered;
  }

  listReports(
    id: string,
    limit: number = MAX_STORED_REPORTS,
  ): AutonomousReport[] {
    let raw: string;
    try {
      raw = fs.readFileSync(this.reportPath(id), "utf8");
    } catch {
      return [];
    }
    const reports: AutonomousReport[] = [];
    for (const line of raw.split("\n")) {
      if (!line.trim()) {
        continue;
      }
      try {
        reports.push(JSON.parse(line) as AutonomousReport);
      } catch {
        // A torn final line from a crash is skipped, earlier reports survive.
      }
    }
    return limit > 0 ? reports.slice(-limit) : reports;
  }

  private appendReport(goalId: string, report: AutonomousReport): void {
    const existing = this.listReports(goalId, 0);
    existing.push(report);
    const kept = existing.slice(-MAX_STORED_REPORTS);
    this.writePrivate(
      this.reportPath(goalId),
      `${kept.map((entry) => JSON.stringify(entry)).join("\n")}\n`,
    );
  }

  /** Remove a goal record and its report log. */
  dropGoal(id: string): void {
    const goals = this.loadGoals();
    const index = goals.findIndex((goal) => goal.id === id);
    if (index < 0) {
      throw new AutonomousGoalError(
        "notFound",
        `unknown autonomous goal: ${id}`,
      );
    }
    goals.splice(index, 1);
    this.saveGoals(goals);
    try {
      fs.rmSync(this.reportPath(id), { force: true });
    } catch {
      // Best effort cleanup; the record is already gone.
    }
  }
}
