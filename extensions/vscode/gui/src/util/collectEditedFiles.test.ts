import { ChatHistoryItem, ToolCallState } from "core";
import { BuiltInToolNames } from "core/tools/builtIn";
import { describe, expect, it } from "vitest";
import { collectEditedFiles } from "./collectEditedFiles";

function toolCall(
  name: string,
  parsedArgs: Record<string, unknown>,
  status: ToolCallState["status"] = "done",
): ToolCallState {
  return {
    toolCallId: `${name}-${Math.random()}`,
    toolCall: { id: "1", type: "function", function: { name } },
    status,
    parsedArgs,
  } as ToolCallState;
}

function turn(states: ToolCallState[]): ChatHistoryItem[] {
  return [
    {
      message: { role: "user", content: "do it" },
      contextItems: [],
    },
    {
      message: { role: "assistant", content: "done" },
      contextItems: [],
      toolCallStates: states,
    },
  ];
}

describe("collectEditedFiles", () => {
  it("returns nothing when the turn has no tool calls", () => {
    expect(collectEditedFiles(turn([]))).toEqual([]);
  });

  it("counts added and removed lines for a single find and replace", () => {
    const files = collectEditedFiles(
      turn([
        toolCall(BuiltInToolNames.SingleFindAndReplace, {
          filepath: "src/app.ts",
          old_string: "const a = 1;\nconst b = 2;\n",
          new_string: "const a = 10;\nconst b = 2;\nconst c = 3;\n",
        }),
      ]),
    );

    expect(files).toHaveLength(1);
    expect(files[0]).toMatchObject({
      path: "src/app.ts",
      added: 2,
      removed: 1,
    });
  });

  it("sums every edit in a multi edit call", () => {
    const files = collectEditedFiles(
      turn([
        toolCall(BuiltInToolNames.MultiEdit, {
          filepath: "src/app.ts",
          edits: [
            { old_string: "one", new_string: "two" },
            { old_string: "three", new_string: "four\nfive" },
          ],
        }),
      ]),
    );

    expect(files[0]).toMatchObject({
      path: "src/app.ts",
      added: 3,
      removed: 2,
    });
  });

  it("counts a created file as additions only", () => {
    const files = collectEditedFiles(
      turn([
        toolCall(BuiltInToolNames.CreateNewFile, {
          filepath: "src/new.ts",
          contents: "line one\nline two\n",
        }),
      ]),
    );

    expect(files[0]).toMatchObject({
      path: "src/new.ts",
      added: 2,
      removed: 0,
    });
  });

  it("ignores unfinished tool calls and tools that do not edit files", () => {
    const files = collectEditedFiles(
      turn([
        toolCall(
          BuiltInToolNames.SingleFindAndReplace,
          {
            filepath: "src/app.ts",
            old_string: "a",
            new_string: "b",
          },
          "generating",
        ),
        toolCall(BuiltInToolNames.ReadFile, { filepath: "src/app.ts" }),
      ]),
    );

    expect(files).toEqual([]);
  });

  it("merges repeated edits to the same file in first-seen order", () => {
    const files = collectEditedFiles(
      turn([
        toolCall(BuiltInToolNames.SingleFindAndReplace, {
          filepath: "src/b.ts",
          old_string: "a",
          new_string: "b",
        }),
        toolCall(BuiltInToolNames.SingleFindAndReplace, {
          filepath: "src/a.ts",
          old_string: "a",
          new_string: "b",
        }),
        toolCall(BuiltInToolNames.SingleFindAndReplace, {
          filepath: "src/b.ts",
          old_string: "c",
          new_string: "d",
        }),
      ]),
    );

    expect(files.map((file) => file.path)).toEqual(["src/b.ts", "src/a.ts"]);
    expect(files[0]).toMatchObject({ added: 2, removed: 2 });
  });

  it("reports the totals across every edited file", () => {
    const files = collectEditedFiles(
      turn([
        toolCall(BuiltInToolNames.SingleFindAndReplace, {
          filepath: "src/a.ts",
          old_string: "a",
          new_string: "b\nc",
        }),
        toolCall(BuiltInToolNames.SingleFindAndReplace, {
          filepath: "src/b.ts",
          old_string: "x\ny",
          new_string: "z",
        }),
      ]),
    );

    expect(files.reduce((sum, file) => sum + file.added, 0)).toBe(3);
    expect(files.reduce((sum, file) => sum + file.removed, 0)).toBe(3);
  });
});
