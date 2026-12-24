import { getLocale, setLocale } from "core/i18n/index.js";
import type { ToolCallState } from "core/index.js";
import { afterAll, beforeAll, describe, expect, it } from "vitest";

import { looksLikeDiff } from "./diff.js";
import {
  describeToolCall,
  MAX_OUTPUT_LINES,
  renderToolCard,
} from "./toolHtml.js";

function state(overrides: Partial<ToolCallState> = {}): ToolCallState {
  return {
    toolCallId: "call-1",
    toolCall: {
      id: "call-1",
      type: "function",
      function: { name: "Bash", arguments: '{"command":"ls"}' },
    },
    status: "done",
    parsedArgs: { command: "ls -la" },
    output: [{ content: "a\nb", name: "output", description: "" }],
    ...overrides,
  } as ToolCallState;
}

const lines = (count: number): string =>
  Array.from({ length: count }, (_value, index) => `line ${index + 1}`).join(
    "\n",
  );

describe("tool cards", () => {
  const originalLocale = getLocale();

  beforeAll(() => {
    setLocale("en");
  });

  afterAll(() => {
    setLocale(originalLocale);
  });

  it("describes a call by its most specific argument", () => {
    expect(describeToolCall({ command: "ls -la", path: "/x/y" })).toBe(
      "ls -la",
    );
    expect(describeToolCall({ path: "/work/tnt/a.ts" }, "/work/tnt")).toBe(
      "a.ts",
    );
    expect(describeToolCall({})).toBe("");
    expect(describeToolCall(null)).toBe("");
  });

  it("puts input and output behind their own disclosures", () => {
    const html = renderToolCard(state());
    expect(html).toContain("<details><summary>Input</summary>");
    expect(html).toContain("<details><summary>Output</summary>");
    expect(html).toContain('<span class="tool-name">Bash</span>');
    expect(html).toContain('<span class="tool-arg">ls -la</span>');
  });

  it("marks a failed call and keeps its border", () => {
    const html = renderToolCard(
      state({
        status: "errored",
        output: [
          { content: "exit 1: not found", name: "output", description: "" },
        ],
      }),
    );
    expect(html).toContain('class="tool errored"');
    expect(html).toContain('<span class="badge error">failed</span>');
    expect(html).toContain("exit 1: not found");
  });

  it("marks a canceled and an unfinished call", () => {
    expect(renderToolCard(state({ status: "canceled" }))).toContain("canceled");
    expect(renderToolCard(state({ status: "calling" }))).toContain(
      "unfinished",
    );
  });

  it("folds output past the limit and counts the hidden lines", () => {
    const total = MAX_OUTPUT_LINES + 30;
    const html = renderToolCard(
      state({
        output: [{ content: lines(total), name: "output", description: "" }],
      }),
    );
    expect(html).toContain("truncated 30 lines");
    expect(html).toContain("Show the remaining 30 lines");
    expect(html).toContain("line 1\n");
    expect(html).toContain("line 121");
    // Nothing is dropped: the folded tail is still in the document.
    expect(html).toContain(`line ${total}`);
  });

  it("keeps a short output unfolded", () => {
    const html = renderToolCard(
      state({
        output: [{ content: lines(5), name: "output", description: "" }],
      }),
    );
    expect(html).not.toContain("truncated");
    expect(html).toContain("line 5");
  });

  it("colours a diff output instead of painting it as plain text", () => {
    const diff = "@@ -1,1 +1,1 @@\n-old\n+new";
    const html = renderToolCard(
      state({ output: [{ content: diff, name: "output", description: "" }] }),
    );
    expect(looksLikeDiff(diff)).toBe(true);
    expect(html).toContain('<span class="diff-del">-old</span>');
    expect(html).toContain('<span class="diff-add">+new</span>');
  });

  it("renders terminal colour and escapes output markup", () => {
    const html = renderToolCard(
      state({
        output: [
          {
            content: "\u001b[31mred\u001b[0m <b>x</b>",
            name: "output",
            description: "",
          },
        ],
      }),
    );
    expect(html).toContain('<span style="color:#cd3131">red</span>');
    expect(html).toContain("&lt;b&gt;x&lt;/b&gt;");
  });

  it("folds the calls a composite tool made on its own behalf", () => {
    const html = renderToolCard(
      state({
        childToolCallStates: [
          state({ toolCallId: "child-1", parsedArgs: { command: "one" } }),
          state({ toolCallId: "child-2", parsedArgs: { command: "two" } }),
        ],
      }),
    );
    expect(html).toContain("Nested calls (2)");
    expect(html).toContain('<span class="tool-arg">one</span>');
    expect(html).toContain('<span class="tool-arg">two</span>');
  });

  it("shows the arguments of a call that never ran, and no output", () => {
    const html = renderToolCard(
      state({ status: "generated", parsedArgs: {}, output: [] }),
    );
    expect(html).toContain("<details><summary>Input</summary>");
    expect(html).toContain("&quot;ls&quot;");
    expect(html).not.toContain("Output");
    expect(html).toContain("unfinished");
  });
});
