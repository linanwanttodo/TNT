import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";

import { render } from "ink-testing-library";
import React from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { pressUntil, tick } from "../../test-utils/renderPress.js";
import { services } from "../services/index.js";

import { KeypressProvider } from "./contexts/KeypressContext.js";
import { KeyMatchersProvider, useKeyMatchers } from "./hooks/useKeyMatchers.js";
import { loadCustomKeybindings } from "./key/keyBindings.js";
import { createKeyMatchers } from "./key/keyMatchers.js";
import { UserInput } from "./UserInput.js";

vi.mock("../voice/recorder.js", () => {
  class FakeVoiceRecorder {
    start() {
      return { error: undefined };
    }
    readLevel() {
      return 0.25;
    }
    async stop() {
      return new Uint8Array(0);
    }
  }
  return { VoiceRecorderProcess: FakeVoiceRecorder };
});

const renderComposer = () =>
  render(
    <KeypressProvider>
      <UserInput
        onSubmit={vi.fn()}
        inputMode={true}
        isWaitingForResponse={false}
        assistant={{} as any}
      />
    </KeypressProvider>,
  );

const renderComposerWithMatchers = (
  matchers: ReturnType<typeof useKeyMatchers>,
  config: Awaited<ReturnType<typeof loadCustomKeybindings>>["config"],
) =>
  render(
    <KeypressProvider>
      <KeyMatchersProvider value={matchers} config={config}>
        <UserInput
          onSubmit={vi.fn()}
          inputMode={true}
          isWaitingForResponse={false}
          assistant={{} as any}
        />
      </KeyMatchersProvider>
    </KeypressProvider>,
  );

describe("composer voice input shortcut", () => {
  let previousGlobalDir: string | undefined;
  let tempDir: string;

  beforeEach(async () => {
    await services.toolPermissions.doInitialize({ mode: "default" });
    previousGlobalDir = process.env.TNT_GLOBAL_DIR;
    tempDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-voice-ui-"));
    process.env.TNT_GLOBAL_DIR = tempDir;
  });

  afterEach(() => {
    if (previousGlobalDir === undefined) {
      delete process.env.TNT_GLOBAL_DIR;
    } else {
      process.env.TNT_GLOBAL_DIR = previousGlobalDir;
    }
    fs.rmSync(tempDir, { recursive: true, force: true });
  });

  it("starts recording on Ctrl+Q and cancels with Esc", async () => {
    const tree = renderComposer();
    try {
      const frame = await pressUntil(tree, "\u0011", (text) =>
        text.includes("recording"),
      );
      expect(frame).toContain("Ctrl+Q stop");

      const idle = await pressUntil(
        tree,
        "\u001b",
        (text) => !text.includes("recording"),
      );
      expect(idle).not.toContain("recording");
    } finally {
      tree.unmount();
    }
  });

  it("does not claim Ctrl+Space or swallow typed input by default", async () => {
    const tree = renderComposer();
    try {
      tree.stdin.write("\u0000");
      await tick(250);
      expect(tree.lastFrame() ?? "").not.toContain("recording");

      tree.stdin.write("hello");
      await pressUntil(tree, "hello", (text) => text.includes("hello"));
    } finally {
      tree.unmount();
    }
  });

  it("uses a keybindings.json override for voice input", async () => {
    fs.writeFileSync(
      path.join(tempDir, "keybindings.json"),
      JSON.stringify([
        { command: "app.voiceModePTT", key: "ctrl+space" },
        { command: "-app.voiceModePTT", key: "ctrl+q" },
      ]),
    );
    const { config, errors } = await loadCustomKeybindings();
    expect(errors).toEqual([]);
    const matchers = createKeyMatchers(config);
    const tree = renderComposerWithMatchers(matchers, config);
    try {
      const frame = await pressUntil(tree, "\u0000", (text) =>
        text.includes("recording"),
      );
      expect(frame).toContain("Ctrl+Space stop");
      await pressUntil(tree, "\u001b", (text) => !text.includes("recording"));

      tree.stdin.write("\u0011");
      await tick(250);
      expect(tree.lastFrame() ?? "").not.toContain("recording");
    } finally {
      tree.unmount();
    }
  });
});
