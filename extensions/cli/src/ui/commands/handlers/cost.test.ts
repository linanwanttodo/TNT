import { getLocale, setLocale } from "core/i18n/index.js";
import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("../../../services/index.js", () => ({
  services: {
    model: {
      getState: () => ({
        model: { provider: "anthropic", model: "claude-opus-4-6" },
      }),
    },
  },
}));

vi.mock("../../../cache/promptCacheKey.js", () => ({
  currentPromptCacheKey: () => "cost-test-key",
}));

vi.mock("../../../session/index.js", () => ({
  getSessionUsage: () => ({
    promptTokens: 123_549,
    completionTokens: 2_377,
    totalCost: 0.5,
    reportedUsageRequests: 12,
    promptTokensDetails: { cachedTokens: 98_560, cacheWriteTokens: 0 },
  }),
}));

import {
  forgetCacheRound,
  recordCacheRound,
} from "../../../cache/cacheBreakReport.js";
import {
  forgetLastRequestCacheState,
  rememberLastRequestCacheState,
} from "../../../cache/lastRequestCacheState.js";
import {
  clearMeasuredRequests,
  recordMeasuredRequest,
} from "../../../compaction/measuredContext.js";

import { handleCost } from "./cost.js";

describe("handleCost", () => {
  afterEach(() => {
    forgetCacheRound("cost-test-key");
    forgetLastRequestCacheState();
    clearMeasuredRequests();
  });

  it("leaves the cache section out before any round reported a prompt", () => {
    expect(handleCost().output).not.toContain("Cache warming");
  });

  it("reports the session cache split at the provider's rate with its counts", () => {
    const output = handleCost().output;
    expect(output).toContain(
      "Cache hit: 79.8% (read 98,560, miss 24,989, 12 requests)",
    );
    expect(output).toContain("Output: 2.4k tokens (session)");
  });

  it("shows the measured context share, not the cumulative prompt sum", () => {
    recordMeasuredRequest("cost-test-key", {
      promptTokens: 20_345,
      historyLength: 1,
      prefixKey: "cost-test-key",
    });
    const output = handleCost().output;
    expect(output).toContain("Context: 20.3k / 200k (10.2%)");
    expect(output).not.toContain("61.0%");
  });

  it("prices the last round's prompt against the model's cache table", () => {
    recordCacheRound("cost-test-key", {
      inputTokens: 90_000,
      cacheReadTokens: 83_000,
    });
    rememberLastRequestCacheState({
      state: "full",
      reasons: [],
      hitRate: 0.92,
    });
    const output = handleCost().output;
    expect(output).toContain(
      "Cache warming: no warm, expected savings below the floor",
    );
    expect(output).toContain("Cache prefix: full (last round hit rate 92.0%)");
    expect(output).toContain("Prompt 90,000 tokens, cache lifetime 5m");
    expect(output).toContain("a miss costs $0.5175 more");
  });

  it("renders the spend and cache report in the active locale", () => {
    const previous = getLocale();
    setLocale("zh-CN");
    try {
      recordMeasuredRequest("cost-test-key", {
        promptTokens: 20_345,
        historyLength: 1,
        prefixKey: "cost-test-key",
      });
      recordCacheRound("cost-test-key", {
        inputTokens: 90_000,
        cacheReadTokens: 83_000,
      });
      rememberLastRequestCacheState({
        state: "full",
        reasons: [],
        hitRate: 0.92,
      });
      const output = handleCost().output;
      expect(output).toContain("上下文：");
      expect(output).toContain("缓存命中：");
      expect(output).toContain("输出：");
      expect(output).toContain("费用：$0.50");
      expect(output).toContain("缓存预热：");
      expect(output).toContain("缓存前缀：full");
    } finally {
      setLocale(previous);
    }
  });
});
