import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import {
  formatToolError,
  inlineToolResultMaxChars,
  spillNote,
  spillToolOutput,
} from "./toolOutput.js";

describe("formatToolError", () => {
  it("names what failed, why, and the next step", () => {
    expect(
      formatToolError({
        what: "the thing failed",
        why: "because of this",
        nextStep: "do that instead",
      }),
    ).toBe(
      "Error: the thing failed\nWhy: because of this\nNext step: do that instead",
    );
  });

  it("omits the parts it was not given", () => {
    expect(formatToolError({ what: "only this" })).toBe("Error: only this");
  });
});

describe("spillToolOutput", () => {
  let dir: string;
  const previousGlobalDir = process.env.TNT_GLOBAL_DIR;

  beforeEach(() => {
    dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-spill-"));
    process.env.TNT_GLOBAL_DIR = dir;
  });

  afterEach(() => {
    if (previousGlobalDir === undefined) {
      delete process.env.TNT_GLOBAL_DIR;
    } else {
      process.env.TNT_GLOBAL_DIR = previousGlobalDir;
    }
    fs.rmSync(dir, { recursive: true, force: true });
  });

  it("writes the full output under the global dir's tool-output folder", () => {
    const spillPath = spillToolOutput("Bash", "full output here");

    expect(spillPath).toBeDefined();
    expect(spillPath).toContain(path.join(dir, "tool-output"));
    expect(fs.readFileSync(spillPath!, "utf-8")).toBe("full output here");
  });

  it("prunes to the newest spills so the folder cannot grow without bound", () => {
    for (let i = 0; i < 55; i++) {
      spillToolOutput("Bash", `output ${i}`);
    }
    const files = fs.readdirSync(path.join(dir, "tool-output"));
    expect(files.length).toBeLessThanOrEqual(50);
  });

  it("spillNote names the omission and the file holding the rest", () => {
    const note = spillNote({
      toolName: "Search",
      fullContent: "x".repeat(100),
      omittedDescription: "90 of 100 characters were omitted",
    });
    expect(note).toContain("[Output truncated: 90 of 100");
    expect(note).toContain("saved to");
    expect(note).toContain(path.join(dir, "tool-output"));
  });
});

describe("inlineToolResultMaxChars", () => {
  const previous = process.env.TNT_MAX_TOOL_RESULT_CHARS;

  afterEach(() => {
    if (previous === undefined) {
      delete process.env.TNT_MAX_TOOL_RESULT_CHARS;
    } else {
      process.env.TNT_MAX_TOOL_RESULT_CHARS = previous;
    }
  });

  it("defaults to the session's 25k inline budget", () => {
    delete process.env.TNT_MAX_TOOL_RESULT_CHARS;
    expect(inlineToolResultMaxChars()).toBe(25_000);
  });

  it("follows the same env var the stream layer reads", () => {
    process.env.TNT_MAX_TOOL_RESULT_CHARS = "4000";
    expect(inlineToolResultMaxChars()).toBe(4000);
  });
});
