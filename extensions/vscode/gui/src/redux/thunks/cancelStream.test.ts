import { ChatHistoryItem } from "core";
import { BuiltInToolNames } from "core/tools/builtIn";
import { describe, expect, it } from "vitest";
import { runningTerminalToolCallIds } from "./cancelStream";

function itemWith(
  toolCallId: string,
  name: string,
  status: string,
): ChatHistoryItem {
  return {
    message: { role: "assistant", content: "" },
    toolCallStates: [
      {
        toolCallId,
        toolCall: { id: toolCallId, type: "function", function: { name } },
        status,
      },
    ],
  } as unknown as ChatHistoryItem;
}

describe("runningTerminalToolCallIds", () => {
  it("returns terminal commands that are still running", () => {
    const history = [
      itemWith("t1", BuiltInToolNames.RunTerminalCommand, "calling"),
      itemWith("t2", BuiltInToolNames.RunTerminalCommand, "done"),
      itemWith("t3", BuiltInToolNames.ReadFile, "calling"),
    ];

    expect(runningTerminalToolCallIds(history)).toEqual(["t1"]);
  });

  it("ignores history without tool calls", () => {
    expect(
      runningTerminalToolCallIds([
        { message: { role: "user", content: "hi" } } as ChatHistoryItem,
      ]),
    ).toEqual([]);
  });
});
