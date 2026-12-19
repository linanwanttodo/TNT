/**
 * Decides when a conversation should compact itself, and when to stop trying.
 *
 * The trigger is dynamic, scaled to the model's real window rather than a
 * fixed fraction of an assumed one: compaction fires once the context passes
 * `window - reserve`, where the reserve is a tenth of the window clamped to
 * [16k, 64k]. A 200k model therefore compacts at ~180k with ~20k kept recent;
 * a 1M model is not compacted at a tenth of its window (reserve caps at 64k);
 * a 32k model still leaves half its window for the reply and the summary
 * request itself instead of discovering the limit by refusal.
 *
 * The retained tail follows the same shape: a tenth of the window clamped to
 * [8k, 30k], so what survives a compaction is the last exchange or two, not a
 * ratio of a huge window.
 */

/** Fraction of the window held back for the reply and the summary request. */
export const COMPACTION_RESERVE_RATIO = 0.1;
export const COMPACTION_RESERVE_MIN_TOKENS = 16_000;
export const COMPACTION_RESERVE_MAX_TOKENS = 64_000;
/** Fraction of the window kept verbatim after a compaction. */
export const COMPACTION_KEEP_RECENT_RATIO = 0.1;
export const COMPACTION_KEEP_RECENT_MIN_TOKENS = 8_000;
export const COMPACTION_KEEP_RECENT_MAX_TOKENS = 30_000;

export interface DynamicCompactionBudget {
  /** Tokens held back below the window: the trigger is `window - reserve`. */
  reserveTokens: number;
  /** Context size at which compaction fires. */
  compactAtTokens: number;
  /** Tail size the dynamic rule asks to keep verbatim. */
  keepRecentTokens: number;
  /**
   * Tail actually retained. Never reaches the trigger, so a compaction always
   * lands below the point that fired it instead of re-firing next round.
   */
  retainTokens: number;
}

export interface DynamicCompactionOverrides {
  /** Absolute reserve, replacing the ratio rule. */
  reserveTokens?: number;
  /** Absolute keep-recent tail, replacing the ratio rule. */
  keepRecentTokens?: number;
  /** Absolute cap on the trigger; only ever makes compaction fire earlier. */
  ceilingTokens?: number;
  /** Absolute cap on the retained tail. */
  retainCeilingTokens?: number;
}

function clamp(value: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, value));
}

function positiveOverride(value: number | undefined): number | undefined {
  return value !== undefined && Number.isFinite(value) && value > 0
    ? Math.floor(value)
    : undefined;
}

/**
 * The compaction budget for one window. Pure and total over positive windows:
 * a window too small for the clamps scales the reserve down to half the
 * window rather than producing a trigger at or below zero, which would
 * compact on every round.
 */
export function resolveDynamicCompactionBudget(
  contextWindow: number,
  overrides: DynamicCompactionOverrides = {},
): DynamicCompactionBudget {
  if (!Number.isFinite(contextWindow) || contextWindow <= 0) {
    throw new Error("Invalid context window for compaction budget");
  }
  const window = Math.floor(contextWindow);

  const reserveTokens = Math.min(
    positiveOverride(overrides.reserveTokens) ??
      clamp(
        Math.round(window * COMPACTION_RESERVE_RATIO),
        COMPACTION_RESERVE_MIN_TOKENS,
        COMPACTION_RESERVE_MAX_TOKENS,
      ),
    Math.floor(window / 2),
  );
  let compactAtTokens = window - reserveTokens;
  const ceiling = positiveOverride(overrides.ceilingTokens);
  if (ceiling !== undefined) {
    compactAtTokens = Math.min(compactAtTokens, ceiling);
  }
  compactAtTokens = Math.max(1, compactAtTokens);

  const keepRecentTokens =
    positiveOverride(overrides.keepRecentTokens) ??
    clamp(
      Math.round(window * COMPACTION_KEEP_RECENT_RATIO),
      COMPACTION_KEEP_RECENT_MIN_TOKENS,
      COMPACTION_KEEP_RECENT_MAX_TOKENS,
    );
  const retainCeiling = positiveOverride(overrides.retainCeilingTokens);
  const retainTokens = Math.max(
    1,
    Math.min(
      keepRecentTokens,
      retainCeiling ?? Number.POSITIVE_INFINITY,
      Math.floor(compactAtTokens / 2),
    ),
  );

  return { reserveTokens, compactAtTokens, keepRecentTokens, retainTokens };
}

/**
 * After this many consecutive failures, stop attempting auto-compaction for
 * the session. A context that cannot be compacted (for example because the
 * request itself is rejected) would otherwise retry on every turn forever.
 */
export const MAX_CONSECUTIVE_COMPACTION_FAILURES = 3;

/**
 * After this many consecutive compactions that bought nothing, stop too.
 *
 * A summarization that does not shrink the history is an ordinary outcome and
 * must not count as a failure. But when it keeps happening, the trigger is
 * unreachable: what remains after compaction - the fixed system message and
 * tool schemas plus the retained tail - is already past the threshold, so every
 * later round summarizes again, pays for it, and throws the result away. That
 * is a loop, not an outcome, and it costs a model call per round.
 */
export const MAX_CONSECUTIVE_COMPACTION_NO_PROGRESS = 3;

export interface AutoCompactionState {
  consecutiveFailures: number;
  /** Consecutive compactions that ran but did not reduce the history. */
  consecutiveNoProgress: number;
  /** Whether a compaction attempt is currently in flight. */
  inFlight: boolean;
  /**
   * Whether the one forced attempt allowed past a tripped breaker has been
   * spent. A force is evidence from outside the estimate - the provider
   * refused the request for length - so it earns exactly one attempt even
   * with the breaker open; if that attempt also fails, forcing again would
   * just pay for the same refusal every round.
   */
  forceBypassUsed: boolean;
}

export function createAutoCompactionState(): AutoCompactionState {
  return {
    consecutiveFailures: 0,
    consecutiveNoProgress: 0,
    inFlight: false,
    forceBypassUsed: false,
  };
}

/** True once the breaker has tripped and auto-compaction is disabled. */
export function isCompactionBreakerTripped(
  state: AutoCompactionState,
): boolean {
  return (
    state.consecutiveFailures >= MAX_CONSECUTIVE_COMPACTION_FAILURES ||
    state.consecutiveNoProgress >= MAX_CONSECUTIVE_COMPACTION_NO_PROGRESS
  );
}

/**
 * Whether a forced compaction may run despite the breaker. Only the first
 * force after the breaker trips qualifies; a success clears the breaker (and
 * re-arms the bypass for a later trip), a failure leaves it spent.
 */
export function canForceCompactPastBreaker(
  state: AutoCompactionState,
): boolean {
  return (
    !state.inFlight &&
    isCompactionBreakerTripped(state) &&
    !state.forceBypassUsed
  );
}

/** Spend the one forced attempt past the breaker. */
export function recordForceBypassUsed(
  state: AutoCompactionState,
): AutoCompactionState {
  return { ...state, forceBypassUsed: true };
}

/**
 * Returns true when the measured context has passed the dynamic trigger for
 * this window and the breaker allows an attempt. `force` is the caller's
 * evidence that the history does not fit regardless of the estimate; it
 * bypasses the trigger, and the breaker exactly once.
 */
export function shouldAutoCompactTokens(
  contextTokens: number | undefined,
  contextWindow: number,
  state: AutoCompactionState,
  options: {
    force?: boolean;
    overrides?: DynamicCompactionOverrides;
  } = {},
): boolean {
  if (state.inFlight) {
    return false;
  }
  if (isCompactionBreakerTripped(state)) {
    return options.force === true && canForceCompactPastBreaker(state);
  }
  if (options.force) {
    return true;
  }
  if (
    contextTokens === undefined ||
    !Number.isFinite(contextTokens) ||
    !Number.isFinite(contextWindow) ||
    contextWindow <= 0
  ) {
    return false;
  }
  const { compactAtTokens } = resolveDynamicCompactionBudget(
    contextWindow,
    options.overrides,
  );
  return contextTokens > compactAtTokens;
}

export function recordCompactionSuccess(
  state: AutoCompactionState,
): AutoCompactionState {
  return {
    ...state,
    inFlight: false,
    consecutiveFailures: 0,
    consecutiveNoProgress: 0,
    forceBypassUsed: false,
  };
}

export function recordCompactionFailure(
  state: AutoCompactionState,
): AutoCompactionState {
  return {
    ...state,
    inFlight: false,
    consecutiveFailures: state.consecutiveFailures + 1,
  };
}

/**
 * A summarization that ran and changed nothing. It is not a failure, but the
 * repeat count is what stops a trigger the history cannot get under.
 */
export function recordCompactionNoProgress(
  state: AutoCompactionState,
): AutoCompactionState {
  return {
    ...state,
    inFlight: false,
    consecutiveFailures: 0,
    consecutiveNoProgress: state.consecutiveNoProgress + 1,
  };
}
