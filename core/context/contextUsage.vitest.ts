import { describe, expect, it } from "vitest";

import {
  buildContextUsage,
  contextUsageFromHistory,
  estimateContextHistoryTokens,
} from "./contextUsage.js";
import {
  clearContextUsage,
  getContextUsage,
  recordContextUsage,
} from "./contextUsageStore.js";

describe("context usage report", () => {
  it("sums the parts and derives used and remaining percentages", () => {
    const report = buildContextUsage({
      contextWindow: 200_000,
      systemPrompt: 2_000,
      tools: 18_000,
      conversation: 30_000,
      messageCount: 4,
      measuredPromptTokens: 51_000,
      cacheReadTokens: 40_000,
      cacheWriteTokens: 1_000,
    });
    expect(report.used).toBe(50_000);
    expect(report.remaining).toBe(150_000);
    expect(report.usedPercent).toBe(25);
    expect(report.remainingPercent).toBe(75);
    expect(report.messageCount).toBe(4);
    expect(report.cacheHitRate).toBeCloseTo(40_000 / 51_000);
  });

  it("keeps zero and no window safe", () => {
    const report = buildContextUsage({});
    expect(report.contextWindow).toBe(0);
    expect(report.used).toBe(0);
    expect(report.remaining).toBe(0);
    expect(report.usedPercent).toBe(0);
    expect(report.remainingPercent).toBe(0);
  });

  it("estimates a history slice the same way on every host", () => {
    const history = [
      { message: { role: "user", content: "x".repeat(400) } },
      {
        message: { role: "assistant", content: "y".repeat(40) },
        contextItems: [{ content: "z".repeat(80) }],
      },
      { message: { role: "user", content: "x".repeat(400) } },
    ];
    expect(estimateContextHistoryTokens(history)).toBe(100 + 10 + 20 + 100);
    const report = contextUsageFromHistory({
      history,
      contextWindow: 10_000,
    });
    expect(report.conversation).toBe(230);
    expect(report.messageCount).toBe(3);
  });

  it("stores and reads the last request snapshot by session", () => {
    clearContextUsage();
    recordContextUsage("session-a", {
      contextWindow: 100_000,
      systemPrompt: 1_000,
      tools: 2_000,
      conversation: 3_000,
      messageCount: 2,
    });
    expect(getContextUsage("session-a")?.used).toBe(6_000);
    expect(getContextUsage("session-b")).toBeUndefined();
    clearContextUsage();
    expect(getContextUsage("session-a")).toBeUndefined();
  });

  it("evicts the least recently read session when the cache is full", () => {
    clearContextUsage();
    for (let index = 0; index < 64; index += 1) {
      recordContextUsage(`session-${index}`, {
        contextWindow: 100_000,
        conversation: index,
      });
    }
    expect(getContextUsage("session-0")?.used).toBe(0);
    recordContextUsage("session-64", {
      contextWindow: 100_000,
      conversation: 64,
    });
    expect(getContextUsage("session-0")?.used).toBe(0);
    expect(getContextUsage("session-1")).toBeUndefined();
    clearContextUsage();
  });
});
