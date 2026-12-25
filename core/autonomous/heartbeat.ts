import {
  formatLocalTimestamp,
  resolveLocalTimeZone,
} from "../util/timeContext.js";
import { remainingBudgetSummary } from "./schedule.js";
import type { AutonomousGoalStore } from "./store.js";
import {
  AutonomousGoalError,
  type AutonomousGoal,
  type AutonomousGoalStatus,
  type AutonomousReport,
  type RecordReportInput,
} from "./types.js";

/** Default cadence for checking whether any autonomous goal is due. */
export const DEFAULT_HEARTBEAT_RUNNER_INTERVAL_MS = 5 * 60_000;
export const MAX_WAKE_REPORTS = 5;

export interface AutonomousRunResult {
  summary: string;
  evidence?: string[];
  progress: boolean;
  tokens?: number;
  costUsd?: number;
  nextStep?: string;
  blockers?: string[];
  failed?: boolean;
}

export interface AutonomousHeartbeatContext {
  /** Snapshot of the goal at claim time; later changes do not affect it. */
  goal: AutonomousGoal;
  /** Run number for this attempt, counted after `claimRun`. */
  runNumber: number;
  /** Alias of `runNumber` for attempt-oriented callers. */
  attempt: number;
  /** Human-readable remaining budget from `remainingBudgetSummary`. */
  budgetSummary: string;
  /** Most recent reports before this run (up to five), oldest first. */
  recentReports: AutonomousReport[];
  /** Wake-up prompt including time, goal, budget, history and safety rules. */
  wakePrompt: string;
  nowMs: number;
  timeZone: string;
  signal: AbortSignal;
}

export interface AutonomousWakeContextInput {
  goal: AutonomousGoal;
  nowMs: number;
  runNumber?: number;
  recentReports?: AutonomousReport[];
  timeZone?: string;
  signal?: AbortSignal;
  /** Existing prompt text to append the wake context to, preserved verbatim. */
  existingPrompt?: string;
  maxRecentReports?: number;
}

export type AutonomousHeartbeatOutcomeKind =
  "reported" | "failed" | "aborted" | "skipped" | "error";

export interface AutonomousHeartbeatGoalOutcome {
  goalId: string;
  title: string;
  outcome: AutonomousHeartbeatOutcomeKind;
  reason?: string;
  error?: string;
  status?: AutonomousGoalStatus;
  nextRunAt?: string;
  reportRecorded: boolean;
  rateLimited?: boolean;
}

export interface AutonomousHeartbeatTickResult {
  nowMs: number;
  skipped?: "already-running" | "stopped";
  promotedGoalIds: string[];
  outcomes: AutonomousHeartbeatGoalOutcome[];
}

export interface AutonomousHeartbeatRunnerOptions {
  store: AutonomousGoalStore;
  runGoal: (
    context: AutonomousHeartbeatContext,
  ) => Promise<AutonomousRunResult>;
  now?: () => number;
  /** How often `start()` polls for due goals; defaults to five minutes. */
  intervalMs?: number;
  /** IANA time zone for the wake prompt; defaults to the system zone. */
  timeZone?: string;
  maxRecentReports?: number;
}

function resolveTimeZone(requested?: string): string {
  const zone = requested || resolveLocalTimeZone();
  try {
    new Intl.DateTimeFormat("en-US", { timeZone: zone });
    return zone;
  } catch {
    return "UTC";
  }
}

function selectRecentReports(
  reports: AutonomousReport[] | undefined,
  maxReports: number = MAX_WAKE_REPORTS,
): AutonomousReport[] {
  if (!reports || reports.length === 0) {
    return [];
  }
  const limit =
    Number.isFinite(maxReports) && maxReports >= 0
      ? Math.floor(maxReports)
      : MAX_WAKE_REPORTS;
  if (limit === 0) {
    return [];
  }
  return reports.slice(-limit);
}

function snapshotGoal(goal: AutonomousGoal): AutonomousGoal {
  return {
    ...goal,
    budget: { ...goal.budget },
    spent: { ...goal.spent },
    blockers: [...goal.blockers],
  };
}

function snapshotReport(report: AutonomousReport): AutonomousReport {
  return {
    ...report,
    evidence: [...report.evidence],
    ...(report.spent ? { spent: { ...report.spent } } : {}),
    ...(report.blockers ? { blockers: [...report.blockers] } : {}),
  };
}

function formatReportForPrompt(report: AutonomousReport): string {
  const lines = [
    `- [${report.at}] ${report.progress ? "progress" : "no progress"}: ${report.summary}`,
    `  Evidence: ${report.evidence.length > 0 ? report.evidence.join("; ") : "none"}`,
  ];
  if (report.nextStep) {
    lines.push(`  Next step: ${report.nextStep}`);
  }
  if (report.blockers && report.blockers.length > 0) {
    lines.push(`  Blockers: ${report.blockers.join("; ")}`);
  }
  if (report.interrupted) {
    lines.push("  Interrupted: yes");
  }
  return lines.join("\n");
}

/**
 * Pure wake-prompt builder. The returned reminder is appended after any
 * existing prompt without rewriting earlier text, so a cached prefix stays
 * intact.
 */
export function buildAutonomousWakePrompt(
  input: AutonomousWakeContextInput,
): string {
  const { goal } = input;
  const timeZone = resolveTimeZone(input.timeZone);
  const localTime = formatLocalTimestamp(new Date(input.nowMs), timeZone);
  const recentReports = selectRecentReports(
    input.recentReports,
    input.maxRecentReports,
  );
  const runNumber = input.runNumber ?? Math.max(1, goal.spent.runs);
  const budgetSummary = remainingBudgetSummary(goal, input.nowMs);

  const lines: string[] = [
    `Autonomous heartbeat wake-up for goal "${goal.title}" (run ${runNumber}).`,
    `Current local time: ${localTime} (${timeZone}).`,
    "",
    "Goal:",
    `- Title: ${goal.title}`,
    `- Detail: ${goal.detail}`,
    `- Workspace: ${goal.workspace}`,
    `- Status: ${goal.status}`,
    `- Priority: ${goal.priority}`,
    "",
    "Budget:",
    `- Spent: tokens ${goal.spent.tokens}, cost $${goal.spent.costUsd.toFixed(4)}, runs ${goal.spent.runs}`,
    `- Remaining: ${budgetSummary}`,
    "",
    `Recent reports (last ${recentReports.length} of up to ${MAX_WAKE_REPORTS}, oldest first):`,
  ];
  if (recentReports.length === 0) {
    lines.push("- No previous reports.");
  } else {
    for (const report of recentReports) {
      lines.push(formatReportForPrompt(report));
    }
  }
  lines.push(
    "",
    "Safety rules:",
    "- Verify evidence (commands, tests, commits) before claiming progress.",
    "- Do not bypass permissions or safety checks.",
    "- Decisions or actions requiring user input must stay blocked or queued.",
    "- Do not push to main unless the goal explicitly authorizes it.",
    "- Keep output bounded and concise for this goal only.",
  );
  const block = lines.join("\n");
  if (input.existingPrompt && input.existingPrompt.length > 0) {
    return `${input.existingPrompt}\n\n${block}`;
  }
  return block;
}

/** Pure builder for the full heartbeat invocation context. */
export function buildAutonomousWakeContext(
  input: AutonomousWakeContextInput,
): AutonomousHeartbeatContext {
  const goal = snapshotGoal(input.goal);
  const recentReports = selectRecentReports(
    input.recentReports,
    input.maxRecentReports,
  ).map(snapshotReport);
  const runNumber = input.runNumber ?? Math.max(1, goal.spent.runs);
  const timeZone = resolveTimeZone(input.timeZone);
  const budgetSummary = remainingBudgetSummary(goal, input.nowMs);
  const wakePrompt = buildAutonomousWakePrompt({
    ...input,
    goal,
    runNumber,
    recentReports,
    timeZone,
  });
  return {
    goal,
    runNumber,
    attempt: runNumber,
    budgetSummary,
    recentReports,
    wakePrompt,
    nowMs: input.nowMs,
    timeZone,
    signal: input.signal ?? new AbortController().signal,
  };
}

function errorMessage(error: unknown): string {
  if (error instanceof Error) {
    return error.message || error.name;
  }
  if (typeof error === "string") {
    return error;
  }
  return "unknown error";
}

/** Best-effort classification of provider rate-limit failures. */
export function isRateLimitedError(error: unknown): boolean {
  if (error && typeof error === "object") {
    const candidate = error as {
      rateLimited?: unknown;
      status?: unknown;
      statusCode?: unknown;
      code?: unknown;
    };
    if (candidate.rateLimited === true) {
      return true;
    }
    if (candidate.status === 429 || candidate.statusCode === 429) {
      return true;
    }
    if (candidate.code === 429 || candidate.code === "rate_limit_exceeded") {
      return true;
    }
  }
  const message =
    error instanceof Error
      ? error.message
      : typeof error === "string"
        ? error
        : "";
  return /\b429\b|rate.?limit/i.test(message);
}

/**
 * Host-agnostic local heartbeat runner. It polls the shared store for due
 * goals, hands each one an append-only wake context, and persists the result
 * as a structured report or failure backoff.
 */
export class AutonomousHeartbeatRunner {
  private readonly store: AutonomousGoalStore;
  private readonly runGoal: (
    context: AutonomousHeartbeatContext,
  ) => Promise<AutonomousRunResult>;
  private readonly now: () => number;
  private readonly intervalMs: number;
  private readonly timeZone?: string;
  private readonly maxRecentReports: number;
  private readonly controllers = new Map<string, AbortController>();
  private timer: ReturnType<typeof setInterval> | null = null;
  private tickInProgress = false;
  private stopped = false;
  private generation = 0;

  constructor(options: AutonomousHeartbeatRunnerOptions) {
    this.store = options.store;
    this.runGoal = options.runGoal;
    this.now = options.now ?? Date.now;
    this.intervalMs =
      typeof options.intervalMs === "number" &&
      Number.isFinite(options.intervalMs) &&
      options.intervalMs > 0
        ? options.intervalMs
        : DEFAULT_HEARTBEAT_RUNNER_INTERVAL_MS;
    this.timeZone = options.timeZone;
    this.maxRecentReports = options.maxRecentReports ?? MAX_WAKE_REPORTS;
  }

  /** Clear interrupted markers left by a previous process, noting them once. */
  recoverOnStartup(): AutonomousGoal[] {
    return this.store.recoverInterrupted(this.now());
  }

  /** Begin polling every `intervalMs`; the first tick fires one interval in. */
  start(): void {
    if (this.timer !== null) {
      return;
    }
    this.stopped = false;
    const generation = ++this.generation;
    this.timer = setInterval(() => {
      if (this.stopped || generation !== this.generation) {
        return;
      }
      void this.runOnce().catch(() => {
        // A failed tick is already recorded per goal; keep the loop alive.
      });
    }, this.intervalMs);
    this.unrefTimer(this.timer);
  }

  /** Stop polling and abort any in-flight goal runs. */
  stop(): void {
    this.stopped = true;
    this.generation += 1;
    if (this.timer !== null) {
      clearInterval(this.timer);
      this.timer = null;
    }
    for (const controller of this.controllers.values()) {
      if (!controller.signal.aborted) {
        controller.abort();
      }
    }
  }

  /**
   * Clear the stopped flag so a host that owns its own polling timer can
   * restart the runner after stop().
   */
  reset(): void {
    this.stopped = false;
  }

  /** Abort one in-flight goal run, if present. Returns whether one was aborted. */
  abortGoal(goalId: string): boolean {
    const controller = this.controllers.get(goalId);
    if (!controller || controller.signal.aborted) {
      return false;
    }
    controller.abort();
    return true;
  }

  private unrefTimer(timer: ReturnType<typeof setInterval>): void {
    const maybeUnref = timer as unknown as { unref?: () => void };
    if (typeof maybeUnref.unref === "function") {
      maybeUnref.unref();
    }
  }

  /**
   * Run one heartbeat tick. Concurrent calls return immediately with
   * `skipped: "already-running"`; a stopped runner returns `"stopped"`.
   */
  async runOnce(nowMs?: number): Promise<AutonomousHeartbeatTickResult> {
    const effectiveNow = nowMs ?? this.now();
    if (this.stopped) {
      return {
        nowMs: effectiveNow,
        skipped: "stopped",
        promotedGoalIds: [],
        outcomes: [],
      };
    }
    if (this.tickInProgress) {
      return {
        nowMs: effectiveNow,
        skipped: "already-running",
        promotedGoalIds: [],
        outcomes: [],
      };
    }
    this.tickInProgress = true;
    try {
      const promoted = this.store.promoteQueued(effectiveNow);
      const promotedGoalIds = promoted.map((goal) => goal.id);
      const dueGoals = this.store.dueGoals(effectiveNow);
      const outcomes: AutonomousHeartbeatGoalOutcome[] = [];
      for (const goal of dueGoals) {
        if (this.stopped) {
          break;
        }
        outcomes.push(await this.runSingleGoal(goal, effectiveNow));
      }
      return { nowMs: effectiveNow, promotedGoalIds, outcomes };
    } finally {
      this.tickInProgress = false;
    }
  }

  private async runSingleGoal(
    goal: AutonomousGoal,
    nowMs: number,
  ): Promise<AutonomousHeartbeatGoalOutcome> {
    let claimed: AutonomousGoal;
    try {
      claimed = this.store.claimRun(goal.id);
    } catch (error) {
      return this.handleClaimError(goal, error);
    }

    const controller = new AbortController();
    this.controllers.set(claimed.id, controller);
    try {
      const context = buildAutonomousWakeContext({
        goal: claimed,
        runNumber: claimed.spent.runs,
        recentReports: this.store.listReports(
          claimed.id,
          this.maxRecentReports,
        ),
        nowMs,
        timeZone: this.timeZone,
        signal: controller.signal,
        maxRecentReports: this.maxRecentReports,
      });
      let result: AutonomousRunResult;
      try {
        result = await this.runGoal(context);
      } catch (error) {
        return this.recordRunFailure(claimed, error, controller.signal.aborted);
      }
      return this.recordRunResult(claimed, result, controller.signal.aborted);
    } catch (error) {
      return {
        goalId: claimed.id,
        title: claimed.title,
        outcome: "error",
        error: errorMessage(error),
        status: claimed.status,
        reportRecorded: false,
      };
    } finally {
      this.controllers.delete(claimed.id);
    }
  }

  private handleClaimError(
    goal: AutonomousGoal,
    error: unknown,
  ): AutonomousHeartbeatGoalOutcome {
    if (
      error instanceof AutonomousGoalError &&
      error.code === "budgetExhausted"
    ) {
      let updated: AutonomousGoal;
      try {
        this.store.recordReport(goal.id, {
          summary: `heartbeat skipped: ${error.message}`,
          evidence: [],
          progress: false,
          blockers: [error.message],
        });
        updated = this.store.pauseGoal(goal.id);
      } catch (reportError) {
        return {
          goalId: goal.id,
          title: goal.title,
          outcome: "error",
          reason: error.message,
          error: errorMessage(reportError),
          reportRecorded: false,
        };
      }
      return {
        goalId: goal.id,
        title: goal.title,
        outcome: "skipped",
        reason: `budgetExhausted: ${error.message}`,
        status: updated.status,
        nextRunAt: updated.nextRunAt,
        reportRecorded: true,
      };
    }
    const reason =
      error instanceof AutonomousGoalError
        ? `${error.code}: ${error.message}`
        : errorMessage(error);
    return {
      goalId: goal.id,
      title: goal.title,
      outcome: "skipped",
      reason,
      reportRecorded: false,
    };
  }

  private recordRunResult(
    goal: AutonomousGoal,
    result: AutonomousRunResult,
    aborted: boolean,
  ): AutonomousHeartbeatGoalOutcome {
    const summary =
      typeof result?.summary === "string" && result.summary.trim()
        ? result.summary
        : "heartbeat completed";
    const report: RecordReportInput = {
      summary,
      evidence: Array.isArray(result?.evidence) ? result.evidence : [],
      progress: result?.progress === true,
      ...(typeof result?.tokens === "number" ? { tokens: result.tokens } : {}),
      ...(typeof result?.costUsd === "number"
        ? { costUsd: result.costUsd }
        : {}),
      ...(typeof result?.nextStep === "string" && result.nextStep
        ? { nextStep: result.nextStep }
        : {}),
      ...(Array.isArray(result?.blockers) ? { blockers: result.blockers } : {}),
      ...(typeof result?.failed === "boolean" ? { failed: result.failed } : {}),
    };
    try {
      const updated = this.store.recordReport(goal.id, report);
      const outcome = aborted
        ? "aborted"
        : result?.failed === true
          ? "failed"
          : "reported";
      return {
        goalId: goal.id,
        title: goal.title,
        outcome,
        status: updated.status,
        nextRunAt: updated.nextRunAt,
        reportRecorded: true,
      };
    } catch (error) {
      return {
        goalId: goal.id,
        title: goal.title,
        outcome: "error",
        error: errorMessage(error),
        status: goal.status,
        reportRecorded: false,
      };
    }
  }

  private recordRunFailure(
    goal: AutonomousGoal,
    error: unknown,
    aborted: boolean,
  ): AutonomousHeartbeatGoalOutcome {
    const message = errorMessage(error);
    const rateLimited = isRateLimitedError(error);
    try {
      const updated = this.store.recordFailure(goal.id, {
        error: message,
        rateLimited,
      });
      return {
        goalId: goal.id,
        title: goal.title,
        outcome: aborted ? "aborted" : "failed",
        error: message,
        status: updated.status,
        nextRunAt: updated.nextRunAt,
        reportRecorded: true,
        ...(rateLimited ? { rateLimited: true } : {}),
      };
    } catch (recordError) {
      return {
        goalId: goal.id,
        title: goal.title,
        outcome: "error",
        error: message,
        reason: `could not record failure: ${errorMessage(recordError)}`,
        status: goal.status,
        reportRecorded: false,
      };
    }
  }
}
