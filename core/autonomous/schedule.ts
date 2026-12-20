import type { AutonomousGoal } from "./types.js";

export const DEFAULT_HEARTBEAT_INTERVAL_MINUTES = 45;
export const MAX_BACKOFF_MINUTES = 24 * 60;
export const RATE_LIMIT_MIN_MINUTES = 60;
export const MAX_CONSECUTIVE_FAILURES = 3;
export const MAX_CONSECUTIVE_NO_PROGRESS = 2;

const MINUTE_MS = 60_000;

export interface NextRunOptions {
  /** Base interval between successful runs; defaults to 45 minutes. */
  intervalMinutes?: number;
  /** Consecutive failures before this scheduling decision. */
  consecutiveFailures?: number;
  /** Rate-limit responses rest for at least one hour. */
  rateLimited?: boolean;
  /** Current clock reading in milliseconds. */
  nowMs: number;
}

/**
 * Shared heartbeat spacing. Failures back off exponentially (1x, 2x, 4x…)
 * up to a day; rate limits rest at least an hour even on the first failure.
 * A successful run resets the interval to the configured base.
 */
export function computeNextRunAt(options: NextRunOptions): string {
  const baseMinutes =
    options.intervalMinutes !== undefined &&
    Number.isFinite(options.intervalMinutes) &&
    options.intervalMinutes > 0
      ? options.intervalMinutes
      : DEFAULT_HEARTBEAT_INTERVAL_MINUTES;
  const failures = Math.max(0, options.consecutiveFailures ?? 0);
  const multiplier = 2 ** Math.min(failures, 8);
  let delayMinutes = Math.min(MAX_BACKOFF_MINUTES, baseMinutes * multiplier);
  if (options.rateLimited) {
    delayMinutes = Math.max(RATE_LIMIT_MIN_MINUTES, delayMinutes);
  }
  return new Date(options.nowMs + delayMinutes * MINUTE_MS).toISOString();
}

/** Whether a goal is due for a heartbeat at `nowMs`. */
export function isGoalDue(goal: AutonomousGoal, nowMs: number): boolean {
  if (goal.status !== "active") {
    return false;
  }
  if (goal.runningSince || goal.blockers.length > 0) {
    return false;
  }
  if (!goal.nextRunAt) {
    return true;
  }
  const next = Date.parse(goal.nextRunAt);
  return !Number.isFinite(next) || next <= nowMs;
}

/** Whether a goal's hard budget has been exhausted. */
export function budgetExhaustionReason(
  goal: AutonomousGoal,
  nowMs: number,
): string | null {
  const budget = goal.budget;
  if (budget.maxTokens !== undefined && goal.spent.tokens >= budget.maxTokens) {
    return "token budget exhausted";
  }
  if (
    budget.maxCostUsd !== undefined &&
    goal.spent.costUsd >= budget.maxCostUsd
  ) {
    return "cost budget exhausted";
  }
  if (budget.maxRuns !== undefined && goal.spent.runs >= budget.maxRuns) {
    return "run budget exhausted";
  }
  if (budget.maxWallMinutes !== undefined && goal.spent.startedAt) {
    const started = Date.parse(goal.spent.startedAt);
    if (
      Number.isFinite(started) &&
      nowMs - started >= budget.maxWallMinutes * MINUTE_MS
    ) {
      return "wall-clock budget exhausted";
    }
  }
  return null;
}

/** Free-form remaining budget summary for wake-up context and reports. */
export function remainingBudgetSummary(
  goal: AutonomousGoal,
  nowMs: number,
): string {
  const budget = goal.budget;
  const parts: string[] = [];
  if (budget.maxTokens !== undefined) {
    parts.push(
      `tokens ${Math.max(0, budget.maxTokens - goal.spent.tokens)}/${budget.maxTokens}`,
    );
  }
  if (budget.maxCostUsd !== undefined) {
    parts.push(
      `cost $${Math.max(0, budget.maxCostUsd - goal.spent.costUsd).toFixed(4)}/$${budget.maxCostUsd.toFixed(4)}`,
    );
  }
  if (budget.maxRuns !== undefined) {
    parts.push(
      `runs ${Math.max(0, budget.maxRuns - goal.spent.runs)}/${budget.maxRuns}`,
    );
  }
  if (budget.maxWallMinutes !== undefined && goal.spent.startedAt) {
    const elapsedMinutes = Math.max(
      0,
      (nowMs - Date.parse(goal.spent.startedAt)) / MINUTE_MS,
    );
    parts.push(
      `wall ${Math.max(0, Math.round(budget.maxWallMinutes - elapsedMinutes))}/${budget.maxWallMinutes}m`,
    );
  }
  return parts.length > 0 ? parts.join(", ") : "unbounded";
}
