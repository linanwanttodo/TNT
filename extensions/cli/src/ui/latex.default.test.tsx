import { render } from "ink-testing-library";
import React from "react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { MemoizedMessage } from "./components/MemoizedMessage.js";
import { resetLatexMathForTests } from "./latexMode.js";
import { MarkdownRenderer } from "./MarkdownRenderer.js";

const ANSI = /\x1b\[[0-9;]*m/g;
const plain = (frame: string) => frame.replace(ANSI, "");

function frameOf(content: string): string {
  const { lastFrame, unmount } = render(
    React.createElement(MarkdownRenderer, { content }),
  );
  const frame = plain(lastFrame() ?? "");
  unmount();
  return frame;
}

function streamingItem(content: string, isStreaming: boolean) {
  return {
    message: { role: "assistant", content, isStreaming },
    toolCallStates: [],
  } as never;
}

describe("LaTeX math with no saved setting", () => {
  beforeEach(() => {
    resetLatexMathForTests();
  });

  afterEach(() => {
    resetLatexMathForTests();
  });

  it("renders a dollar expression without any command", () => {
    const frame = frameOf("The count is $n + 1$ here.");
    expect(frame).toContain("n + 1");
    expect(frame).not.toContain("$n");
  });

  it("renders the expression as the streaming answer completes", () => {
    const view = render(
      React.createElement(MemoizedMessage, {
        item: streamingItem("We have $n =", true),
        index: 0,
      }),
    );
    expect(plain(view.lastFrame() ?? "")).toContain("$n =");

    view.rerender(
      React.createElement(MemoizedMessage, {
        item: streamingItem("We have $n = 2$ items.", false),
        index: 0,
      }),
    );
    const frame = plain(view.lastFrame() ?? "");
    expect(frame).toContain("n = 2");
    expect(frame).not.toContain("$n");
    view.unmount();
  });
});
