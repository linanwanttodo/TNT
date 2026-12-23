import { render } from "ink-testing-library";
import React from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  resetEditorModeForTests,
  setEditorMode,
} from "../session/editorMode.js";

import { KeypressProvider } from "./contexts/KeypressContext.js";
import { UserInput } from "./UserInput.js";

/**
 * The vim layer inside the real composer. Every case here is a row of the
 * conflict table in the design note: which Escape vim keeps, which one still
 * interrupts, and what typing does when the mode is on versus off.
 */

const mounted: { unmount: () => void }[] = [];

function track(ui: React.ReactElement): ReturnType<typeof render> {
  const tree = render(ui);
  mounted.push(tree);
  return tree;
}

const tick = (ms = 100) => new Promise((resolve) => setTimeout(resolve, ms));

interface ComposerProps {
  isWaitingForResponse?: boolean;
  isCompacting?: boolean;
}

function mountComposer(overrides: ComposerProps = {}) {
  const onSubmit = vi.fn();
  const onInterrupt = vi.fn();
  const onShowEditSelector = vi.fn();
  const tree = track(
    <KeypressProvider>
      <UserInput
        onSubmit={onSubmit}
        inputMode={true}
        disabled={false}
        isWaitingForResponse={overrides.isWaitingForResponse ?? false}
        isCompacting={overrides.isCompacting ?? false}
        onInterrupt={onInterrupt}
        onShowEditSelector={onShowEditSelector}
      />
    </KeypressProvider>,
  );
  return { ...tree, onSubmit, onInterrupt, onShowEditSelector };
}

const ESC = "\u001b";

describe("the composer with vim keys on", () => {
  beforeEach(() => {
    resetEditorModeForTests();
    setEditorMode("vim");
  });

  afterEach(() => {
    for (const tree of mounted) tree.unmount();
    mounted.length = 0;
    resetEditorModeForTests();
    vi.useRealTimers();
  });

  it("starts in insert mode and types exactly as before", async () => {
    const { stdin, lastFrame } = mountComposer();
    stdin.write("hello");
    await tick();
    expect(lastFrame()).toContain("hello");
    expect(lastFrame()).toContain("-- INSERT --");
  });

  it("keeps non-ASCII input intact, the way an IME commit arrives", async () => {
    const { stdin, lastFrame } = mountComposer();
    stdin.write("中文输入");
    await tick();
    expect(lastFrame()).toContain("中文输入");
    expect(lastFrame()).toContain("-- INSERT --");
  });

  it("enters normal mode on Escape and dd clears the line", async () => {
    const { stdin, lastFrame } = mountComposer();
    stdin.write("hello");
    await tick();
    stdin.write(ESC);
    await tick();
    expect(lastFrame()).toContain("-- NORMAL --");

    stdin.write("dd");
    await tick();
    expect(lastFrame()).not.toContain("hello");
    expect(lastFrame()).toContain("-- NORMAL --");
  });

  it("goes back to typing with i and leaves normal mode with the text", async () => {
    const { stdin, lastFrame } = mountComposer();
    stdin.write("one");
    await tick();
    stdin.write(ESC);
    await tick();
    stdin.write("0i");
    await tick();
    stdin.write("two");
    await tick();
    expect(lastFrame()).toContain("-- INSERT --");
    expect(lastFrame()).toContain("twoone");
  });

  it("does not write a slash in normal mode and does not open the palette", async () => {
    const { stdin, lastFrame } = mountComposer();
    stdin.write(ESC);
    await tick();
    stdin.write("/help");
    await tick();
    // The palette would list commands; neither it nor a slash reaches the box.
    expect(lastFrame()).not.toContain("/help");
    expect(lastFrame()).toContain("-- NORMAL --");
  });

  it("keeps j and k off the input history in normal mode", async () => {
    const { stdin, lastFrame, onSubmit } = mountComposer();
    stdin.write("first");
    await tick();
    stdin.write("\r");
    await tick();

    stdin.write(ESC);
    await tick();
    stdin.write("k");
    await tick();
    // A history recall would put "first" back in the composer.
    expect(lastFrame()).not.toContain("first");
    expect(onSubmit).toHaveBeenCalledTimes(1);
  });

  it("still interrupts a running turn from normal mode", async () => {
    const { stdin, onInterrupt, lastFrame } = mountComposer({
      isWaitingForResponse: true,
    });
    stdin.write(ESC);
    await tick();
    expect(onInterrupt).toHaveBeenCalledTimes(1);
    expect(lastFrame()).not.toContain("-- NORMAL --");
  });

  it("still interrupts compaction", async () => {
    const { stdin, onInterrupt, lastFrame } = mountComposer({
      isCompacting: true,
    });
    stdin.write(ESC);
    await tick();
    expect(onInterrupt).toHaveBeenCalledTimes(1);
    expect(lastFrame()).not.toContain("-- NORMAL --");
  });

  it("lets Escape close the slash palette instead of switching modes", async () => {
    const { stdin, lastFrame } = mountComposer();
    stdin.write("/");
    await tick();
    stdin.write(ESC);
    await tick();
    expect(lastFrame()).toContain("-- INSERT --");
  });

  it("does not take Escape away from shell mode", async () => {
    const { stdin, lastFrame, onInterrupt } = mountComposer();
    stdin.write("!");
    await tick();
    stdin.write(ESC);
    await tick();
    expect(onInterrupt).not.toHaveBeenCalled();
    expect(lastFrame()).not.toContain("-- NORMAL --");
  });

  it("does not open the edit selector on a double Escape", async () => {
    const { stdin, onShowEditSelector } = mountComposer();
    stdin.write(ESC + ESC);
    await tick(150);
    expect(onShowEditSelector).not.toHaveBeenCalled();
  });

  it("inserts a pasted block instead of running its characters as commands", async () => {
    const { stdin, lastFrame } = mountComposer();
    stdin.write(ESC);
    await tick();
    expect(lastFrame()).toContain("-- NORMAL --");

    stdin.write("\u001b[200~dd\nx\u001b[201~");
    await tick();
    expect(lastFrame()).toContain("-- INSERT --");
    expect(lastFrame()).toContain("dd");
  });
});

describe("the composer with vim keys off", () => {
  beforeEach(() => {
    resetEditorModeForTests();
    setEditorMode("default");
  });

  afterEach(() => {
    for (const tree of mounted) tree.unmount();
    mounted.length = 0;
    resetEditorModeForTests();
  });

  it("answers vim keys as ordinary typing and shows no mode badge", async () => {
    const { stdin, lastFrame } = mountComposer();
    stdin.write("dd");
    await tick();
    expect(lastFrame()).toContain("dd");
    expect(lastFrame()).not.toContain("-- INSERT --");
    expect(lastFrame()).not.toContain("-- NORMAL --");
  });

  it("keeps the double Escape edit shortcut", async () => {
    const { stdin, onShowEditSelector } = mountComposer();
    stdin.write(ESC + ESC);
    await tick(150);
    expect(onShowEditSelector).toHaveBeenCalledTimes(1);
  });
});
