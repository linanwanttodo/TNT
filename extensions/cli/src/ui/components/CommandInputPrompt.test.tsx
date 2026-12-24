import { render } from "ink-testing-library";
import React from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { CommandInputPrompt } from "./CommandInputPrompt.js";

const mounted: { unmount: () => void }[] = [];

function track(ui: React.ReactElement): ReturnType<typeof render> {
  const tree = render(ui);
  mounted.push(tree);
  return tree;
}

afterEach(() => {
  for (const tree of mounted) tree.unmount();
  mounted.length = 0;
});

async function settle(): Promise<void> {
  await new Promise((resolve) => setTimeout(resolve, 60));
}

const ENTER = "\r";
const ESC = "\x1b";
const BACKSPACE = "\x7f";

function renderPrompt(
  overrides: Partial<React.ComponentProps<typeof CommandInputPrompt>> = {},
) {
  const onAnswer = vi.fn();
  const onCancel = vi.fn();
  const tree = track(
    <CommandInputPrompt
      request={{
        requestId: "input-1",
        prompt: "Proceed? [Y/n]",
        masked: false,
        command: "apt upgrade",
      }}
      onAnswer={onAnswer}
      onCancel={onCancel}
      {...overrides}
    />,
  );
  return { tree, onAnswer, onCancel };
}

describe("the command input prompt", () => {
  it("shows the command's prompt and sends the typed line on Enter", async () => {
    const { tree, onAnswer } = renderPrompt();
    await settle();

    expect(tree.lastFrame()).toContain("Proceed? [Y/n]");
    expect(tree.lastFrame()).toContain("apt upgrade");

    tree.stdin.write("y");
    await settle();
    expect(tree.lastFrame()).toContain("y");

    tree.stdin.write(ENTER);
    await settle();
    expect(onAnswer).toHaveBeenCalledWith("input-1", "y");
  });

  it("masks a secret prompt without showing the typed characters", async () => {
    const { tree, onAnswer } = renderPrompt({
      request: {
        requestId: "input-2",
        prompt: "[sudo] password for lin:",
        masked: true,
      },
    });
    await settle();

    tree.stdin.write("hunter2");
    await settle();
    const frame = tree.lastFrame();
    expect(frame).not.toContain("hunter2");
    expect(frame).toContain("\u2022\u2022\u2022\u2022\u2022\u2022\u2022");
    expect(frame).toContain("never shown to the agent");

    tree.stdin.write(ENTER);
    await settle();
    expect(onAnswer).toHaveBeenCalledWith("input-2", "hunter2");
  });

  it("deletes the last character with Backspace", async () => {
    const { tree, onAnswer } = renderPrompt();
    await settle();

    tree.stdin.write("yes");
    await settle();
    tree.stdin.write(BACKSPACE);
    await settle();
    tree.stdin.write(ENTER);
    await settle();

    expect(onAnswer).toHaveBeenCalledWith("input-1", "ye");
  });

  it("cancels with Esc instead of sending an answer", async () => {
    const { tree, onAnswer, onCancel } = renderPrompt();
    await settle();

    tree.stdin.write("partial");
    await settle();
    tree.stdin.write(ESC);
    await settle();

    expect(onCancel).toHaveBeenCalledWith("input-1");
    expect(onAnswer).not.toHaveBeenCalled();
  });

  it("submits an empty line for a prompt that offers a default", async () => {
    const { tree, onAnswer } = renderPrompt();
    await settle();

    tree.stdin.write(ENTER);
    await settle();

    expect(onAnswer).toHaveBeenCalledWith("input-1", "");
  });
});
