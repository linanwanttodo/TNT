import type { ChatHistoryItem } from "core/index.js";
import {
  appendLengthContinuation,
  classifyLengthFinish,
  createLengthRecoveryState,
  isLengthFinishReason,
  LENGTH_CONTINUATION_INSTRUCTION,
  LENGTH_TOOL_VOID_RESULT,
  MAX_LENGTH_TEXT_CONTINUATIONS,
  MAX_LENGTH_TOOL_RETRIES,
  voidTruncatedToolCalls,
} from "core/stream/lengthRecovery.js";
import { describe, expect, it, vi } from "vitest";

vi.mock("core/engine/context.js", () => ({
  registerDefaultEngineServices: () => {},
  engineServices: () => ({
    chatHistory: { isReady: () => false },
  }),
}));

describe("classifyLengthFinish", () => {
  it("ignores a clean finish", () => {
    const state = createLengthRecoveryState();
    expect(
      classifyLengthFinish({ finishReason: "stop", toolCallCount: 0, state }),
    ).toEqual({ kind: "none" });
    expect(classifyLengthFinish({ toolCallCount: 2, state })).toEqual({
      kind: "none",
    });
  });

  it("continues truncated text up to the bound, then reports exhaustion", () => {
    const state = createLengthRecoveryState();
    for (let i = 0; i < MAX_LENGTH_TEXT_CONTINUATIONS; i++) {
      expect(
        classifyLengthFinish({
          finishReason: "length",
          toolCallCount: 0,
          state,
        }),
      ).toEqual({ kind: "continue_text", attempt: i + 1 });
      state.textContinuations += 1;
    }
    expect(
      classifyLengthFinish({ finishReason: "length", toolCallCount: 0, state }),
    ).toEqual({ kind: "exhausted", withToolCalls: false });
  });

  it("voids truncated tool calls up to the bound, then reports exhaustion", () => {
    const state = createLengthRecoveryState();
    for (let i = 0; i < MAX_LENGTH_TOOL_RETRIES; i++) {
      expect(
        classifyLengthFinish({
          finishReason: "length",
          toolCallCount: 1,
          state,
        }),
      ).toEqual({ kind: "void_tool_calls", attempt: i + 1 });
      state.toolRetries += 1;
    }
    expect(
      classifyLengthFinish({ finishReason: "length", toolCallCount: 1, state }),
    ).toEqual({ kind: "exhausted", withToolCalls: true });
  });
});

describe("isLengthFinishReason", () => {
  it("recognizes the finish reasons providers use for a truncated reply", () => {
    expect(isLengthFinishReason("length")).toBe(true);
    expect(isLengthFinishReason("max_tokens")).toBe(true);
    expect(isLengthFinishReason("max_output_tokens")).toBe(true);
    expect(isLengthFinishReason("stop")).toBe(false);
    expect(isLengthFinishReason(undefined)).toBe(false);
  });

  it("continues a reply truncated with a non-OpenAI finish reason", () => {
    const state = createLengthRecoveryState();
    expect(
      classifyLengthFinish({
        finishReason: "max_tokens",
        toolCallCount: 0,
        state,
      }),
    ).toEqual({ kind: "continue_text", attempt: 1 });
  });
});

describe("voidTruncatedToolCalls", () => {
  it("records the calls with a synthetic failure instead of executing them", () => {
    const history: ChatHistoryItem[] = [
      { message: { role: "user", content: "edit the file" }, contextItems: [] },
    ];
    const result = voidTruncatedToolCalls({
      toolCalls: [
        {
          id: "call-1",
          name: "Edit",
          arguments: {},
          argumentsStr: '{"file_path": "/tmp/x", "new_str": "truncat',
        } as any,
      ],
      chatHistory: history,
      content: "Editing now",
    });

    expect(result).toHaveLength(2);
    const assistant = result[1];
    expect(assistant.message.role).toBe("assistant");
    expect(assistant.toolCallStates).toHaveLength(1);
    expect(assistant.toolCallStates?.[0].status).toBe("errored");
    expect(assistant.toolCallStates?.[0].output?.[0].content).toBe(
      LENGTH_TOOL_VOID_RESULT,
    );
    // The truncated argument text survives so the model sees where it cut off.
    expect(
      (assistant.message as any).toolCalls[0].function.arguments,
    ).toContain("truncat");
  });
});

describe("appendLengthContinuation", () => {
  it("appends the synthetic continue instruction as a user message", () => {
    const history: ChatHistoryItem[] = [
      { message: { role: "assistant", content: "partial" }, contextItems: [] },
    ];
    const result = appendLengthContinuation(history);
    expect(result).toHaveLength(2);
    expect(result[1].message).toEqual({
      role: "user",
      content: LENGTH_CONTINUATION_INSTRUCTION,
    });
  });
});
