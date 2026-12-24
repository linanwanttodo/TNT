import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { loadCustomKeybindings } from "../key/keyBindings.js";
import { createKeyMatchers, defaultKeyMatchers } from "../key/keyMatchers.js";

import type { Key } from "./useKeypress.js";
import { isVoiceToggleKey } from "./voiceShortcut.js";

const key = (overrides: Partial<Key>): Key => ({
  name: "",
  shift: false,
  alt: false,
  ctrl: false,
  cmd: false,
  insertable: false,
  sequence: "",
  ...overrides,
});

describe("voice input shortcut", () => {
  let previousGlobalDir: string | undefined;
  let tempDir: string;

  beforeEach(() => {
    previousGlobalDir = process.env.TNT_GLOBAL_DIR;
    tempDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-voice-keys-"));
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

  it("toggles on Ctrl+Q by default", () => {
    expect(
      isVoiceToggleKey(
        key({ name: "q", ctrl: true, sequence: "\u0011" }),
        defaultKeyMatchers,
      ),
    ).toBe(true);
  });

  it("leaves Ctrl+Space alone by default", () => {
    // Legacy terminals deliver Ctrl+Space as a bare NUL, which the system
    // input method also uses to switch languages.
    expect(
      isVoiceToggleKey(
        key({ name: "space", ctrl: true, sequence: "\u0000" }),
        defaultKeyMatchers,
      ),
    ).toBe(false);
  });

  it("honours a user binding in keybindings.json", async () => {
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

    // Ctrl+Space arrives as a bare NUL in legacy terminals and as a modified
    // space under the Kitty keyboard protocol; both should match.
    expect(
      isVoiceToggleKey(
        key({ name: "`", ctrl: true, sequence: "\u0000" }),
        matchers,
      ),
    ).toBe(true);
    expect(
      isVoiceToggleKey(
        key({ name: "space", ctrl: true, sequence: "\u001b[32;5u" }),
        matchers,
      ),
    ).toBe(true);
    expect(
      isVoiceToggleKey(
        key({ name: "q", ctrl: true, sequence: "\u0011" }),
        matchers,
      ),
    ).toBe(false);
  });
});
