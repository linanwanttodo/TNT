import { describe, expect, it } from "vitest";

import { evaluateCacheWarming } from "./cacheWarmingDecision.js";
import { cacheWarmingReportLines } from "./cacheWarmingReport.js";

const OPUS = { input: 5, output: 25, cacheWrite: 6.25, cacheRead: 0.5 };
const TTL = 5 * 60_000;

describe("cacheWarmingReportLines", () => {
  it("renders a warm decision with its numbers", () => {
    const lines = cacheWarmingReportLines({
      promptTokens: 120_000,
      hitRate: 0.92,
      ttlMs: TTL,
      decision: evaluateCacheWarming({
        promptTokens: 120_000,
        prices: OPUS,
        ttlMs: TTL,
        continuationProbability: 1,
        historicalHitRate: 0.92,
      }),
    });
    expect(lines.join("\n")).toMatchInlineSnapshot(`
      "Cache warming: warm, expected savings $0.5748
        Prompt 120,000 tokens, cache lifetime 5m, session remaining unknown (one refresh window assumed)
        Refresh 1 x $0.0600 = $0.0600; a miss costs $0.6900 more
        Continuation 100.0%, hit rate 92.0%, savings $0.5748 against a $0.0500 floor"
    `);
  });

  it("renders a stop below the floor with the amount that missed it", () => {
    const lines = cacheWarmingReportLines({
      promptTokens: 10_000,
      hitRate: 0.95,
      ttlMs: TTL,
      decision: evaluateCacheWarming({
        promptTokens: 10_000,
        prices: OPUS,
        ttlMs: TTL,
        continuationProbability: 1,
        historicalHitRate: 0.95,
      }),
    });
    expect(lines.join("\n")).toMatchInlineSnapshot(`
      "Cache warming: no warm, expected savings below the floor
        Prompt 10,000 tokens, cache lifetime 5m, session remaining unknown (one refresh window assumed)
        Refresh 1 x $0.0050 = $0.0050; a miss costs $0.0575 more
        Continuation 100.0%, hit rate 95.0%, savings $0.0496 against a $0.0500 floor"
    `);
  });

  it("renders a long session's refresh plan", () => {
    const lines = cacheWarmingReportLines({
      promptTokens: 100_000,
      hitRate: 0.9,
      ttlMs: TTL,
      remainingSessionMs: 1_500_000,
      decision: evaluateCacheWarming({
        promptTokens: 100_000,
        prices: OPUS,
        ttlMs: TTL,
        remainingSessionMs: 1_500_000,
        continuationProbability: 1,
        historicalHitRate: 0.9,
      }),
    });
    expect(lines.join("\n")).toMatchInlineSnapshot(`
      "Cache warming: warm, expected savings $2.8048
        Prompt 100,000 tokens, cache lifetime 5m, session remaining 25m
        Refresh 6 x $0.0500 = $0.3002; a miss costs $0.5750 more
        Continuation 100.0%, hit rate 90.0%, savings $2.8048 against a $0.0500 floor"
    `);
  });

  it("renders a session that ends before the entry expires", () => {
    const lines = cacheWarmingReportLines({
      promptTokens: 100_000,
      ttlMs: TTL,
      remainingSessionMs: 120_000,
      decision: evaluateCacheWarming({
        promptTokens: 100_000,
        prices: OPUS,
        ttlMs: TTL,
        remainingSessionMs: 120_000,
      }),
    });
    expect(lines.join("\n")).toMatchInlineSnapshot(`
      "Cache warming: no warm, the session ends before the entry expires, so there is nothing to extend
        Prompt 100,000 tokens, cache lifetime 5m, session remaining 2m
        No refresh inside this session; a miss costs $0.5750 more
        Continuation 15.0%, hit rate unknown, savings $0.0000 against a $0.0500 floor"
    `);
  });

  it("leads with the prefix state the last request reported", () => {
    const lines = cacheWarmingReportLines({
      promptTokens: 100_000,
      hitRate: 0.4,
      ttlMs: TTL,
      prefixState: { state: "invalidated", reasons: ["tools"] },
      decision: evaluateCacheWarming({
        promptTokens: 100_000,
        prices: OPUS,
        ttlMs: TTL,
        historicalHitRate: 0.4,
      }),
    });
    expect(lines.join("\n")).toMatchInlineSnapshot(`
      "Cache prefix: invalidated: tools (last round hit rate 40.0%)
      Cache warming: no warm, expected savings below the floor
        Prompt 100,000 tokens, cache lifetime 5m, session remaining unknown (one refresh window assumed)
        Refresh 1 x $0.0500 = $0.0500; a miss costs $0.5750 more
        Continuation 15.0%, hit rate 40.0%, savings -$0.0155 against a $0.0500 floor"
    `);
  });

  it("renders one line when the trade cannot be priced", () => {
    const lines = cacheWarmingReportLines({
      promptTokens: 0,
      decision: evaluateCacheWarming({
        promptTokens: 0,
        prices: OPUS,
        ttlMs: TTL,
      }),
    });
    expect(lines).toEqual([
      "Cache warming: no warm, the prompt size is unknown",
    ]);
  });

  it("renders a provider without a price table", () => {
    const lines = cacheWarmingReportLines({
      promptTokens: 50_000,
      ttlMs: undefined,
      decision: evaluateCacheWarming({
        promptTokens: 50_000,
        prices: undefined,
        ttlMs: undefined,
      }),
    });
    expect(lines).toEqual([
      "Cache warming: no warm, no cache price table covers this model",
    ]);
  });
});
