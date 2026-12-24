import { render } from "ink-testing-library";
import React from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { getComposerSelectionChannel } from "../selection/composerChannel.js";
import { darkTheme, ThemeProvider } from "../theme/tokens.js";
import type { MouseEvent } from "../utils/mouse.js";

import type { TextBuffer } from "./text-buffer.js";
import { useTextBuffer } from "./text-buffer.js";
import { TextInput } from "./TextInput.js";

const copyText = vi.hoisted(() => vi.fn());
const readClipboardText = vi.hoisted(() => vi.fn());
vi.mock("../../utils/clipboardText.js", () => ({
  copyText,
  readClipboardText,
  readClipboardImage: vi.fn(),
  clipboardHasImage: vi.fn(),
}));

function Harness({
  initialText,
  allowMouseSelection = true,
  status,
  onReady,
}: {
  initialText: string;
  allowMouseSelection?: boolean;
  status: (message: string) => void;
  onReady: (buffer: TextBuffer) => void;
}) {
  const buffer = useTextBuffer({
    initialText,
    viewport: { width: 20, height: 4 },
    singleLine: false,
  });
  onReady(buffer);
  return (
    <ThemeProvider theme={darkTheme}>
      <TextInput
        buffer={buffer}
        focus
        allowMouseSelection={allowMouseSelection}
        onStatusMessage={status}
      />
    </ThemeProvider>
  );
}

const mouse = (
  name: MouseEvent["name"],
  row: number,
  col: number,
): MouseEvent => ({
  name,
  row,
  col,
  ctrl: false,
  meta: false,
  shift: false,
});

const settle = () => new Promise((resolve) => setTimeout(resolve, 30));

async function mount(initialText: string, allowMouseSelection = true) {
  let buffer: TextBuffer | undefined;
  const status: string[] = [];
  const instance = render(
    <Harness
      initialText={initialText}
      allowMouseSelection={allowMouseSelection}
      status={(message) => status.push(message)}
      onReady={(next) => {
        buffer = next;
      }}
    />,
  );
  await settle();
  const channel = getComposerSelectionChannel();
  if (!channel || !buffer) throw new Error("composer channel did not mount");
  return {
    instance,
    channel,
    get buffer() {
      return buffer as TextBuffer;
    },
    status,
  };
}

beforeEach(() => {
  copyText.mockReset();
  copyText.mockResolvedValue({ channels: ["osc52"] });
  readClipboardText.mockReset();
  readClipboardText.mockResolvedValue("pasted");
  delete process.env.TNT_COPY_ON_SELECT;
});

afterEach(() => {
  delete process.env.TNT_COPY_ON_SELECT;
});

describe("composer mouse selection", () => {
  it("drag-selects the input and copies the range", async () => {
    const harness = await mount("abcdef");
    try {
      expect(harness.channel.hitTest(1, 1)).toBe(true);
      harness.channel.handleMouse(mouse("left-press", 1, 1));
      harness.channel.handleMouse(mouse("left-drag", 1, 4));
      harness.channel.handleMouse(mouse("left-release", 1, 4));
      await settle();

      expect(copyText).toHaveBeenCalledTimes(1);
      expect(copyText.mock.calls[0]![0]).toBe("abc");
      expect(harness.status).toEqual(["copied 1 line"]);
      expect(harness.channel.hasSelection()).toBe(false);
    } finally {
      harness.instance.unmount();
    }
  });

  it("keeps the selection when copy-on-select is off and clears on a click", async () => {
    process.env.TNT_COPY_ON_SELECT = "0";
    const harness = await mount("abcdef");
    try {
      harness.channel.handleMouse(mouse("left-press", 1, 1));
      harness.channel.handleMouse(mouse("left-drag", 1, 4));
      harness.channel.handleMouse(mouse("left-release", 1, 4));
      await settle();
      expect(copyText).not.toHaveBeenCalled();
      expect(harness.channel.hasSelection()).toBe(true);

      harness.channel.handleMouse(mouse("left-press", 1, 6));
      harness.channel.handleMouse(mouse("left-release", 1, 6));
      await settle();
      expect(harness.channel.hasSelection()).toBe(false);
    } finally {
      harness.instance.unmount();
    }
  });

  it("selects a word on double click", async () => {
    process.env.TNT_COPY_ON_SELECT = "0";
    const harness = await mount("hello world");
    try {
      harness.channel.handleMouse(mouse("left-press", 1, 8));
      harness.channel.handleMouse(mouse("left-release", 1, 8));
      harness.channel.handleMouse(mouse("left-press", 1, 8));
      harness.channel.handleMouse(mouse("left-release", 1, 8));
      await settle();
      expect(harness.channel.hasSelection()).toBe(true);

      harness.channel.copySelection();
      await settle();
      expect(copyText).toHaveBeenCalledTimes(1);
      expect(copyText.mock.calls[0]![0]).toBe("world");
    } finally {
      harness.instance.unmount();
    }
  });

  it("does not take over mouse selection in vim normal mode", async () => {
    process.env.TNT_COPY_ON_SELECT = "0";
    const harness = await mount("abcdef", false);
    try {
      harness.channel.handleMouse(mouse("left-press", 1, 1));
      harness.channel.handleMouse(mouse("left-drag", 1, 5));
      harness.channel.handleMouse(mouse("left-release", 1, 5));
      await settle();
      expect(harness.channel.hasSelection()).toBe(false);
    } finally {
      harness.instance.unmount();
    }
  });

  it("pastes clipboard text at the caret", async () => {
    const harness = await mount("ab");
    try {
      harness.channel.pasteClipboard();
      await settle();
      expect(harness.buffer.text).toBe("pastedab");
      expect(harness.status).toEqual([]);
    } finally {
      harness.instance.unmount();
    }
  });

  it("replaces the selection when pasting", async () => {
    process.env.TNT_COPY_ON_SELECT = "0";
    const harness = await mount("abcdef");
    try {
      harness.channel.handleMouse(mouse("left-press", 1, 1));
      harness.channel.handleMouse(mouse("left-drag", 1, 4));
      harness.channel.handleMouse(mouse("left-release", 1, 4));
      await settle();
      harness.channel.pasteClipboard();
      await settle();
      expect(harness.buffer.text).toBe("pasteddef");
    } finally {
      harness.instance.unmount();
    }
  });
});
