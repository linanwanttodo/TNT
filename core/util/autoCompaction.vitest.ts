import { describe, expect, it } from "vitest";

import {
  canForceCompactPastBreaker,
  createAutoCompactionState,
  isCompactionBreakerTripped,
  MAX_CONSECUTIVE_COMPACTION_FAILURES,
  recordCompactionFailure,
  recordCompactionNoProgress,
  recordCompactionSuccess,
  recordForceBypassUsed,
  resolveDynamicCompactionBudget,
  shouldAutoCompactTokens,
} from "./autoCompaction.js";

describe("resolveDynamicCompactionBudget", () => {
  it("uses a tenth of a 200k window as both reserve and keep-recent", () => {
    expect(resolveDynamicCompactionBudget(200_000)).toEqual({
      reserveTokens: 20_000,
      compactAtTokens: 180_000,
      keepRecentTokens: 20_000,
      retainTokens: 20_000,
    });
  });

  it("does not compact a 1M window early: the reserve caps at 64k", () => {
    const budget = resolveDynamicCompactionBudget(1_000_000);
    expect(budget.reserveTokens).toBe(64_000);
    expect(budget.compactAtTokens).toBe(936_000);
    expect(budget.keepRecentTokens).toBe(30_000);
    expect(budget.retainTokens).toBe(30_000);
  });

  it("keeps half of a 32k window in reserve instead of overflowing it", () => {
    const budget = resolveDynamicCompactionBudget(32_000);
    expect(budget.reserveTokens).toBe(16_000);
    expect(budget.compactAtTokens).toBe(16_000);
    expect(budget.retainTokens).toBe(8_000);
    expect(budget.retainTokens).toBeLessThan(budget.compactAtTokens);
  });

  it("scales down for a tiny window rather than triggering at zero", () => {
    const budget = resolveDynamicCompactionBudget(8_192);
    expect(budget.compactAtTokens).toBeGreaterThan(0);
    expect(budget.retainTokens).toBeGreaterThan(0);
    expect(budget.retainTokens).toBeLessThan(budget.compactAtTokens);
  });

  it("honours ceiling and retain overrides only as caps", () => {
    const budget = resolveDynamicCompactionBudget(200_000, {
      ceilingTokens: 100_000,
      retainCeilingTokens: 5_000,
    });
    expect(budget.compactAtTokens).toBe(100_000);
    expect(budget.retainTokens).toBe(5_000);
  });
});

describe("shouldAutoCompactTokens", () => {
  it("fires only past window minus reserve", () => {
    const state = createAutoCompactionState();
    expect(shouldAutoCompactTokens(180_000, 200_000, state)).toBe(false);
    expect(shouldAutoCompactTokens(180_001, 200_000, state)).toBe(true);
    // The same absolute size is nowhere near a 1M window's trigger.
    expect(shouldAutoCompactTokens(180_001, 1_000_000, state)).toBe(false);
  });

  it("does nothing without a usable measurement", () => {
    const state = createAutoCompactionState();
    expect(shouldAutoCompactTokens(undefined, 200_000, state)).toBe(false);
    expect(shouldAutoCompactTokens(Number.NaN, 200_000, state)).toBe(false);
  });

  it("does not start a second compaction while one is running", () => {
    const state = { ...createAutoCompactionState(), inFlight: true };
    expect(shouldAutoCompactTokens(199_000, 200_000, state)).toBe(false);
    expect(
      shouldAutoCompactTokens(199_000, 200_000, state, { force: true }),
    ).toBe(false);
  });

  it("force bypasses the trigger, and the breaker exactly once", () => {
    let state = createAutoCompactionState();
    expect(shouldAutoCompactTokens(10, 200_000, state, { force: true })).toBe(
      true,
    );
    for (let i = 0; i < MAX_CONSECUTIVE_COMPACTION_FAILURES; i++) {
      state = recordCompactionFailure(state);
    }
    expect(isCompactionBreakerTripped(state)).toBe(true);
    expect(shouldAutoCompactTokens(199_000, 200_000, state)).toBe(false);
    expect(canForceCompactPastBreaker(state)).toBe(true);
    expect(
      shouldAutoCompactTokens(199_000, 200_000, state, { force: true }),
    ).toBe(true);

    // The bypass is spent by the attempt; a second force is refused.
    state = recordForceBypassUsed(state);
    expect(canForceCompactPastBreaker(state)).toBe(false);
    expect(
      shouldAutoCompactTokens(199_000, 200_000, state, { force: true }),
    ).toBe(false);

    // A success clears the breaker and re-arms the bypass for a later trip.
    state = recordCompactionSuccess(state);
    expect(isCompactionBreakerTripped(state)).toBe(false);
    for (let i = 0; i < MAX_CONSECUTIVE_COMPACTION_FAILURES; i++) {
      state = recordCompactionFailure(state);
    }
    expect(canForceCompactPastBreaker(state)).toBe(true);
  });
});

describe("failure tracking", () => {
  it("counts consecutive failures and resets on success", () => {
    let state = createAutoCompactionState();
    state = recordCompactionFailure(state);
    state = recordCompactionFailure(state);
    expect(state.consecutiveFailures).toBe(2);
    state = recordCompactionSuccess(state);
    expect(state.consecutiveFailures).toBe(0);
    expect(state.consecutiveNoProgress).toBe(0);
  });

  it("trips the breaker on repeated no-progress compactions", () => {
    let state = createAutoCompactionState();
    state = recordCompactionNoProgress(state);
    state = recordCompactionNoProgress(state);
    expect(isCompactionBreakerTripped(state)).toBe(false);
    state = recordCompactionNoProgress(state);
    expect(isCompactionBreakerTripped(state)).toBe(true);
    expect(state.consecutiveFailures).toBe(0);
  });
});
