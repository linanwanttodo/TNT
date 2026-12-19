import { describe, expect, it } from "vitest";

import {
  aggregateToolCalls,
  categorizeToolName,
  formatThinkingDuration,
  formatToolAggregate,
  formatToolAggregateParts,
  segmentToolEntries,
  type AggregatableToolCall,
  type ToolSegmentEntry,
} from "./toolAggregation";

function call(name: string, status = "done"): AggregatableToolCall {
  return { status, toolCall: { function: { name } } };
}

function calls(name: string, count: number, status = "done") {
  return Array.from({ length: count }, () => call(name, status));
}

describe("categorizeToolName", () => {
  it("covers the core snake_case names", () => {
    expect(categorizeToolName("read_file")).toBe("read");
    expect(categorizeToolName("read_file_range")).toBe("read");
    expect(categorizeToolName("ls")).toBe("list");
    expect(categorizeToolName("grep_search")).toBe("search");
    expect(categorizeToolName("file_glob_search")).toBe("search");
    expect(categorizeToolName("run_terminal_command")).toBe("shell");
    expect(categorizeToolName("single_find_and_replace")).toBe("edit");
    expect(categorizeToolName("create_new_file")).toBe("edit");
  });

  it("covers the CLI PascalCase names", () => {
    expect(categorizeToolName("Read")).toBe("read");
    expect(categorizeToolName("List")).toBe("list");
    expect(categorizeToolName("Search")).toBe("search");
    expect(categorizeToolName("Glob")).toBe("search");
    expect(categorizeToolName("Bash")).toBe("shell");
    expect(categorizeToolName("Edit")).toBe("edit");
    expect(categorizeToolName("Write")).toBe("edit");
    expect(categorizeToolName("ApplyPatch")).toBe("edit");
  });

  it("falls back to other for MCP and unknown tools", () => {
    expect(categorizeToolName("mcp__server__do_thing")).toBe("other");
    expect(categorizeToolName("Subagent")).toBe("other");
    expect(categorizeToolName(undefined)).toBe("other");
    expect(categorizeToolName("")).toBe("other");
  });
});

describe("aggregateToolCalls", () => {
  it("counts categories in first-appearance order with failures", () => {
    const aggregate = aggregateToolCalls([
      call("read_file"),
      call("ls"),
      ...calls("run_terminal_command", 19),
      call("run_terminal_command", "errored"),
    ]);
    expect(aggregate.total).toBe(22);
    expect(aggregate.failed).toBe(1);
    expect(aggregate.active).toBe(0);
    expect(aggregate.categories).toEqual([
      { category: "read", count: 1, failed: 0 },
      { category: "list", count: 1, failed: 0 },
      { category: "shell", count: 20, failed: 1 },
    ]);
  });

  it("counts active and canceled calls separately", () => {
    const aggregate = aggregateToolCalls([
      call("Bash", "calling"),
      call("Bash", "generated"),
      call("Read", "generating"),
      call("Read", "canceled"),
      call("Read", "done"),
    ]);
    expect(aggregate.active).toBe(3);
    expect(aggregate.canceled).toBe(1);
    expect(aggregate.failed).toBe(0);
  });
});

describe("formatToolAggregate", () => {
  it("matches the reference line: thinking, categories, failure tail", () => {
    const aggregate = aggregateToolCalls([
      call("read_file"),
      call("ls"),
      ...calls("run_terminal_command", 19),
      call("run_terminal_command", "errored"),
    ]);
    expect(
      formatToolAggregate(aggregate, {
        hasThinking: true,
        thinkingMs: 3 * 60_000 + 36_000,
      }),
    ).toBe(
      "Thought for 3m 36s, read 1 file, listed 1 directory, ran 20 shell commands · 1 failed",
    );
  });

  it("phrases a search run without thinking", () => {
    const aggregate = aggregateToolCalls([
      call("grep_search"),
      ...calls("Bash", 8),
    ]);
    expect(
      formatToolAggregate(aggregate, {
        hasThinking: true,
        thinkingMs: 2 * 60_000 + 11_000,
      }),
    ).toBe("Thought for 2m 11s, searched for 1 pattern, ran 8 shell commands");
    expect(formatToolAggregate(aggregate)).toBe(
      "Searched for 1 pattern, ran 8 shell commands",
    );
  });

  it("uses present tense while calls are still active", () => {
    const aggregate = aggregateToolCalls([
      ...calls("Bash", 3),
      call("Bash", "calling"),
      call("Read", "generating"),
    ]);
    expect(formatToolAggregate(aggregate)).toBe(
      "Running 4 shell commands, reading 1 file",
    );
  });

  it("keeps the failure count as its own part for colouring", () => {
    const parts = formatToolAggregateParts(
      aggregateToolCalls([call("Bash"), call("Bash", "errored")]),
    );
    expect(parts).toEqual([
      { kind: "category", text: "Ran 2 shell commands" },
      { kind: "failed", text: "1 failed" },
    ]);
  });

  it("labels unknown-duration thinking without inventing a time", () => {
    const aggregate = aggregateToolCalls([call("Read")]);
    expect(formatToolAggregate(aggregate, { hasThinking: true })).toBe(
      "Thought, read 1 file",
    );
    expect(
      formatToolAggregate(aggregate, {
        thinkingActive: true,
        thinkingMs: 4200,
      }),
    ).toBe("Thinking for 4.2s, read 1 file");
  });

  it("phrases other tools, qualified only when mixed", () => {
    expect(formatToolAggregate(aggregateToolCalls(calls("Fetch", 2)))).toBe(
      "Called 2 tools",
    );
    expect(
      formatToolAggregate(
        aggregateToolCalls([call("Read"), ...calls("Fetch", 2)]),
      ),
    ).toBe("Read 1 file, called 2 other tools");
  });

  it("formats in Chinese", () => {
    const aggregate = aggregateToolCalls([
      call("read_file"),
      ...calls("Bash", 2),
      call("Bash", "errored"),
    ]);
    expect(
      formatToolAggregate(aggregate, {
        locale: "zh",
        hasThinking: true,
        thinkingMs: 65_000,
      }),
    ).toBe("思考了 1分5秒，读取了 1 个文件，运行了 3 条命令 · 1 个失败");
  });
});

describe("formatThinkingDuration", () => {
  it("formats seconds, minutes and hours", () => {
    expect(formatThinkingDuration(3200)).toBe("3.2s");
    expect(formatThinkingDuration(45_000)).toBe("45s");
    expect(formatThinkingDuration(216_000)).toBe("3m 36s");
    expect(formatThinkingDuration(3_720_000)).toBe("1h 2m");
    expect(formatThinkingDuration(216_000, "zh")).toBe("3分36秒");
  });
});

function entry(partial: Partial<ToolSegmentEntry>): ToolSegmentEntry {
  return {
    role: "assistant",
    hasText: false,
    hasThinking: false,
    toolCount: 0,
    ...partial,
  };
}

describe("segmentToolEntries", () => {
  it("merges a thinking block and consecutive tool steps into one segment", () => {
    const blocks = segmentToolEntries([
      entry({ role: "user", hasText: true }),
      entry({ hasText: true }),
      entry({ hasThinking: true, thinkingMs: 216_000, toolCount: 2 }),
      entry({ role: "tool" }),
      entry({ toolCount: 20 }),
      entry({ role: "tool" }),
      entry({ hasText: true }),
    ]);
    expect(blocks).toEqual([
      { type: "entry", index: 0 },
      { type: "entry", index: 1 },
      {
        type: "segment",
        indexes: [2, 3, 4, 5],
        hasThinking: true,
        thinkingMs: 216_000,
        thinkingStartAt: null,
        toolCount: 22,
      },
      { type: "entry", index: 6 },
    ]);
  });

  it("splits when assistant text interrupts the run", () => {
    const blocks = segmentToolEntries([
      entry({ toolCount: 3 }),
      entry({ toolCount: 2 }),
      entry({ hasText: true }),
      entry({ toolCount: 1 }),
      entry({ toolCount: 4 }),
    ]);
    expect(blocks.map((block) => block.type)).toEqual([
      "segment",
      "entry",
      "segment",
    ]);
  });

  it("splits when a fresh thinking block interrupts the run", () => {
    const blocks = segmentToolEntries([
      entry({ hasThinking: true, thinkingMs: 1000, toolCount: 5 }),
      entry({ toolCount: 2 }),
      entry({ hasThinking: true, thinkingMs: 2000, toolCount: 1 }),
      entry({ toolCount: 3 }),
    ]);
    expect(blocks).toEqual([
      {
        type: "segment",
        indexes: [0, 1],
        hasThinking: true,
        thinkingMs: 1000,
        thinkingStartAt: null,
        toolCount: 7,
      },
      {
        type: "segment",
        indexes: [2, 3],
        hasThinking: true,
        thinkingMs: 2000,
        thinkingStartAt: null,
        toolCount: 4,
      },
    ]);
  });

  it("absorbs a standalone thinking entry ahead of tool steps", () => {
    const blocks = segmentToolEntries([
      entry({ role: "thinking", hasThinking: true }),
      entry({ toolCount: 2 }),
      entry({ toolCount: 1 }),
    ]);
    expect(blocks).toEqual([
      {
        type: "segment",
        indexes: [0, 1, 2],
        hasThinking: true,
        thinkingMs: null,
        thinkingStartAt: null,
        toolCount: 3,
      },
    ]);
  });

  it("leaves a lone tool step and a lone thinking block as entries", () => {
    expect(segmentToolEntries([entry({ toolCount: 4 })])).toEqual([
      { type: "entry", index: 0 },
    ]);
    expect(
      segmentToolEntries([entry({ hasThinking: true, toolCount: 4 })]),
    ).toEqual([{ type: "entry", index: 0 }]);
    expect(
      segmentToolEntries([entry({ role: "thinking", hasThinking: true })]),
    ).toEqual([{ type: "entry", index: 0 }]);
  });

  it("does not absorb a step that carries visible text", () => {
    const blocks = segmentToolEntries([
      entry({ toolCount: 2 }),
      entry({ hasText: true, toolCount: 3 }),
      entry({ toolCount: 2 }),
      entry({ toolCount: 2 }),
    ]);
    expect(blocks.map((block) => block.type)).toEqual([
      "entry",
      "entry",
      "segment",
    ]);
  });

  it("carries a live thinking start through the segment", () => {
    const blocks = segmentToolEntries([
      entry({ hasThinking: true, thinkingStartAt: 1234, toolCount: 1 }),
      entry({ toolCount: 1 }),
    ]);
    expect(blocks[0]).toMatchObject({
      type: "segment",
      thinkingStartAt: 1234,
      thinkingMs: null,
    });
  });
});
