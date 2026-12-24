import {
  cacheHitRateFromTotal,
  cacheSplitFromUsage,
  splitCacheTokens,
} from "core/cache/cacheUsage.js";
import { describe, expect, it } from "vitest";

describe("the provider's cache split", () => {
  // A real two-message, twelve-request session: the provider's own counters
  // sum to 123,549 input tokens, of which 98,560 came back from the cache.
  const reported = {
    promptTokens: 123_549,
    promptTokensDetails: { cachedTokens: 98_560, cacheWriteTokens: 0 },
  };

  it("charges cache reads against reads, writes and uncached input", () => {
    const split = cacheSplitFromUsage(reported);
    expect(split).toBeDefined();
    expect(split!.readTokens).toBe(98_560);
    expect(split!.writeTokens).toBe(0);
    expect(split!.uncachedTokens).toBe(24_989);
    expect(split!.missTokens).toBe(24_989);
    expect(split!.totalTokens).toBe(123_549);
    expect(split!.hitRate).toBeCloseTo(0.7977, 4);
    expect(split!.hitRate * 100).not.toBeCloseTo(98.3, 0);
  });

  it("reads Anthropic's raw stream fields with input_tokens as the uncached remainder", () => {
    const split = cacheSplitFromUsage({
      input_tokens: 24_989,
      cache_read_input_tokens: 98_560,
      cache_creation_input_tokens: 0,
      output_tokens: 2_377,
    });
    expect(split?.totalTokens).toBe(123_549);
    expect(split?.hitRate).toBeCloseTo(0.7977, 4);
  });

  it("reads the normalized OpenAI and AI SDK spellings", () => {
    const openai = cacheSplitFromUsage({
      prompt_tokens: 123_549,
      prompt_tokens_details: {
        cached_tokens: 98_560,
        cache_read_tokens: 98_560,
      },
    });
    expect(openai?.totalTokens).toBe(123_549);
    expect(openai?.hitRate).toBeCloseTo(0.7977, 4);

    const aiSdk = cacheSplitFromUsage({
      inputTokens: 123_549,
      inputTokenDetails: { cacheReadTokens: 98_560 },
    });
    expect(aiSdk?.totalTokens).toBe(123_549);
    expect(aiSdk?.hitRate).toBeCloseTo(0.7977, 4);
  });

  it("counts a cache write as a miss, not a hit", () => {
    const split = cacheSplitFromUsage({
      promptTokens: 123_549,
      promptTokensDetails: { cachedTokens: 98_560, cacheWriteTokens: 2_000 },
    });
    expect(split?.uncachedTokens).toBe(22_989);
    expect(split?.missTokens).toBe(24_989);
    expect(split?.hitRate).toBeCloseTo(0.7977, 4);
  });

  it("keeps a single round at its own nearly-full read rate", () => {
    const perRound = cacheSplitFromUsage({
      prompt_tokens: 20_345,
      prompt_tokens_details: { cached_tokens: 20_096 },
    });
    expect(perRound?.hitRate).toBeCloseTo(0.9878, 4);
  });

  it("returns undefined when the provider reported no cache activity", () => {
    expect(
      cacheSplitFromUsage({ promptTokens: 1_000, promptTokensDetails: {} }),
    ).toBeUndefined();
    expect(cacheSplitFromUsage(undefined)).toBeUndefined();
    expect(cacheSplitFromUsage({ promptTokens: 1_000 })).toBeUndefined();
  });

  it("does not invent a rate without an input count to divide by", () => {
    expect(
      cacheSplitFromUsage({ promptTokensDetails: { cachedTokens: 900 } }),
    ).toBeUndefined();
    expect(
      splitCacheTokens({ cacheReadTokens: 900, cacheWriteTokens: 100 }),
    ).toBeUndefined();
  });

  it("treats a prompt total that excludes cache as the uncached remainder", () => {
    const split = splitCacheTokens({
      inputTokens: 100,
      cacheReadTokens: 900,
      cacheWriteTokens: 100,
    });
    expect(split?.uncachedTokens).toBe(100);
    expect(split?.totalTokens).toBe(1_100);
    expect(split?.hitRate).toBeCloseTo(0.8182, 4);
  });
});

describe("cacheHitRateFromTotal", () => {
  it("divides the read by the billed total and caps a rounded overcount", () => {
    expect(cacheHitRateFromTotal(1_000, 750)).toBe(0.75);
    expect(cacheHitRateFromTotal(0, 0)).toBe(0);
    expect(cacheHitRateFromTotal(100, 140)).toBe(1);
  });
});
