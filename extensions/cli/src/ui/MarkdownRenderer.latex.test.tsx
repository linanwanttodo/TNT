import { render } from "ink-testing-library";
import React from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("core/settings/settingsFiles.js", () => ({
  readSettingsString: () => undefined,
}));

import { resetLatexMathForTests, setLatexMathEnabled } from "./latexMode.js";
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

describe("MarkdownRenderer math", () => {
  beforeEach(() => {
    resetLatexMathForTests();
  });

  afterEach(() => {
    resetLatexMathForTests();
  });

  it("renders a dollar expression as Unicode", () => {
    const frame = frameOf("The energy is $E = mc^2$ exactly.");
    expect(frame).toContain("mc\u00b2");
    expect(frame).not.toContain("$E");
  });

  it("keeps a dollar expression inside a code fence literal", () => {
    const frame = frameOf("```ts\nconst a = $x^2$;\n```");
    expect(frame).toContain("$x^2$");
    expect(frame).not.toContain("x\u00b2");
  });

  it("keeps a dollar expression inside an inline code span literal", () => {
    const frame = frameOf("Write `$x^2$` to mean a square.");
    expect(frame).toContain("$x^2$");
  });

  it("renders a plain inline formula with no LaTeX command", () => {
    const frame = frameOf("So $a + b = c$ holds.");
    expect(frame).toContain("a + b = c");
    expect(frame).not.toContain("$a");
  });

  it("renders a display formula on its own", () => {
    const frame = frameOf("$$a = b$$");
    expect(frame).toContain("a = b");
    expect(frame).not.toContain("$$");
  });

  it("leaves currency alone", () => {
    const frame = frameOf("It costs $5 and $10.");
    expect(frame).toContain("$5 and $10");
  });

  it("hands the text through unchanged when rendering is off", () => {
    setLatexMathEnabled(false);
    const frame = frameOf("The energy is $E = mc^2$ exactly.");
    expect(frame).toContain("$E = mc^2$");
    expect(frame).not.toContain("mc\u00b2");
  });
});
