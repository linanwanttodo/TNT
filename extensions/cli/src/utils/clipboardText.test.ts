import { mkdtempSync, readFileSync, rmSync, statSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";

import { afterEach, describe, expect, it } from "vitest";

import {
  OSC52_MAX_PAYLOAD,
  copyText,
  nativeClipboardCommands,
  nativeClipboardReadCommands,
  osc52Sequence,
  readClipboardText,
} from "./clipboardText.js";

const OCS52 = (text: string) =>
  `\x1b]52;c;${Buffer.from(text, "utf8").toString("base64")}\x07`;

const directories: string[] = [];

function fallbackDirectory(): string {
  const directory = mkdtempSync(path.join(tmpdir(), "tnt-copy-test-"));
  directories.push(directory);
  return directory;
}

afterEach(() => {
  for (const directory of directories.splice(0)) {
    rmSync(directory, { recursive: true, force: true });
  }
});

describe("OSC 52", () => {
  it("encodes the text the way the terminal expects", () => {
    expect(osc52Sequence("hello", {})).toBe(OCS52("hello"));
    expect(osc52Sequence("选择\n复制", {})).toBe(OCS52("选择\n复制"));
  });

  it("wraps the request for tmux and screen", () => {
    expect(osc52Sequence("hi", { TMUX: "/tmp/tmux-0" })).toBe(
      `\x1bPtmux;\x1b${OCS52("hi").replaceAll("\x1b", "\x1b\x1b")}\x1b\\`,
    );
    expect(osc52Sequence("hi", { STY: "1234.pts-0" })).toBe(
      `\x1bP${OCS52("hi")}\x1b\\`,
    );
  });

  it("refuses text past the size a terminal accepts", () => {
    const fits = "a".repeat(Math.floor(OSC52_MAX_PAYLOAD * 0.7));
    expect(osc52Sequence(fits, {})).toBeDefined();
    const tooLong = "a".repeat(OSC52_MAX_PAYLOAD);
    expect(osc52Sequence(tooLong, {})).toBeUndefined();
  });
});

describe("native clipboard commands", () => {
  it("picks the helper for the platform", () => {
    expect(nativeClipboardCommands({}, "darwin")).toEqual([
      { command: "pbcopy", args: [] },
    ]);
    expect(nativeClipboardCommands({}, "win32")).toEqual([
      { command: "clip", args: [] },
    ]);
  });

  it("prefers the Wayland helper, then X11", () => {
    const both = nativeClipboardCommands(
      { WAYLAND_DISPLAY: "wayland-0", DISPLAY: ":0" },
      "linux",
    );
    expect(both[0]?.command).toBe("wl-copy");
    expect(both.map((entry) => entry.command)).toContain("xclip");

    const x11 = nativeClipboardCommands({ DISPLAY: ":0" }, "linux");
    expect(x11[0]).toEqual({
      command: "xclip",
      args: ["-selection", "clipboard"],
    });

    const headless = nativeClipboardCommands({}, "linux");
    expect(headless.map((entry) => entry.command)).toEqual(["xsel"]);
  });
});

describe("copyText", () => {
  it("writes OSC 52 and reports the native helper that took the text", async () => {
    const written: string[] = [];
    const outcome = await copyText("hello", {
      env: {},
      platform: "linux",
      write: (data) => written.push(data),
      run: async (command) => command.command === "xsel",
      fallbackDirectory: fallbackDirectory(),
    });

    expect(written).toEqual([OCS52("hello")]);
    expect(outcome).toEqual({ channels: ["osc52", "native"] });
  });

  it("still copies on a machine with no clipboard helper at all", async () => {
    const written: string[] = [];
    const outcome = await copyText("hello", {
      env: {},
      platform: "linux",
      write: (data) => written.push(data),
      run: async () => false,
      fallbackDirectory: fallbackDirectory(),
    });

    expect(written).toEqual([OCS52("hello")]);
    expect(outcome.channels).toEqual(["osc52"]);
  });

  it("honours TNT_OSC_CLIPBOARD=0 and falls back to the platform clipboard", async () => {
    const written: string[] = [];
    const outcome = await copyText("hello", {
      env: { TNT_OSC_CLIPBOARD: "0", DISPLAY: ":0" },
      platform: "linux",
      write: (data) => written.push(data),
      run: async () => true,
      fallbackDirectory: fallbackDirectory(),
    });

    expect(written).toEqual([]);
    expect(outcome).toEqual({ channels: ["native"] });
  });

  it("writes a file when neither channel answers", async () => {
    const directory = fallbackDirectory();
    const outcome = await copyText("line one\nline two", {
      env: { TNT_OSC_CLIPBOARD: "0" },
      platform: "linux",
      write: () => {},
      run: async () => false,
      fallbackDirectory: directory,
    });

    expect(outcome.channels).toEqual(["file"]);
    expect(outcome.file?.startsWith(directory)).toBe(true);
    expect(readFileSync(outcome.file!, "utf8")).toBe("line one\nline two");
  });

  it("writes the fallback file private and with unique names", async () => {
    const outcome = await copyText("secret", {
      env: { TNT_OSC_CLIPBOARD: "0" },
      platform: "linux",
      write: () => {},
      run: async () => false,
      fallbackDirectory: fallbackDirectory(),
    });
    const second = await copyText("secret", {
      env: { TNT_OSC_CLIPBOARD: "0" },
      platform: "linux",
      write: () => {},
      run: async () => false,
      fallbackDirectory: fallbackDirectory(),
    });

    if (process.platform !== "win32") {
      expect(statSync(outcome.file!).mode & 0o777).toBe(0o600);
    }
    expect(outcome.file).not.toBe(second.file);
  });

  it("skips OSC 52 for text it cannot carry and reports the file", async () => {
    const written: string[] = [];
    const huge = "a".repeat(OSC52_MAX_PAYLOAD);
    const outcome = await copyText(huge, {
      env: {},
      platform: "linux",
      write: (data) => written.push(data),
      run: async () => false,
      fallbackDirectory: fallbackDirectory(),
    });

    expect(written).toEqual([]);
    expect(outcome.channels).toEqual(["file"]);
  });
});

describe("native clipboard reads", () => {
  it("picks the reader for each platform", () => {
    expect(nativeClipboardReadCommands({}, "darwin")[0]).toEqual({
      command: "pbpaste",
      args: [],
    });
    expect(nativeClipboardReadCommands({}, "win32")[0]?.command).toBe(
      "powershell",
    );
    const linux = nativeClipboardReadCommands(
      { WAYLAND_DISPLAY: "wayland-0", DISPLAY: ":0" },
      "linux",
    );
    expect(linux.map((entry) => entry.command)).toEqual([
      "wl-paste",
      "xclip",
      "xsel",
    ]);
  });

  it("returns the first non-empty clipboard answer", async () => {
    const seen: string[] = [];
    const text = await readClipboardText({
      env: { WAYLAND_DISPLAY: "wayland-0" },
      platform: "linux",
      run: async (command) => {
        seen.push(command.command);
        return command.command === "wl-paste" ? null : "pasted text";
      },
    });
    expect(text).toBe("pasted text");
    expect(seen).toEqual(["wl-paste", "xsel"]);
  });

  it("reports null when no helper answers", async () => {
    const text = await readClipboardText({
      env: {},
      platform: "linux",
      run: async () => null,
    });
    expect(text).toBeNull();
  });
});
