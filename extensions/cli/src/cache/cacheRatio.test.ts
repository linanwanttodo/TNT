import type { SessionUsage } from "core/index.js";
import { describe, expect, it } from "vitest";

import { getCacheHitRatio } from "./cacheRatio.js";

function usage(overrides: Partial<SessionUsage> = {}): SessionUsage {
  return {
    totalCost: 0,
    promptTokens: 0,
    completionTokens: 0,
    promptTokensDetails: { cachedTokens: 0, cacheWriteTokens: 0 },
    ...overrides,
  };
}

describe("getCacheHitRatio", () => {
  it("returns undefined without usage", () => {
    expect(getCacheHitRatio(undefined)).toBeUndefined();
    expect(getCacheHitRatio(null)).toBeUndefined();
  });

  it("returns undefined when no cache tokens were reported", () => {
    expect(getCacheHitRatio(usage({ promptTokens: 1000 }))).toBeUndefined();
    expect(
      getCacheHitRatio(
        usage({
          promptTokensDetails: { cachedTokens: 0, cacheWriteTokens: 0 },
        }),
      ),
    ).toBeUndefined();
  });

  it("uses promptTokens as the denominator when it covers the cached slice", () => {
    expect(
      getCacheHitRatio(
        usage({
          promptTokens: 1000,
          promptTokensDetails: { cachedTokens: 750, cacheWriteTokens: 0 },
        }),
      ),
    ).toBe(75);
  });

  it("keeps the decimals the provider billed in", () => {
    // The owner's DeepSeek session: 167,808 of 196,729 prompt tokens read from
    // the cache. Rounding to a whole percent here and printing two decimals in
    // the status line is what made the number disagree with the console.
    expect(
      getCacheHitRatio(
        usage({
          promptTokens: 196_729,
          promptTokensDetails: { cachedTokens: 167_808, cacheWriteTokens: 0 },
        }),
      ),
    ).toBe(85.3);
  });

  it("falls back to cache totals when the prompt total excludes them", () => {
    expect(
      getCacheHitRatio(
        usage({
          promptTokens: 100,
          promptTokensDetails: { cachedTokens: 900, cacheWriteTokens: 100 },
        }),
      ),
    ).toBe(81.82);
  });

  it("matches the provider's own split on a real twelve-request session", () => {
    // 98,560 cached reads, 24,989 uncached, 2,377 output: the provider's panel
    // prints 79.8%, and a rate computed over the same split must agree.
    expect(
      getCacheHitRatio(
        usage({
          promptTokens: 123_549,
          completionTokens: 2_377,
          promptTokensDetails: { cachedTokens: 98_560, cacheWriteTokens: 0 },
        }),
      ),
    ).toBe(79.77);
  });

  it("never exceeds 100 percent", () => {
    expect(
      getCacheHitRatio(
        usage({
          promptTokens: 2000,
          promptTokensDetails: { cachedTokens: 1500, cacheWriteTokens: 1000 },
        }),
      ),
    ).toBe(33.33);
  });
});
