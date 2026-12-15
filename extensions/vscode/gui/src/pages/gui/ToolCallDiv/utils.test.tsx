import { ToolCallState } from "core";
import { BuiltInToolNames } from "core/tools/builtIn";
import { getGroupSummary } from "./utils";

function state(
  name: string,
  status: ToolCallState["status"] = "done",
): ToolCallState {
  return {
    toolCallId: `${name}-${status}`,
    toolCall: {
      id: `${name}-${status}`,
      type: "function",
      function: { name, arguments: "{}" },
    },
    status,
    parsedArgs: {},
  } as ToolCallState;
}

test("summarizes commands, edits and diff totals in one line", () => {
  const summary = getGroupSummary(
    [
      state(BuiltInToolNames.RunTerminalCommand),
      state(BuiltInToolNames.SingleFindAndReplace),
      state(BuiltInToolNames.MultiEdit),
    ],
    [
      {
        path: "a.ts",
        added: 6,
        removed: 3,
        diff: [],
      },
      {
        path: "b.css",
        added: 2,
        removed: 1,
        diff: [],
      },
    ],
  );

  expect(summary).toBe("Ran a command and edited 2 files +8 -4");
});

test("counts failed actions in the summary", () => {
  const summary = getGroupSummary([
    state(BuiltInToolNames.RunTerminalCommand),
    state(BuiltInToolNames.ReadFile, "errored"),
  ]);

  expect(summary).toBe("Ran a command and read a file, 1 failed");
});
