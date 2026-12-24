import * as fs from "node:fs";
import * as path from "node:path";

import { Text } from "ink";
import { render } from "ink-testing-library";
import React from "react";
import { afterEach, describe, expect, it } from "vitest";

import type { ToolCallState } from "../../../../../core/index.js";
import { BLINK_INTERVAL_MS, blinkVisibleAt } from "../hooks/useBlink.js";
import { claudeFilledDot } from "../symbols.js";
import {
  darkTheme,
  tencentDarkTheme,
  tencentLightTheme,
  ThemeProvider,
} from "../theme/tokens.js";
import { clearClickRegions, dispatchClick } from "../utils/clickRegions.js";

import {
  ToolGroupDisplay,
  ToolItemDisplay,
  toolDotGlyph,
  toolDotIsLive,
  toolDotStyle,
} from "./ToolGroupDisplay.js";
import { ToolResultBlock } from "./ToolResultBlock.js";

const DOT = claudeFilledDot();

function frameOf(element: React.ReactElement): string {
  const tree = render(element);
  const frame = tree.lastFrame() ?? "";
  tree.unmount();
  return frame;
}

function nonEmptyLines(frame: string): string[] {
  return frame.split("\n").filter((line) => line.trim() !== "");
}

afterEach(() => {
  clearClickRegions();
});

function mockToolState(overrides: Partial<ToolCallState> = {}): ToolCallState {
  return {
    toolCallId: "call-1",
    toolCall: {
      id: "call-1",
      type: "function",
      function: { name: "Bash", arguments: '{"command":"echo test"}' },
    },
    status: "done",
    parsedArgs: { command: "echo test" },
    output: [
      {
        id: "out-1",
        name: "Bash Output",
        description: "",
        content: "test output",
      } as never,
    ],
    ...overrides,
  } as ToolCallState;
}

describe("the tool dot state machine", () => {
  it("maps every status to the same Claude dot and its own colour", () => {
    expect(toolDotStyle("generated", darkTheme)).toEqual({
      glyph: DOT,
      color: darkTheme.text.subtle,
      dim: true,
    });
    expect(toolDotStyle("generating", darkTheme)).toEqual({
      glyph: DOT,
      color: darkTheme.text.subtle,
      dim: true,
    });
    expect(toolDotStyle("calling", darkTheme)).toEqual({
      glyph: DOT,
      // The running dot blinks between gray and white; the style carries the
      // off half, the component paints the on half.
      color: darkTheme.text.subtle,
      dim: false,
    });
    expect(toolDotStyle("done", darkTheme)).toEqual({
      glyph: DOT,
      color: darkTheme.status.success,
      dim: false,
    });
    expect(toolDotStyle("errored", darkTheme)).toEqual({
      glyph: DOT,
      color: darkTheme.status.error,
      dim: false,
    });
    expect(toolDotStyle("canceled", darkTheme)).toEqual({
      glyph: DOT,
      color: darkTheme.text.subtle,
      dim: true,
    });
  });

  it("animates only a call that is executing", () => {
    expect(toolDotIsLive("calling")).toBe(true);
    expect(toolDotIsLive("generated")).toBe(false);
    expect(toolDotIsLive("done")).toBe(false);
    expect(toolDotIsLive("errored")).toBe(false);
    expect(toolDotIsLive("canceled")).toBe(false);
  });

  it("keeps the running dot on screen while its colour blinks", () => {
    expect(BLINK_INTERVAL_MS).toBe(600);
    expect(blinkVisibleAt(0)).toBe(true);
    expect(blinkVisibleAt(599)).toBe(true);
    expect(blinkVisibleAt(600)).toBe(false);
    expect(blinkVisibleAt(1199)).toBe(false);
    expect(blinkVisibleAt(1200)).toBe(true);

    const style = toolDotStyle("calling", darkTheme);
    // The glyph never disappears: the alternation is the colour, so the line
    // keeps its shape while a call runs.
    expect(toolDotGlyph(style, true)).toBe(DOT);
    expect(toolDotGlyph(style, false)).toBe(DOT);
  });
});

describe("ToolItemDisplay", () => {
  it("renders a completed call as a dot, the name, and its subject", () => {
    const state = mockToolState({ status: "done" });
    const frame = frameOf(<ToolItemDisplay toolState={state} isFirst={true} />);

    const firstLine = nonEmptyLines(frame)[0] ?? "";
    expect(firstLine.startsWith(`${DOT} $ echo test`)).toBe(true);
  });

  it("renders a running call with the blinking dot", () => {
    const state = mockToolState({ status: "calling" });
    const frame = frameOf(<ToolItemDisplay toolState={state} isFirst={true} />);

    const firstLine = nonEmptyLines(frame)[0] ?? "";
    expect(firstLine.startsWith(`${DOT} $ echo test`)).toBe(true);
  });

  it("renders a queued call with the dim dot", () => {
    const state = mockToolState({ status: "generated" });
    const frame = frameOf(<ToolItemDisplay toolState={state} />);

    const firstLine = nonEmptyLines(frame)[0] ?? "";
    expect(firstLine.startsWith(`${DOT} $ echo test`)).toBe(true);
    expect(toolDotStyle(state.status, darkTheme).dim).toBe(true);
  });

  it("renders a cancelled call with the dim dot", () => {
    const state = mockToolState({ status: "canceled" });
    const frame = frameOf(<ToolItemDisplay toolState={state} />);

    const firstLine = nonEmptyLines(frame)[0] ?? "";
    expect(firstLine.startsWith(`${DOT} $ echo test`)).toBe(true);
    expect(toolDotStyle(state.status, darkTheme).dim).toBe(true);
  });

  it("renders an errored call with its message under the gutter", () => {
    const state = mockToolState({
      status: "errored",
      output: [
        {
          id: "err-1",
          name: "Error",
          description: "",
          content: "command not found",
        } as never,
      ],
    });
    const frame = frameOf(<ToolItemDisplay toolState={state} isFirst={true} />);

    const firstLine = nonEmptyLines(frame)[0] ?? "";
    expect(firstLine.startsWith(`${DOT} $ echo test`)).toBe(true);
    expect(frame).toContain("command not found");
    expect(frame).not.toContain("⎿");
    expect(frame).not.toContain("🔻");
  });

  it("draws the old per-state glyphs nowhere", () => {
    for (const status of ["generated", "calling", "done", "errored"] as const) {
      const frame = frameOf(
        <ToolItemDisplay toolState={mockToolState({ status })} />,
      );
      expect(frame).not.toContain("✓");
      expect(frame).not.toContain("⊗");
      expect(frame).not.toContain("✗");
    }
  });

  it("indents a result below the call without a decorative glyph", () => {
    const state = mockToolState({
      status: "errored",
      output: [
        {
          id: "out",
          name: "Bash",
          description: "",
          content: "line one\nline two\nline three",
        } as never,
      ],
    });

    const resultLines = frameOf(<ToolItemDisplay toolState={state} />)
      .split("\n")
      .filter((line) => /line (one|two|three)/.test(line));

    expect(resultLines).toHaveLength(3);
    expect(resultLines[0]).toMatch(/^ {4}line one/);
    expect(
      resultLines.every(
        (line) => !/[\u23BF\u25BE\u25B8\uD83D\uDD3B]/u.test(line),
      ),
    ).toBe(true);
  });

  it("does not repeat indentation for a nested result", () => {
    const frame = frameOf(
      <ToolResultBlock>
        <Text>outer result</Text>
        <ToolResultBlock>
          <Text>inner result</Text>
        </ToolResultBlock>
      </ToolResultBlock>,
    );

    expect(frame).not.toMatch(/[\u23BF\u25BE\u25B8\uD83D\uDD3B]/u);
    expect(frame).toContain("outer result");
    expect(frame).toContain("inner result");
  });

  it("appends how much work a finished read produced", () => {
    const state = mockToolState({
      status: "done",
      toolCall: {
        id: "call-read",
        type: "function",
        function: { name: "Read", arguments: '{"path":"src/a.ts"}' },
      },
      parsedArgs: { path: "src/a.ts" },
      output: [
        {
          id: "out-read",
          name: "Read",
          description: "",
          content: "line one\nline two\nline three",
        } as never,
      ],
    });

    const frame = frameOf(<ToolItemDisplay toolState={state} />);
    expect(frame).toContain("Read");
    expect(frame).toContain("src/a.ts");
    expect(frame).toContain("· 3 lines");
  });

  it("keeps the tail of the output and says how many rows are folded", () => {
    const output = Array.from(
      { length: 10 },
      (_, index) => `output-line-${index + 1}`,
    ).join("\n");
    const frame = frameOf(
      <ToolItemDisplay
        toolState={mockToolState({
          status: "done",
          output: [
            {
              id: "out",
              name: "Bash",
              description: "",
              content: output,
            } as never,
          ],
        })}
      />,
    );

    // A finished call shows its command row and a count; the output itself is
    // one click away, which is what keeps a long transcript readable.
    expect(frame).not.toContain("output-line-10");
    expect(frame).not.toContain("output-line-1\n");
    expect(frame).toContain("... (10 earlier lines, click to expand)");
  });

  it("expands the folded output when the panel is clicked", async () => {
    const output = Array.from(
      { length: 10 },
      (_, index) => `output-line-${index + 1}`,
    ).join("\n");
    const tree = render(
      <ToolItemDisplay
        toolState={mockToolState({
          status: "done",
          output: [
            {
              id: "out",
              name: "Bash",
              description: "",
              content: output,
            } as never,
          ],
        })}
      />,
    );

    try {
      await new Promise((resolve) => setTimeout(resolve, 20));
      const findHeaderRow = (): number =>
        (tree.lastFrame() ?? "")
          .split("\n")
          .findIndex((line) => line.includes("$ echo test")) + 1;

      // The first paints may land before Ink commits the layout the click
      // regions measure against; retry briefly instead of racing one sleep.
      let handled = false;
      for (let attempt = 0; attempt < 25 && !handled; attempt++) {
        await new Promise((resolve) => setTimeout(resolve, 10));
        handled = dispatchClick(findHeaderRow(), 2);
      }
      expect(handled).toBe(true);
      await new Promise((resolve) => setTimeout(resolve, 20));

      const frame = tree.lastFrame() ?? "";
      expect(frame).toContain("output-line-1");
      expect(frame).toContain("click to collapse");
    } finally {
      tree.unmount();
    }
  });

  it("folds the output again when the call finishes", async () => {
    const output = Array.from(
      { length: 10 },
      (_, index) => `output-line-${index + 1}`,
    ).join("\n");
    const running = mockToolState({
      status: "calling",
      output: [
        { id: "out", name: "Bash", description: "", content: output } as never,
      ],
    });
    const done = { ...running, status: "done" as const };

    const tree = render(<ToolItemDisplay toolState={running} />);
    try {
      await new Promise((resolve) => setTimeout(resolve, 20));
      expect(tree.lastFrame() ?? "").toContain("output-line-1");

      tree.rerender(<ToolItemDisplay toolState={done} />);
      await new Promise((resolve) => setTimeout(resolve, 20));

      const frame = tree.lastFrame() ?? "";
      expect(frame).not.toContain("output-line-10");
      expect(frame).toContain("earlier lines, click to expand");
    } finally {
      tree.unmount();
    }
  });

  it("folds a finished diff without dropping the change count", async () => {
    const diffText = [
      "--- a/src/math.ts",
      "+++ b/src/math.ts",
      "@@ -1,4 +1,4 @@",
      " function add(a, b) {",
      "-  return a - b;",
      "+  return a + b;",
      " }",
      " ",
    ].join("\n");

    const running = mockToolState({
      status: "calling",
      toolCall: {
        id: "call-edit",
        type: "function",
        function: { name: "Edit", arguments: '{"file_path":"src/math.ts"}' },
      },
      parsedArgs: { file_path: "src/math.ts" },
      output: [
        {
          id: "out",
          name: "Edit",
          description: "",
          content: diffText,
        } as never,
      ],
    });
    const done = { ...running, status: "done" as const };

    const tree = render(<ToolItemDisplay toolState={running} />);
    try {
      await new Promise((resolve) => setTimeout(resolve, 20));
      expect(tree.lastFrame() ?? "").toContain("return a + b;");

      tree.rerender(<ToolItemDisplay toolState={done} />);
      await new Promise((resolve) => setTimeout(resolve, 20));

      const frame = tree.lastFrame() ?? "";
      expect(frame).toContain("· +1 -1");
      expect(frame).toContain("click to expand");
    } finally {
      tree.unmount();
    }
  });

  it("uses no emoji in a finished tool panel", () => {
    const state = mockToolState({ status: "done" });
    const frame = frameOf(<ToolItemDisplay toolState={state} />);

    // The leading dot is Claude Code's tool marker (U+23FA), not an emoji;
    // strip it before checking that no decorative pictograph slipped in.
    expect(frame.replaceAll("⏺", "")).not.toMatch(/\p{Extended_Pictographic}/u);
    expect(frame).not.toContain("️");
  });
});

describe("ToolGroupDisplay", () => {
  it("renders empty when states array is empty", () => {
    const frame = frameOf(<ToolGroupDisplay toolStates={[]} />);
    expect(frame).toBe("");
  });

  it("folds multiple finished tool calls into one summary", () => {
    const toolStates: ToolCallState[] = [
      mockToolState({
        toolCallId: "call-1",
        toolCall: {
          id: "call-1",
          type: "function",
          function: { name: "ReadFile", arguments: '{"path":"a.ts"}' },
        },
      }),
      mockToolState({
        toolCallId: "call-2",
        toolCall: {
          id: "call-2",
          type: "function",
          function: { name: "WriteFile", arguments: '{"path":"b.ts"}' },
        },
      }),
    ];

    const frame = frameOf(<ToolGroupDisplay toolStates={toolStates} />);
    expect(frame).toContain("Read 1 file, edited 1 file");
    expect(frame).not.toContain("ReadFile");
    expect(frame).not.toContain("WriteFile");
  });

  it("folds finished calls into the aggregate and keeps live rows aligned", () => {
    const toolStates: ToolCallState[] = [
      mockToolState({
        toolCallId: "call-1",
        toolCall: {
          id: "call-1",
          type: "function",
          function: { name: "ReadFile", arguments: '{"path":"a.ts"}' },
        },
        parsedArgs: { path: "a.ts" },
      }),
      mockToolState({
        toolCallId: "call-2",
        status: "generated",
        toolCall: {
          id: "call-2",
          type: "function",
          function: { name: "WriteFile", arguments: '{"path":"b.ts"}' },
        },
        parsedArgs: { path: "b.ts" },
      }),
      mockToolState({
        toolCallId: "call-3",
        status: "calling",
        toolCall: {
          id: "call-3",
          type: "function",
          function: { name: "SearchCode", arguments: '{"pattern":"x"}' },
        },
        parsedArgs: { pattern: "x" },
      }),
    ];

    const frame = frameOf(<ToolGroupDisplay toolStates={toolStates} />);
    // The finished read folds into the present-tense aggregate line; the
    // queued and running calls keep their own rows underneath it.
    expect(frame).toContain(
      "Reading 1 file, editing 1 file, searching for 1 pattern",
    );
    expect(frame).not.toContain("ReadFile");

    const lines = frame.split("\n");
    const first = lines.find((line) => line.includes("WriteFile")) ?? "";
    const second = lines.find((line) => line.includes("SearchCode")) ?? "";
    expect(first.indexOf("WriteFile")).toBeGreaterThan(0);
    expect(second.indexOf("SearchCode")).toBe(first.indexOf("WriteFile"));
  });

  it("draws one dot per visible call and sits tight between calls", () => {
    const toolStates: ToolCallState[] = [
      mockToolState({ toolCallId: "call-1", status: "generated" }),
      mockToolState({
        toolCallId: "call-2",
        status: "calling",
        toolCall: {
          id: "call-2",
          type: "function",
          function: { name: "Read", arguments: '{"file_path":"a.ts"}' },
        },
      }),
      mockToolState({
        toolCallId: "call-3",
        status: "generated",
        toolCall: {
          id: "call-3",
          type: "function",
          function: { name: "Write", arguments: '{"file_path":"b.ts"}' },
        },
      }),
    ];

    const lines = frameOf(<ToolGroupDisplay toolStates={toolStates} />).split(
      "\n",
    );

    expect(lines.filter((line) => line.includes(DOT))).toHaveLength(3);
    // Consecutive calls sit tight, as in the reference CLI: no blank row is
    // reserved per call.
    expect(lines.filter((line) => line.trim() === "").length).toBe(0);
  });

  it("folds a long run of identical finished calls into one summary row", () => {
    const toolStates: ToolCallState[] = [
      mockToolState({ toolCallId: "call-1" }),
      mockToolState({ toolCallId: "call-2" }),
      mockToolState({ toolCallId: "call-3" }),
    ];
    const frame = frameOf(<ToolGroupDisplay toolStates={toolStates} />);

    expect(frame).toContain("Ran 3 shell commands");
    expect(frame).toContain("click to expand");
    expect(frame.split("\n").filter((line) => line.includes(DOT))).toHaveLength(
      0,
    );
  });

  it("expands every output in a folded mixed-tool group", async () => {
    const toolStates = [
      mockToolState({
        toolCallId: "group-read",
        output: [
          {
            id: "read-out",
            name: "Read",
            description: "",
            content: "read output",
          } as never,
        ],
      }),
      mockToolState({
        toolCallId: "group-bash",
        output: [
          {
            id: "bash-out",
            name: "Bash",
            description: "",
            content: "shell output",
          } as never,
        ],
      }),
    ];
    const tree = render(<ToolGroupDisplay toolStates={toolStates} />);
    try {
      await new Promise((resolve) => setTimeout(resolve, 20));
      expect(tree.lastFrame()).toContain("Ran 2 shell commands");
      let handled = false;
      for (let attempt = 0; attempt < 25 && !handled; attempt++) {
        await new Promise((resolve) => setTimeout(resolve, 10));
        handled = dispatchClick(1, 2);
      }
      expect(handled).toBe(true);
      await new Promise((resolve) => setTimeout(resolve, 20));
      expect(tree.lastFrame()).toContain("read output");
      expect(tree.lastFrame()).toContain("shell output");
    } finally {
      tree.unmount();
    }
  });

  it("renders diff output with dedicated diff view and addition/deletion summary", () => {
    const diffText = `--- a/src/math.ts
+++ b/src/math.ts
@@ -1,3 +1,4 @@
 function add(a, b) {
-  return a - b;
+  // correct logic
+  return a + b;
 }`;
    const state = mockToolState({
      status: "done",
      toolCall: {
        id: "call-edit",
        type: "function",
        function: {
          name: "Edit",
          arguments: '{"file_path":"src/math.ts"}',
        },
      },
      parsedArgs: { file_path: "src/math.ts" },
      output: [
        {
          id: "out-diff",
          name: "Edit",
          description: "",
          content: diffText,
        } as never,
      ],
    });

    const frame = frameOf(<ToolItemDisplay toolState={state} />);
    expect(frame).toContain(DOT);
    expect(frame).toContain("Edit");
    expect(frame).toContain("src/math.ts");
    expect(frame).toContain("· +2 -1");
    expect(frame).toContain("return a + b;");
  });

  it("shows every line of a short output once expanded", () => {
    const output = Array.from(
      { length: 10 },
      (_, index) => `short-row-${index + 1}`,
    ).join("\n");
    const frame = frameOf(
      <ToolItemDisplay
        defaultExpanded={true}
        toolState={mockToolState({
          status: "done",
          output: [
            {
              id: "out-short",
              name: "Bash",
              description: "",
              content: output,
            } as never,
          ],
        })}
      />,
    );

    expect(frame).toContain("short-row-1");
    expect(frame).toContain("short-row-10");
    expect(frame).not.toContain("omitted");
  });

  it("caps an expanded output and points at the saved full text", async () => {
    const command = `echo ${"x".repeat(120)}\necho tail`;
    const output = Array.from(
      { length: 80 },
      (_, index) => `expanded-row-${index + 1}`,
    ).join("\n");
    const tree = render(
      <ToolItemDisplay
        defaultExpanded={true}
        toolState={mockToolState({
          status: "done",
          parsedArgs: { command },
          output: [
            {
              id: "out-long",
              name: "Bash",
              description: "",
              content: output,
            } as never,
          ],
        })}
      />,
    );

    try {
      await new Promise((resolve) => setTimeout(resolve, 20));
      const frame = tree.lastFrame() ?? "";
      expect(frame).toContain("echo tail");
      expect(frame).toContain("expanded-row-1");
      expect(frame).toContain("expanded-row-30");
      expect(frame).not.toContain("expanded-row-31");
      expect(frame).not.toContain("expanded-row-80");
      expect(frame).toContain("50 more lines omitted");
      expect(frame.replace(/\s+/g, " ")).toContain("open it with Read");

      const dir = path.join(
        process.env.TNT_GLOBAL_DIR!,
        "cache",
        "tool-output",
      );
      const saved = fs
        .readdirSync(dir)
        .map((name) => fs.readFileSync(path.join(dir, name), "utf-8"));
      expect(saved.some((text) => text.includes("expanded-row-80"))).toBe(true);
    } finally {
      tree.unmount();
    }
  });

  it("bounds a streaming output without dumping every row", async () => {
    const output = Array.from(
      { length: 500 },
      (_, index) => `stream-row-${index + 1}`,
    ).join("\n");
    const tree = render(
      <ToolItemDisplay
        toolState={mockToolState({
          status: "calling",
          output: [
            {
              id: "out-stream",
              name: "Bash",
              description: "",
              content: output,
            } as never,
          ],
        })}
      />,
    );

    try {
      await new Promise((resolve) => setTimeout(resolve, 20));
      const frame = tree.lastFrame() ?? "";
      expect(frame).toContain("stream-row-1");
      expect(frame).toContain("stream-row-30");
      expect(frame).not.toContain("stream-row-31");
      expect(frame).toContain("470 more lines omitted while the call runs");
      expect(frame).not.toContain("full output saved to");
    } finally {
      tree.unmount();
    }
  });

  it("shows the full arguments when a call carries more than its subject", () => {
    const frame = frameOf(
      <ToolItemDisplay
        defaultExpanded={true}
        toolState={mockToolState({
          status: "done",
          toolCall: {
            id: "call-read",
            type: "function",
            function: {
              name: "Read",
              arguments: '{"file_path":"src/a.ts","limit":5}',
            },
          },
          parsedArgs: { file_path: "src/a.ts", limit: 5 },
        })}
      />,
    );

    expect(frame).toContain('{"file_path":"src/a.ts","limit":5}');
  });

  it("renders diff correctly within Tencent theme provider", () => {
    const diffText = `@@ -1,2 +1,2 @@
-hello
+hello world`;
    const state = mockToolState({
      status: "done",
      toolCall: {
        id: "call-write",
        type: "function",
        function: {
          name: "Write",
          arguments: '{"filepath":"src/index.ts"}',
        },
      },
      parsedArgs: { filepath: "src/index.ts" },
      output: [
        {
          id: "out-write",
          name: "Write",
          description: "",
          content: diffText,
        } as never,
      ],
    });

    const frameDark = frameOf(
      <ThemeProvider theme={tencentDarkTheme}>
        <ToolItemDisplay toolState={state} />
      </ThemeProvider>,
    );
    expect(frameDark).toContain("hello world");

    const frameLight = frameOf(
      <ThemeProvider theme={tencentLightTheme}>
        <ToolItemDisplay toolState={state} />
      </ThemeProvider>,
    );
    expect(frameLight).toContain("hello world");
  });
});

describe("ToolGroupDisplay aggregate line", () => {
  function named(
    id: string,
    name: string,
    status: ToolCallState["status"],
    args: Record<string, unknown>,
  ): ToolCallState {
    return mockToolState({
      toolCallId: id,
      status,
      toolCall: {
        id,
        type: "function",
        function: { name, arguments: JSON.stringify(args) },
      },
      parsedArgs: args,
    });
  }

  it("merges thinking, categories and the failure count into one line", () => {
    const frame = frameOf(
      <ToolGroupDisplay
        toolStates={[
          named("c1", "Read", "done", { file_path: "a.ts" }),
          named("c2", "List", "done", { path: "src" }),
          named("c3", "Bash", "done", { command: "git branch" }),
          named("c4", "Bash", "errored", { command: "git nope" }),
        ]}
        thinking={{
          text: "Check the branches first.",
          hasThinking: true,
          thinkingMs: 216_000,
        }}
      />,
    );
    expect(frame).toContain(
      "Thought for 3m 36s, read 1 file, listed 1 directory, ran 2 shell commands",
    );
    expect(frame).toContain("1 failed");
    // The failed call keeps its row so the reason stays visible; the
    // finished calls and the thought wait behind the fold.
    expect(frame).toContain("git nope");
    expect(frame).not.toContain("git branch");
    expect(frame).not.toContain("Check the branches first.");
  });

  it("counts live calls in present tense while they run", () => {
    const frame = frameOf(
      <ToolGroupDisplay
        toolStates={[
          named("c1", "Search", "done", { pattern: "x" }),
          named("c2", "Bash", "calling", { command: "sleep 1" }),
          named("c3", "Bash", "generated", { command: "echo hi" }),
        ]}
      />,
    );
    expect(frame).toContain(
      "Searching for 1 pattern, running 2 shell commands",
    );
    expect(frame).toContain("sleep 1");
    expect(frame).toContain("echo hi");
  });

  it("keeps a single call as its plain row", () => {
    const frame = frameOf(
      <ToolGroupDisplay
        toolStates={[named("c1", "Bash", "done", { command: "echo one" })]}
      />,
    );
    expect(frame).toContain("echo one");
    expect(frame).not.toContain("Ran 1 shell command");
  });

  it("expands to the thinking text and every call row on click", async () => {
    const tree = render(
      <ToolGroupDisplay
        toolStates={[
          named("c1", "Read", "done", { file_path: "a.ts" }),
          named("c2", "Bash", "done", { command: "git branch" }),
        ]}
        thinking={{
          text: "Check the branches first.",
          hasThinking: true,
          thinkingMs: 65_000,
        }}
      />,
    );
    try {
      await new Promise((resolve) => setTimeout(resolve, 20));
      expect(tree.lastFrame()).toContain("Thought for 1m 5s");
      let handled = false;
      for (let attempt = 0; attempt < 25 && !handled; attempt++) {
        await new Promise((resolve) => setTimeout(resolve, 10));
        handled = dispatchClick(1, 2);
      }
      expect(handled).toBe(true);
      await new Promise((resolve) => setTimeout(resolve, 20));
      expect(tree.lastFrame()).toContain("Check the branches first.");
      expect(tree.lastFrame()).toContain("git branch");
      expect(tree.lastFrame()).toContain("a.ts");
    } finally {
      tree.unmount();
    }
  });

  it("counts interrupted and denied calls apart from failures", () => {
    const frame = frameOf(
      <ToolGroupDisplay
        toolStates={[
          named("c1", "Read", "done", { file_path: "a.ts" }),
          named("c2", "Bash", "errored", { command: "false" }),
          named("c3", "Bash", "canceled", { command: "sleep 10" }),
        ]}
      />,
    );
    expect(frame).toContain("1 failed");
    expect(frame).toContain("1 canceled");
  });
});

describe("ToolGroupDisplay terminal safety", () => {
  const ESC = String.fromCharCode(0x1b);
  const BEL = String.fromCharCode(0x07);

  it("does not pass a control sequence from tool output through", () => {
    const frame = frameOf(
      <ToolGroupDisplay
        toolStates={[
          mockToolState({
            // A failed call keeps its tail on screen, which is what this
            // guard needs to see the sanitized text.
            status: "errored",
            output: [
              {
                id: "out-1",
                name: "Bash Output",
                description: "",
                content: `ran ok${ESC}]0;pwned${BEL} tail`,
              } as never,
            ],
          }),
        ]}
      />,
    );

    expect(frame).not.toContain(`${ESC}]0;`);
    expect(frame).toContain("ran ok");
    expect(frame).toContain("tail");
  });

  it("does not pass a control sequence from the call arguments through", () => {
    const frame = frameOf(
      <ToolGroupDisplay
        toolStates={[
          mockToolState({
            parsedArgs: { command: `echo ${ESC}[?1049h done` },
          }),
        ]}
      />,
    );

    expect(frame).not.toContain(`${ESC}[?1049`);
    expect(frame).toContain("done");
  });
});
