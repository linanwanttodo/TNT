/**
 * Budget accounting for delegated runs, shared by the team and workflow
 * hosts.
 *
 * A tracker accumulates the usage each finished dispatch reports and says
 * whether the running total has crossed the configured ceiling. It only
 * accounts: the host that owns the budget decides what crossing it means
 * (stop dispatching, fail the run, warn), because by the time a dispatch
 * reports usage the money is already spent — the check that matters is the
 * one a host runs before the next dispatch.
 */

/** What one finished dispatch spent, as reported on its result. */
export interface SubagentUsageReport {
  promptTokens: number;
  completionTokens: number;
  costUsd: number;
  /**
   * The child session the usage belongs to. When present the figures are
   * read as that session's cumulative totals, so resuming a child and
   * reporting its new cumulative total adds only the difference instead of
   * double-counting the earlier rounds. Without it the figures are added
   * as-is.
   */
  sessionId?: string;
}

export interface BudgetTrackerOptions {
  /** Ceiling in US dollars; omit for no dollar ceiling. */
  budgetUsd?: number;
  /** Ceiling in prompt + completion tokens; omit for no token ceiling. */
  budgetTokens?: number;
}

export interface BudgetStatus {
  exceeded: boolean;
  /** Which ceiling was crossed first, when one was. */
  reason?: "budget_usd" | "budget_tokens";
  costUsd: number;
  promptTokens: number;
  completionTokens: number;
  tokens: number;
  budgetUsd?: number;
  budgetTokens?: number;
  remainingUsd?: number;
  remainingTokens?: number;
}

export class BudgetExceededError extends Error {
  constructor(readonly status: BudgetStatus) {
    super(
      status.reason === "budget_tokens"
        ? `Subagent token budget exceeded: ${status.tokens} of ${status.budgetTokens} tokens used.`
        : `Subagent budget exceeded: $${status.costUsd.toFixed(4)} of $${status.budgetUsd} used.`,
    );
    this.name = "BudgetExceededError";
  }
}

export interface BudgetTracker {
  /**
   * Add one dispatch's usage and return the resulting status. Recording
   * never throws on an exceeded budget — the spend already happened and
   * must stay in the totals; hosts gate the next dispatch with
   * `assertWithinBudget`.
   */
  record(usage: SubagentUsageReport): BudgetStatus;
  /** The current totals and whether a ceiling has been crossed. */
  status(): BudgetStatus;
  /** Throw `BudgetExceededError` when a ceiling has been crossed. */
  assertWithinBudget(): void;
}

function validateBudget(name: string, value: number | undefined): void {
  if (value !== undefined && (!Number.isFinite(value) || value <= 0)) {
    throw new RangeError(`${name} must be a positive number when set.`);
  }
}

function nonNegative(value: number): number {
  return Number.isFinite(value) && value > 0 ? value : 0;
}

export function createBudgetTracker(
  options: BudgetTrackerOptions = {},
): BudgetTracker {
  validateBudget("budgetUsd", options.budgetUsd);
  validateBudget("budgetTokens", options.budgetTokens);

  let costUsd = 0;
  let promptTokens = 0;
  let completionTokens = 0;
  /** Last cumulative report per child session, for delta accounting. */
  const lastBySession = new Map<
    string,
    { promptTokens: number; completionTokens: number; costUsd: number }
  >();

  const status = (): BudgetStatus => {
    const tokens = promptTokens + completionTokens;
    const usdExceeded =
      options.budgetUsd !== undefined && costUsd > options.budgetUsd;
    const tokensExceeded =
      options.budgetTokens !== undefined && tokens > options.budgetTokens;
    return {
      exceeded: usdExceeded || tokensExceeded,
      ...(usdExceeded
        ? { reason: "budget_usd" as const }
        : tokensExceeded
          ? { reason: "budget_tokens" as const }
          : {}),
      costUsd,
      promptTokens,
      completionTokens,
      tokens,
      ...(options.budgetUsd === undefined
        ? {}
        : {
            budgetUsd: options.budgetUsd,
            remainingUsd: Math.max(0, options.budgetUsd - costUsd),
          }),
      ...(options.budgetTokens === undefined
        ? {}
        : {
            budgetTokens: options.budgetTokens,
            remainingTokens: Math.max(0, options.budgetTokens - tokens),
          }),
    };
  };

  return {
    record(usage) {
      const report = {
        promptTokens: nonNegative(usage.promptTokens),
        completionTokens: nonNegative(usage.completionTokens),
        costUsd: nonNegative(usage.costUsd),
      };
      let delta = report;
      if (usage.sessionId) {
        const previous = lastBySession.get(usage.sessionId);
        if (previous) {
          delta = {
            promptTokens: Math.max(
              0,
              report.promptTokens - previous.promptTokens,
            ),
            completionTokens: Math.max(
              0,
              report.completionTokens - previous.completionTokens,
            ),
            costUsd: Math.max(0, report.costUsd - previous.costUsd),
          };
        }
        lastBySession.set(usage.sessionId, report);
      }
      promptTokens += delta.promptTokens;
      completionTokens += delta.completionTokens;
      costUsd += delta.costUsd;
      return status();
    },
    status,
    assertWithinBudget() {
      const current = status();
      if (current.exceeded) {
        throw new BudgetExceededError(current);
      }
    },
  };
}

/**
 * Session-level accumulation: every finished dispatch books its usage
 * against the session that spawned it, so a team or workflow host can read
 * what its session's delegation has cost so far without threading a tracker
 * through the executor. No ceiling is configured here — the hosts that own
 * a budget create their own tracker (or read this snapshot and compare);
 * this ledger only makes the spend visible. Bounded to the most recent
 * sessions so a long-lived process does not accumulate ledgers forever.
 */
const MAX_TRACKED_SESSIONS = 100;
const sessionTrackers = new Map<string, BudgetTracker>();

export function recordSessionSubagentUsage(
  parentSessionId: string,
  usage: SubagentUsageReport,
): BudgetStatus {
  let tracker = sessionTrackers.get(parentSessionId);
  if (!tracker) {
    tracker = createBudgetTracker();
    sessionTrackers.set(parentSessionId, tracker);
    if (sessionTrackers.size > MAX_TRACKED_SESSIONS) {
      const oldest = sessionTrackers.keys().next().value;
      if (oldest !== undefined && oldest !== parentSessionId) {
        sessionTrackers.delete(oldest);
      }
    }
  }
  return tracker.record(usage);
}

/** What delegation from this session has cost so far, if anything. */
export function getSessionSubagentBudget(
  parentSessionId: string,
): BudgetStatus | undefined {
  return sessionTrackers.get(parentSessionId)?.status();
}

/** Test seam. Forgets every session ledger. */
export function resetSessionSubagentBudgets(): void {
  sessionTrackers.clear();
}
