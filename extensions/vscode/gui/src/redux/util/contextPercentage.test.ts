import type { ChatHistoryItem } from "core";
import { describe, expect, it } from "vitest";
import { computeContextPercentage } from "./contextPercentage";

function item(
  role: string,
  content: string,
  extra: Record<string, unknown> = {},
): ChatHistoryItem {
  return {
    message: { role, content, ...extra },
    contextItems: [],
  } as unknown as ChatHistoryItem;
}

describe("computeContextPercentage", () => {
  it("anchors on the provider's prompt tokens plus completion and tail", () => {
    const history = [
      item("user", "hello"),
      item("assistant", "hi", {
        usage: { promptTokens: 40_000, completionTokens: 1_000 },
      }),
      // 4000 chars of tool output appended since the measured request.
      item("tool", "x".repeat(4000)),
    ];
    // (40000 + 1000 + 1000) / 100000
    expect(computeContextPercentage(history, 100_000)).toBeCloseTo(0.42);
  });

  it("ignores usage from before the latest compaction summary", () => {
    const history = [
      item("user", "old"),
      item("assistant", "old reply", {
        usage: { promptTokens: 90_000, completionTokens: 500 },
      }),
      {
        message: { role: "assistant", content: "summary text" },
        contextItems: [],
        conversationSummary: "summary text",
      } as unknown as ChatHistoryItem,
      item("user", "y".repeat(400)),
    ];
    // Only the summary (12 chars) and the new user message (400) count.
    const percentage = computeContextPercentage(history, 100_000);
    expect(percentage).toBeCloseTo((3 + 100) / 100_000);
  });

  it("estimates from history when no usage was reported", () => {
    const history = [item("user", "x".repeat(40_000))];
    expect(computeContextPercentage(history, 100_000)).toBeCloseTo(0.1);
  });

  it("returns undefined without a known window", () => {
    const history = [item("user", "hello")];
    expect(computeContextPercentage(history, undefined)).toBeUndefined();
    expect(computeContextPercentage(history, 0)).toBeUndefined();
  });

  it("clamps to a full window and reports empty history as zero", () => {
    const history = [
      item("assistant", "hi", {
        usage: { promptTokens: 200_000, completionTokens: 10 },
      }),
    ];
    expect(computeContextPercentage(history, 100_000)).toBe(1);
    expect(computeContextPercentage([], 100_000)).toBe(0);
  });
});
