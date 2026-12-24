import { describe, expect, it } from "vitest";

import { processToolCallDelta } from "./chunkProcessing.js";
import type { ToolCallDelta } from "./streamChatResponse.types.js";

describe("processToolCallDelta", () => {
  it("reports each argument fragment with the accumulated JSON text", () => {
    const toolCalls = new Map<string, any>();
    const indexToId = new Map<number, string>();
    const deltas: ToolCallDelta[] = [];

    processToolCallDelta(
      {
        index: 0,
        id: "call-1",
        function: { name: "Write", arguments: '{"filepath":"a.ts"' },
      },
      toolCalls,
      indexToId,
    );
    processToolCallDelta(
      { index: 0, function: { arguments: ',"content":"hi"}' } },
      toolCalls,
      indexToId,
    );

    expect(toolCalls.get("call-1").argumentsStr).toBe(
      '{"filepath":"a.ts","content":"hi"}',
    );
    expect(deltas).toEqual([]);

    processToolCallDelta(
      {
        index: 0,
        id: "call-2",
        function: { name: "Edit", arguments: '{"file_path":"a.ts"' },
      },
      toolCalls,
      indexToId,
      { onToolCallDelta: (delta) => deltas.push(delta) },
    );
    processToolCallDelta(
      { index: 0, function: { arguments: ',"old_string":"x"}' } },
      toolCalls,
      indexToId,
      { onToolCallDelta: (delta) => deltas.push(delta) },
    );

    expect(deltas).toEqual([
      {
        toolCallId: "call-2",
        toolName: "Edit",
        argumentsStr: '{"file_path":"a.ts"',
        fragment: '{"file_path":"a.ts"',
      },
      {
        toolCallId: "call-2",
        toolName: "Edit",
        argumentsStr: '{"file_path":"a.ts","old_string":"x"}',
        fragment: ',"old_string":"x"}',
      },
    ]);
  });

  it("does not fire the callback for providers without a tool-call delta", () => {
    const deltas: ToolCallDelta[] = [];
    processToolCallDelta(
      { index: 0, id: "call-1", function: { name: "Read", arguments: "{}" } },
      new Map(),
      new Map(),
      { onToolCallDelta: (delta) => deltas.push(delta) },
    );
    expect(deltas).toHaveLength(1);
    expect(deltas[0].argumentsStr).toBe("{}");
  });
});
