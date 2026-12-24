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

vi.mock("../../../session/index.js", () => ({
  getSessionUsage: () => ({
    promptTokens: 100_000,
    completionTokens: 200,
    totalCost: 0.5,
    promptTokensDetails: { cachedTokens: 92_000 },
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

import { handleCost } from "./cost.js";

describe("handleCost cache section", () => {
  afterEach(() => {
    forgetCacheRound(undefined);
    forgetLastRequestCacheState();
  });

  it("leaves the cache section out before any round reported a prompt", () => {
    expect(handleCost().output).not.toContain("Cache warming");
  });

  it("prices the last round's prompt against the model's cache table", () => {
    recordCacheRound(undefined, {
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
      recordCacheRound(undefined, {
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
