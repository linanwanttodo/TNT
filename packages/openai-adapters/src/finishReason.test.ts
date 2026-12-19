import { describe, expect, it } from "vitest";

import {
  chatChunk,
  chatChunkFromDelta,
  finishReasonFromProvider,
} from "./util.js";
import { convertVercelStreamPart } from "./vercelStreamConverter.js";

/**
 * `length` is the only signal that a reply was cut off at the output cap.
 * Adapters that rewrote it to "stop" - or stamped "stop" on every delta -
 * made truncated answers indistinguishable from finished ones.
 */
describe("finishReasonFromProvider", () => {
  it("maps each provider's truncation vocabulary to length", () => {
    for (const raw of [
      "length",
      "max_tokens", // Anthropic, Bedrock
      "MAX_TOKENS", // Gemini, Cohere
    ]) {
      expect(finishReasonFromProvider(raw)).toBe("length");
    }
  });

  it("maps tool and filter endings, and refuses to invent a finish", () => {
    expect(finishReasonFromProvider("tool_use")).toBe("tool_calls");
    expect(finishReasonFromProvider("tool-calls")).toBe("tool_calls");
    expect(finishReasonFromProvider("content-filter")).toBe("content_filter");
    expect(finishReasonFromProvider("SAFETY")).toBe("content_filter");
    expect(finishReasonFromProvider("end_turn")).toBe("stop");
    expect(finishReasonFromProvider("end_turn", true)).toBe("tool_calls");
    expect(finishReasonFromProvider(undefined)).toBeNull();
    expect(finishReasonFromProvider("something_new")).toBeNull();
  });
});

describe("streaming chunk builders", () => {
  it("leave finish_reason null on deltas instead of stamping stop", () => {
    expect(
      chatChunk({ content: "hi", model: "m" }).choices[0].finish_reason,
    ).toBeNull();
    expect(
      chatChunkFromDelta({ delta: { content: "hi" }, model: "m" }).choices[0]
        .finish_reason,
    ).toBeNull();
    expect(
      chatChunk({ content: null, model: "m", finish_reason: "length" })
        .choices[0].finish_reason,
    ).toBe("length");
  });
});

describe("convertVercelStreamPart finish", () => {
  it("carries the finish reason instead of dropping it with the usage", () => {
    const converted = convertVercelStreamPart(
      {
        type: "finish",
        finishReason: "length",
        totalUsage: { inputTokens: 10, outputTokens: 5 },
      },
      { model: "m" },
    );
    expect(converted?.choices[0].finish_reason).toBe("length");
    expect(converted?.usage?.total_tokens).toBe(15);
  });
});
