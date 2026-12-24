import { describe, expect, it } from "vitest";

import {
  cacheRefreshIntervalMs,
  DEFAULT_CONTINUATION_PROBABILITY,
  DEFAULT_PROMPT_CACHE_TTL_MS,
  evaluateCacheWarming,
  MIN_EXPECTED_SAVINGS,
  MIN_WARMABLE_TTL_MS,
  promptCacheTtlMs,
  type CacheWarmingCandidate,
} from "./cacheWarmingDecision.js";

/** Claude Opus 4.6 prices per million tokens, straight from the core table. */
const OPUS = { input: 5, output: 25, cacheWrite: 6.25, cacheRead: 0.5 };
const TTL = 5 * 60_000;

function decide(overrides: Partial<CacheWarmingCandidate> = {}) {
  return evaluateCacheWarming({
    promptTokens: 100_000,
    prices: OPUS,
    ttlMs: TTL,
    ...overrides,
  });
}

describe("cacheRefreshIntervalMs", () => {
  it("leaves a margin at ninety percent of the lifetime", () => {
    expect(cacheRefreshIntervalMs(300_000)).toBe(270_000);
  });

  it("never spends the last ten seconds of the lifetime", () => {
    expect(cacheRefreshIntervalMs(11_000)).toBe(1_000);
  });

  it("has no interval at or below the minimum warmable lifetime", () => {
    expect(cacheRefreshIntervalMs(MIN_WARMABLE_TTL_MS)).toBeUndefined();
    expect(cacheRefreshIntervalMs(1_000)).toBeUndefined();
    expect(cacheRefreshIntervalMs(0)).toBeUndefined();
    expect(cacheRefreshIntervalMs(Number.NaN)).toBeUndefined();
  });
});

describe("promptCacheTtlMs", () => {
  it("knows the providers TNT sends ephemeral breakpoints to", () => {
    expect(promptCacheTtlMs("anthropic")).toBe(DEFAULT_PROMPT_CACHE_TTL_MS);
    expect(promptCacheTtlMs("Anthropic")).toBe(DEFAULT_PROMPT_CACHE_TTL_MS);
    expect(promptCacheTtlMs("bedrock")).toBe(DEFAULT_PROMPT_CACHE_TTL_MS);
  });

  it("has no lifetime for a provider with automatic caching", () => {
    expect(promptCacheTtlMs("openai")).toBeUndefined();
    expect(promptCacheTtlMs("gemini")).toBeUndefined();
    expect(promptCacheTtlMs(undefined)).toBeUndefined();
  });
});

describe("evaluateCacheWarming truth table", () => {
  it("warms a large prompt when a request is certain to follow", () => {
    const decision = decide({
      continuationProbability: 1,
      historicalHitRate: 0.9,
    });
    expect(decision.action).toBe("warm");
    expect(decision.reason).toBe("worth-warming");
    expect(decision.economicsAvailable).toBe(true);
    expect(decision.missCost).toBeCloseTo(0.575, 10);
    expect(decision.warmCostPerRefresh).toBeCloseTo(0.050025, 10);
    expect(decision.refreshCount).toBe(1);
    expect(decision.expectedSavings).toBeCloseTo(0.467475, 10);
  });

  it("stops the same prompt when the cadence is only the default", () => {
    const decision = decide({ historicalHitRate: 0.9 });
    expect(decision.continuationProbability).toBe(
      DEFAULT_CONTINUATION_PROBABILITY,
    );
    expect(decision.expectedSavings).toBeCloseTo(0.0276, 10);
    expect(decision.action).toBe("stop");
    expect(decision.reason).toBe("savings-below-threshold");
    expect(decision.economicsAvailable).toBe(true);
  });

  it("warms a small prompt only just above the floor", () => {
    const decision = decide({
      promptTokens: 10_000,
      continuationProbability: 1,
      historicalHitRate: 1,
    });
    expect(decision.expectedSavings).toBeCloseTo(0.052475, 10);
    expect(decision.expectedSavings).toBeGreaterThan(MIN_EXPECTED_SAVINGS);
    expect(decision.action).toBe("warm");
  });

  it("stops the same small prompt one hit-rate point lower", () => {
    const decision = decide({
      promptTokens: 10_000,
      continuationProbability: 1,
      historicalHitRate: 0.95,
    });
    expect(decision.expectedSavings).toBeCloseTo(0.0496, 10);
    expect(decision.action).toBe("stop");
    expect(decision.reason).toBe("savings-below-threshold");
  });

  it("scales the bill with the refreshes the remaining session needs", () => {
    const decision = decide({
      continuationProbability: 1,
      historicalHitRate: 0.9,
      remainingSessionMs: 1_500_000,
    });
    expect(decision.refreshCount).toBe(6);
    expect(decision.warmCostTotal).toBeCloseTo(6 * 0.050025, 10);
    expect(decision.expectedSavings).toBeCloseTo(6 * 0.467475, 10);
    expect(decision.action).toBe("warm");
  });

  it("turns a marginal single refresh into a warm across a long session", () => {
    const short = decide({ historicalHitRate: 0.9 });
    expect(short.action).toBe("stop");
    const long = decide({
      historicalHitRate: 0.9,
      remainingSessionMs: 1_500_000,
    });
    expect(long.action).toBe("warm");
  });

  it("stops when the session ends before the entry expires", () => {
    const decision = decide({ remainingSessionMs: 200_000 });
    expect(decision.action).toBe("stop");
    expect(decision.reason).toBe("session-ends-before-expiry");
    expect(decision.refreshCount).toBe(0);
    expect(decision.warmCostTotal).toBe(0);
    expect(decision.expectedSavings).toBe(0);
    expect(decision.missCost).toBeCloseTo(0.575, 10);
    expect(decision.economicsAvailable).toBe(true);
  });

  it("stops when the session is already over", () => {
    expect(decide({ remainingSessionMs: 0 }).reason).toBe(
      "session-ends-before-expiry",
    );
  });

  it("prices a free cache write as a plain input miss", () => {
    const decision = decide({
      prices: { input: 2.5, output: 10, cacheWrite: 0, cacheRead: 1.25 },
      continuationProbability: 1,
      historicalHitRate: 1,
    });
    expect(decision.missCost).toBeCloseTo(0.125, 10);
    expect(decision.expectedSavings).toBeCloseTo(0.125 - 0.12501, 10);
    expect(decision.action).toBe("stop");
  });

  it("keeps a large prompt's savings large", () => {
    const decision = decide({
      promptTokens: 1_000_000,
      continuationProbability: 1,
      historicalHitRate: 1,
    });
    expect(decision.missCost).toBeCloseTo(5.75, 10);
    expect(decision.expectedSavings).toBeCloseTo(5.249975, 10);
    expect(decision.action).toBe("warm");
  });
});

describe("evaluateCacheWarming unpriceable inputs", () => {
  it("stops without a prompt size", () => {
    for (const promptTokens of [0, -1, Number.NaN, Number.POSITIVE_INFINITY]) {
      const decision = decide({ promptTokens });
      expect(decision.action).toBe("stop");
      expect(decision.reason).toBe("prompt-unknown");
      expect(decision.economicsAvailable).toBe(false);
      expect(decision.expectedSavings).toBe(0);
    }
  });

  it("stops without a price table", () => {
    const decision = decide({ prices: undefined });
    expect(decision.reason).toBe("prices-unavailable");
    expect(decision.economicsAvailable).toBe(false);
  });

  it("stops on a partly unreadable price row", () => {
    for (const prices of [
      { input: Number.NaN, output: 25, cacheWrite: 6.25, cacheRead: 0.5 },
      { input: 5, output: -1, cacheWrite: 6.25, cacheRead: 0.5 },
      { input: 5, output: 25, cacheWrite: 6.25, cacheRead: undefined as never },
    ]) {
      expect(decide({ prices }).reason).toBe("prices-unavailable");
    }
  });

  it("stops on an all-zero price row", () => {
    const decision = decide({
      prices: { input: 0, output: 0, cacheWrite: 0, cacheRead: 0 },
    });
    expect(decision.reason).toBe("prices-unavailable");
    expect(decision.economicsAvailable).toBe(false);
  });

  it("stops when a miss costs no more than a read", () => {
    const decision = decide({
      prices: { input: 3, output: 15, cacheWrite: 0, cacheRead: 3 },
      continuationProbability: 1,
      historicalHitRate: 1,
    });
    expect(decision.reason).toBe("no-cache-spread");
    expect(decision.missCost).toBe(0);
    expect(decision.expectedSavings).toBeCloseTo(-decision.warmCostTotal, 10);
    expect(decision.economicsAvailable).toBe(true);
    expect(decision.action).toBe("stop");
  });

  it("stops when the cache lifetime is unknown", () => {
    for (const ttlMs of [undefined, 0, Number.NaN]) {
      const decision = decide({ ttlMs });
      expect(decision.reason).toBe("cache-lifetime-unavailable");
      expect(decision.economicsAvailable).toBe(false);
    }
  });

  it("stops when the lifetime is too short to refresh inside", () => {
    const decision = decide({ ttlMs: MIN_WARMABLE_TTL_MS });
    expect(decision.reason).toBe("cache-lifetime-too-short");
    expect(decision.economicsAvailable).toBe(false);
  });
});

describe("evaluateCacheWarming probability inputs", () => {
  it("treats an unknown hit rate as a prefix that keeps being read", () => {
    const decision = decide({ continuationProbability: 1 });
    expect(decision.expectedSavings).toBeCloseTo(0.575 - 0.050025, 10);
  });

  it("clamps probabilities outside zero and one", () => {
    const over = decide({ continuationProbability: 5, historicalHitRate: 1 });
    const one = decide({ continuationProbability: 1, historicalHitRate: 1 });
    expect(over.continuationProbability).toBe(1);
    expect(over.expectedSavings).toBeCloseTo(one.expectedSavings, 10);

    const under = decide({ continuationProbability: -1, historicalHitRate: 1 });
    expect(under.continuationProbability).toBe(0);
    expect(under.expectedSavings).toBeCloseTo(-under.warmCostTotal, 10);
    expect(under.action).toBe("stop");
  });

  it("lets a zero hit rate cancel the benefit", () => {
    const decision = decide({
      continuationProbability: 1,
      historicalHitRate: 0,
    });
    expect(decision.expectedSavings).toBeCloseTo(-decision.warmCostTotal, 10);
    expect(decision.reason).toBe("savings-below-threshold");
  });

  it("treats an unreadable remaining time as one window", () => {
    const decision = decide({
      remainingSessionMs: Number.NaN,
      continuationProbability: 1,
      historicalHitRate: 1,
    });
    expect(decision.refreshCount).toBe(1);
  });
});
