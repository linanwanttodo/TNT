import { describe, expect, it } from "vitest";

import { deleteFileTool } from "./deleteFile.js";
import { editTool } from "./edit.js";
import { globFilesTool } from "./globFiles.js";
import { repairToolInput } from "./inputRepair.js";
import { listFilesTool } from "./listFiles.js";
import { multiEditTool } from "./multiEdit.js";
import { readFileTool } from "./readFile.js";
import { searchCodeTool } from "./searchCode.js";
import { Tool, ToolParametersSchema } from "./types.js";
import { validateToolCallArgs } from "./validateArgs.js";
import { writeFileTool } from "./writeFile.js";

const call = (name: string, args: Record<string, unknown>) => ({
  id: "call_1",
  name,
  arguments: args,
  argumentsStr: JSON.stringify(args),
  startNotified: false,
});

const demo = (parameters: ToolParametersSchema, run: Tool["run"]): Tool => ({
  name: "Demo",
  displayName: "Demo",
  description: "a tool used only by these assertions",
  parameters,
  isBuiltIn: true,
  interruptible: "never",
  run,
});

function normalized(tool: Tool, args: Record<string, unknown>) {
  const repaired = repairToolInput(args, tool.parameters);
  const nextCall = call(tool.name, repaired.input);
  expect(() => validateToolCallArgs(nextCall, tool)).not.toThrow();
  return repaired;
}

describe("tool argument recovery", () => {
  it("repairs wrong-shaped arguments for Read before validation", () => {
    const repaired = normalized(readFileTool, {
      file_path: "[src/a.ts](src/a.ts)",
      startLine: "10",
      endLine: "20",
    });

    expect(repaired.input).toMatchObject({
      filepath: "src/a.ts",
      start_line: 10,
      end_line: 20,
    });
  });

  it("repairs wrong-shaped arguments for Edit", () => {
    const repaired = normalized(editTool, {
      filePath: "src/a.ts",
      oldText: "before",
      newText: "after",
      replaceAll: "true",
    });

    expect(repaired.input).toEqual({
      file_path: "src/a.ts",
      old_string: "before",
      new_string: "after",
      replace_all: true,
    });
  });

  it("repairs wrong-shaped arguments for Write", () => {
    const repaired = normalized(writeFileTool, {
      filePath: "package.json",
      contents: { name: "demo" },
    });

    expect(repaired.input).toEqual({
      filepath: "package.json",
      content: '{"name":"demo"}',
    });
  });

  it("repairs wrong-shaped arguments for Delete and List", () => {
    const removed = normalized(deleteFileTool, {
      file_path: "tmp/output.txt",
      recursive: 1,
    });
    expect(removed.input).toEqual({
      filepath: "tmp/output.txt",
      recursive: true,
    });

    const listed = normalized(listFilesTool, { directory: ["src"] });
    expect(listed.input).toEqual({ dirpath: "src" });
  });

  it("repairs wrong-shaped arguments for Glob and Search", () => {
    const globbed = normalized(globFilesTool, {
      pattern: ["**/*.ts"],
      headLimit: "25",
    });
    expect(globbed.input).toEqual({ pattern: "**/*.ts", head_limit: 25 });

    const searched = normalized(searchCodeTool, {
      pattern: "createServer",
      filePattern: "*.ts",
      headLimit: "10",
    });
    expect(searched.input).toEqual({
      pattern: "createServer",
      file_pattern: "*.ts",
      head_limit: 10,
    });
  });

  it("repairs nested aliases in MultiEdit", () => {
    const repaired = normalized(multiEditTool, {
      filePath: "src/a.ts",
      edits: [
        {
          oldString: "one",
          newString: "two",
          replaceAll: "1",
        },
      ],
    });

    expect((repaired.input as any).edits).toEqual([
      { old_string: "one", new_string: "two", replace_all: true },
    ]);
  });

  it("executes a tool with arguments that arrived in the wrong shape", async () => {
    const tool = demo(
      {
        type: "object",
        required: ["filepath", "paths", "count"],
        properties: {
          filepath: { type: "string", description: "" },
          paths: { type: "array", description: "", items: { type: "string" } },
          count: { type: "number", description: "" },
          dry_run: { type: "boolean", description: "" },
          options: { type: "object", description: "" },
        },
      },
      async (args) => JSON.stringify(args),
    );

    const repaired = normalized(tool, {
      file_path: "src/a.ts",
      paths: "src/b.ts",
      count: "3",
      dryRun: 0,
      options: '{"follow":true}',
    });

    const result = await tool.run(repaired.input);
    const text = typeof result === "string" ? result : result.content;
    expect(JSON.parse(text)).toEqual({
      filepath: "src/a.ts",
      paths: ["src/b.ts"],
      count: 3,
      dry_run: false,
      options: { follow: true },
    });
  });

  it("names the next step when a shape still cannot be repaired", () => {
    const tool = demo(
      {
        type: "object",
        required: ["filepath"],
        properties: {
          filepath: { type: "string", description: "" },
          count: { type: "number", description: "" },
        },
      },
      async () => "ok",
    );

    expect(() =>
      validateToolCallArgs(call("Demo", { count: "not a number" }), tool),
    ).toThrowError(
      /"filepath": required by this tool and not sent[\s\S]*"count": expected a number, got string[\s\S]*Next step: fix the fields named above/,
    );
  });
});
