import {
  classifyEmptyResponse,
  emptyResponseNudge,
  emptyResponseRetryNotice,
  emptyResponseTerminalNotice,
  MAX_EMPTY_RESPONSE_RETRIES,
  REASONING_ONLY_NUDGE,
  TOOL_BLOCKED_NUDGE,
} from "core/stream/emptyResponse.js";
import { describe, expect, it } from "vitest";

describe("classifyEmptyResponse", () => {
  it("treats a reply with text or tool calls as not empty", () => {
    expect(
      classifyEmptyResponse({
        content: "hello",
        toolCallCount: 0,
        finishReason: "stop",
      }),
    ).toEqual({ kind: "not_empty" });
    expect(
      classifyEmptyResponse({
        content: "",
        toolCallCount: 1,
        finishReason: "stop",
      }),
    ).toEqual({ kind: "not_empty" });
  });

  it("leaves max-tokens truncation to the length recovery layer", () => {
    for (const finishReason of ["length", "max_tokens", "max_output_tokens"]) {
      expect(
        classifyEmptyResponse({ content: "", toolCallCount: 0, finishReason }),
      ).toEqual({ kind: "not_empty" });
    }
  });

  it("recognizes a content filter and refuses to retry it", () => {
    for (const finishReason of [
      "content_filter",
      "content-filter",
      "refusal",
      "safety",
    ]) {
      expect(
        classifyEmptyResponse({ content: "", toolCallCount: 0, finishReason }),
      ).toEqual({ kind: "content_filter", retryable: false });
    }
  });

  it("recognizes a reply that only produced reasoning", () => {
    expect(
      classifyEmptyResponse({
        content: "   ",
        reasoning: "thinking...",
        toolCallCount: 0,
        finishReason: "stop",
      }),
    ).toEqual({ kind: "reasoning_only", retryable: true });
  });

  it("recognizes a tool call the provider announced but never delivered", () => {
    expect(
      classifyEmptyResponse({
        content: "",
        toolCallCount: 0,
        finishReason: "tool_calls",
      }),
    ).toEqual({ kind: "tool_blocked", retryable: true });
  });

  it("treats a clean stop with nothing in it as a transient empty reply", () => {
    expect(
      classifyEmptyResponse({
        content: "",
        toolCallCount: 0,
        finishReason: "stop",
      }),
    ).toEqual({ kind: "transient_empty", retryable: true });
  });

  it("treats a stream with no finish reason as a transient empty reply", () => {
    expect(classifyEmptyResponse({ content: "", toolCallCount: 0 })).toEqual({
      kind: "transient_empty",
      retryable: true,
    });
  });

  it("reports an explicit unknown finish reason as unrecoverable", () => {
    expect(
      classifyEmptyResponse({
        content: "",
        toolCallCount: 0,
        finishReason: "mystery",
      }),
    ).toEqual({ kind: "unknown_finish", retryable: false });
  });
});

describe("empty response guidance", () => {
  it("nudges reasoning-only and blocked-tool replies and nothing else", () => {
    expect(emptyResponseNudge("reasoning_only")).toBe(REASONING_ONLY_NUDGE);
    expect(emptyResponseNudge("tool_blocked")).toBe(TOOL_BLOCKED_NUDGE);
    expect(emptyResponseNudge("transient_empty")).toBeUndefined();
    expect(emptyResponseNudge("content_filter")).toBeUndefined();
  });

  it("names the cause in the retry notice", () => {
    expect(
      emptyResponseRetryNotice("reasoning_only", 1, MAX_EMPTY_RESPONSE_RETRIES),
    ).toContain("only reasoning");
    expect(
      emptyResponseRetryNotice(
        "transient_empty",
        2,
        MAX_EMPTY_RESPONSE_RETRIES,
      ),
    ).toContain("2/2");
  });

  it("gives every terminal kind a distinct user-facing notice", () => {
    const kinds = [
      "content_filter",
      "reasoning_only",
      "tool_blocked",
      "transient_empty",
      "unknown_finish",
    ] as const;
    const notices = kinds.map((kind) => emptyResponseTerminalNotice(kind));
    for (const notice of notices) {
      expect(notice.length).toBeGreaterThan(0);
    }
    expect(new Set(notices).size).toBe(kinds.length);
  });
});
