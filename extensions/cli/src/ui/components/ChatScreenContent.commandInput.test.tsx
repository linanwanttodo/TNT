import { Text } from "ink";
import { render } from "ink-testing-library";
import React from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("../UserInput.js", () => ({
  UserInput: () => <Text>NORMAL_INPUT</Text>,
}));

import { ChatScreenContent } from "./ChatScreenContent.js";

const mounted: { unmount: () => void }[] = [];

afterEach(() => {
  for (const tree of mounted) tree.unmount();
  mounted.length = 0;
});

function track(ui: React.ReactElement): ReturnType<typeof render> {
  const tree = render(ui);
  mounted.push(tree);
  return tree;
}

async function settle(): Promise<void> {
  await new Promise((resolve) => setTimeout(resolve, 60));
}

function props(overrides: Record<string, unknown> = {}) {
  return {
    activePermissionRequest: null,
    activeQuizQuestion: null,
    activeCommandInput: null,
    handleToolPermissionResponse: vi.fn(),
    handleQuizAnswer: vi.fn(),
    handleCommandInputAnswer: vi.fn(),
    handleCommandInputCancel: vi.fn(),
    handleUserMessage: vi.fn(),
    isWaitingForResponse: true,
    isCompacting: false,
    inputMode: true,
    handleInterrupt: vi.fn(),
    wasInterrupted: false,
    handleFileAttached: vi.fn(),
    isInputDisabled: false,
    isRemoteMode: false,
    ...overrides,
  };
}

describe("the composer's command input state", () => {
  it("replaces the normal composer with the waiting command's prompt", async () => {
    const handleCommandInputAnswer = vi.fn();
    const tree = track(
      <ChatScreenContent
        {...props({
          activeCommandInput: {
            requestId: "input-1",
            prompt: "Proceed? [Y/n]",
            masked: false,
          },
          handleCommandInputAnswer,
        })}
      />,
    );
    await settle();

    expect(tree.lastFrame()).toContain("Proceed? [Y/n]");
    expect(tree.lastFrame()).not.toContain("NORMAL_INPUT");

    tree.stdin.write("y");
    await settle();
    tree.stdin.write("\r");
    await settle();
    expect(handleCommandInputAnswer).toHaveBeenCalledWith("input-1", "y");
  });

  it("returns to the normal composer once no prompt is waiting", async () => {
    const tree = track(<ChatScreenContent {...props()} />);
    await settle();

    expect(tree.lastFrame()).toContain("NORMAL_INPUT");
  });
});
