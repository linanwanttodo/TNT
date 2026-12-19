import { ToolCallState } from "core";
import { BuiltInToolNames } from "core/tools/builtIn";
import { getGroupSummary, getGroupSummaryParts } from "./utils";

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

  expect(summary).toBe("Ran 1 shell command, edited 2 files +8 -4");
});

test("counts failed actions in the summary", () => {
  const summary = getGroupSummary([
    state(BuiltInToolNames.RunTerminalCommand),
    state(BuiltInToolNames.ReadFile, "errored"),
  ]);

  expect(summary).toBe("Ran 1 shell command, read 1 file · 1 failed");
});

test("merges the thinking duration into the summary line", () => {
  const summary = getGroupSummary(
    [
      state(BuiltInToolNames.ReadFile),
      state(BuiltInToolNames.LSTool),
      state(BuiltInToolNames.RunTerminalCommand),
      state(BuiltInToolNames.RunTerminalCommand, "errored"),
    ],
    [],
    { hasThinking: true, thinkingMs: 216_000 },
  );

  expect(summary).toBe(
    "Thought for 3m 36s, read 1 file, listed 1 directory, ran 2 shell commands · 1 failed",
  );
});

test("exposes the failure count as its own part for colouring", () => {
  const parts = getGroupSummaryParts([
    state(BuiltInToolNames.RunTerminalCommand),
    state(BuiltInToolNames.RunTerminalCommand, "errored"),
  ]);

  expect(parts).toEqual([
    { kind: "category", text: "Ran 2 shell commands" },
    { kind: "failed", text: "1 failed" },
  ]);
});

test("uses present tense with live counts while a call runs", () => {
  const summary = getGroupSummary([
    state(BuiltInToolNames.RunTerminalCommand),
    state(BuiltInToolNames.RunTerminalCommand, "calling"),
  ]);

  expect(summary).toBe("Running 2 shell commands");
});
