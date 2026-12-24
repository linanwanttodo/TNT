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
    expect(spillPath).toContain(path.join(dir, "cache", "tool-output"));
    expect(fs.readFileSync(spillPath!, "utf-8")).toBe("full output here");
  });

  it("prunes old spills past the cap but never a just-referenced one", () => {
    const spillDir = path.join(dir, "cache", "tool-output");
    const paths: string[] = [];
    for (let i = 0; i < 55; i++) {
      paths.push(spillToolOutput("Bash", `output ${i}`)!);
    }
    // All 55 are younger than the prune protection window: a burst must
    // not delete files the model was just told to read.
    expect(fs.readdirSync(spillDir)).toHaveLength(55);
    for (const file of paths) {
      expect(fs.existsSync(file)).toBe(true);
    }

    // Age them past the window; the next spill prunes back to the cap
    // and the file it just wrote is untouchable.
    const old = new Date(Date.now() - 2 * 60 * 60 * 1000);
    for (const file of fs.readdirSync(spillDir)) {
      fs.utimesSync(path.join(spillDir, file), old, old);
    }
    const fresh = spillToolOutput("Bash", "fresh output")!;
    expect(fs.existsSync(fresh)).toBe(true);
    expect(fs.readdirSync(spillDir).length).toBeLessThanOrEqual(50);
  });

  it("pruning never deletes files it did not write, however old", () => {
    const spillDir = path.join(dir, "cache", "tool-output");
    fs.mkdirSync(spillDir, { recursive: true });
    // Foreign residents: a user file, a lookalike without the stamp
    // shape, and a subdirectory. None is a spill this module wrote.
    const foreign = [
      path.join(spillDir, "notes.txt"),
      path.join(spillDir, "Bash-output.txt"),
      path.join(spillDir, "keep-forever.log"),
    ];
    for (const file of foreign) {
      fs.writeFileSync(file, "not a spill");
    }
    const subdir = path.join(spillDir, "archive");
    fs.mkdirSync(subdir);
    fs.writeFileSync(path.join(subdir, "old.txt"), "nested");

    const paths: string[] = [];
    for (let i = 0; i < 55; i++) {
      paths.push(spillToolOutput("Bash", `output ${i}`)!);
    }
    const old = new Date(Date.now() - 2 * 60 * 60 * 1000);
    for (const file of fs.readdirSync(spillDir)) {
      fs.utimesSync(path.join(spillDir, file), old, old);
    }
    const fresh = spillToolOutput("Bash", "fresh output")!;

    for (const file of foreign) {
      expect(fs.existsSync(file)).toBe(true);
      expect(fs.readFileSync(file, "utf-8")).toBe("not a spill");
    }
    expect(fs.readFileSync(path.join(subdir, "old.txt"), "utf-8")).toBe(
      "nested",
    );
    expect(fs.existsSync(fresh)).toBe(true);
    // The cap counts only managed spills: 50 of them remain, plus the
    // foreign files and the subdirectory pruning must not touch.
    const remaining = fs.readdirSync(spillDir);
    expect(remaining).toHaveLength(50 + foreign.length + 1);
  });

  it("writes spills owner-only", () => {
    if (process.platform === "win32") return;
    const spillPath = spillToolOutput("Bash", "secret-ish output")!;
    expect(fs.statSync(spillPath).mode & 0o777).toBe(0o600);
    expect(fs.statSync(path.dirname(spillPath)).mode & 0o777).toBe(0o700);
  });

  it("spillNote names the omission and the file holding the rest", () => {
    const note = spillNote({
      toolName: "Search",
      fullContent: "x".repeat(100),
      omittedDescription: "90 of 100 characters were omitted",
    });
    expect(note).toContain("[Output truncated: 90 of 100");
    expect(note).toContain("saved to");
    expect(note).toContain(path.join(dir, "cache", "tool-output"));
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
