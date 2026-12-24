import * as fs from "fs";
import * as os from "os";
import * as path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import {
  inlineLimitForTool,
  maxInlineToolResultChars,
  spillOversizedToolResult,
} from "core/stream/toolResultStorage.js";

let globalDir: string;
let previousGlobalDir: string | undefined;
let previousLimit: string | undefined;
let previousSessionId: string | undefined;

function resultsDir(sessionId?: string): string {
  const dir = sessionId ?? "test-session";
  return path.join(globalDir, "sessions", dir, "tool-results");
}

beforeEach(() => {
  previousGlobalDir = process.env.TNT_GLOBAL_DIR;
  previousLimit = process.env.TNT_MAX_TOOL_RESULT_CHARS;
  previousSessionId = process.env.TNT_TEST_SESSION_ID;
  globalDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-tool-results-"));
  process.env.TNT_GLOBAL_DIR = globalDir;
  process.env.TNT_MAX_TOOL_RESULT_CHARS = "100";
  // The session the store files results under.
  process.env.TNT_TEST_SESSION_ID = "test-session";
});

afterEach(() => {
  if (previousGlobalDir === undefined) {
    delete process.env.TNT_GLOBAL_DIR;
  } else {
    process.env.TNT_GLOBAL_DIR = previousGlobalDir;
  }
  if (previousLimit === undefined) {
    delete process.env.TNT_MAX_TOOL_RESULT_CHARS;
  } else {
    process.env.TNT_MAX_TOOL_RESULT_CHARS = previousLimit;
  }
  if (previousSessionId === undefined) {
    delete process.env.TNT_TEST_SESSION_ID;
  } else {
    process.env.TNT_TEST_SESSION_ID = previousSessionId;
  }
  fs.rmSync(globalDir, { recursive: true, force: true });
});

describe("spillOversizedToolResult", () => {
  it("scales the inline cap with the context window", async () => {
    delete process.env.TNT_MAX_TOOL_RESULT_CHARS;
    expect(maxInlineToolResultChars(200_000)).toBe(25_000);
    expect(maxInlineToolResultChars(8_192)).toBe(2_000);
    expect(maxInlineToolResultChars(1_000_000)).toBe(100_000);
    expect(maxInlineToolResultChars(undefined)).toBe(25_000);

    // 10k characters fit a reference window inline but spill on a small one.
    const content = "a".repeat(10_000);
    expect(
      await spillOversizedToolResult({
        toolName: "Read",
        callId: "call_window_fit",
        content,
        contextWindow: 200_000,
      }),
    ).toBe(content);
    const spilled = await spillOversizedToolResult({
      toolName: "Read",
      callId: "call_window_spill",
      content,
      contextWindow: 8_192,
    });
    expect(spilled.length).toBeLessThan(content.length);
    expect(spilled).toContain("saved to");

    // An explicit override wins over the window in both directions.
    process.env.TNT_MAX_TOOL_RESULT_CHARS = "30000";
    expect(maxInlineToolResultChars(8_192)).toBe(30_000);
  });

  it("bounds a result by its class share of the window", async () => {
    delete process.env.TNT_MAX_TOOL_RESULT_CHARS;
    process.env.RESULT_BUDGET_SEARCH = "0.02";
    expect(inlineLimitForTool("Search", 100_000)).toBeLessThanOrEqual(2_000);
    expect(inlineLimitForTool("Read", 100_000)).toBe(12_500);

    const content = "a".repeat(5_000);
    const spilled = await spillOversizedToolResult({
      toolName: "Search",
      callId: "call_budget",
      content,
      contextWindow: 100_000,
    });
    expect(spilled.length).toBeLessThan(content.length);
    delete process.env.RESULT_BUDGET_SEARCH;
  });

  it("keeps an explicit small cap tighter than the class budget", () => {
    process.env.TNT_MAX_TOOL_RESULT_CHARS = "1000";
    expect(inlineLimitForTool("Read", 100_000)).toBe(1_000);
  });

  it("hands a result within the limit straight through", async () => {
    const content = "a".repeat(50);

    const result = await spillOversizedToolResult({
      toolName: "Read",
      callId: "call_small",
      content,
    });

    expect(result).toBe(content);
    expect(fs.existsSync(resultsDir())).toBe(false);
  });

  it("stores the whole result and hands back the head plus its path", async () => {
    const content = `${"head marker\n"}${"x".repeat(5_000)}`;

    const result = await spillOversizedToolResult({
      toolName: "Bash",
      callId: "call_big",
      content,
    });

    const stored = path.join(resultsDir(), "result-call_big.txt");
    expect(result.length).toBeLessThan(content.length);
    expect(result).toContain("head marker");
    expect(result).toContain(stored);
    expect(fs.readFileSync(stored, "utf-8")).toBe(content);
  });

  it("keeps key error lines from the middle in the inline excerpt", async () => {
    process.env.TNT_MAX_TOOL_RESULT_CHARS = "1000";
    const filler = "ok case with padding text\n".repeat(300);
    const content = `$ run tests\n${filler}Error: expected 401 but received 500\n${filler}Tests: 1 failed`;

    const result = await spillOversizedToolResult({
      toolName: "Bash",
      callId: "call_error",
      content,
    });

    expect(result).toContain("Error: expected 401 but received 500");
    expect(result).toContain("Tests: 1 failed");
    expect(result).toMatch(/omitted \d+ chars/);
    expect(result).toContain("call_error.txt");
  });

  it("keeps a path-shaped call id inside the session directory", async () => {
    const content = "y".repeat(500);

    await spillOversizedToolResult({
      toolName: "Bash",
      callId: "../../../../escape",
      content,
    });

    const files = fs.readdirSync(resultsDir());
    expect(files).toHaveLength(1);
    expect(fs.existsSync(path.join(globalDir, "escape.txt"))).toBe(false);
  });

  it("still shortens the result when it cannot be stored", async () => {
    // A path under a plain file cannot be created, so the store fails.
    const blocker = path.join(globalDir, "blocker");
    fs.writeFileSync(blocker, "not a directory");
    process.env.TNT_GLOBAL_DIR = path.join(blocker, "sub");
    const content = "z".repeat(500);

    const result = await spillOversizedToolResult({
      toolName: "Bash",
      callId: "call_unstored",
      content,
    });

    expect(result.length).toBeLessThan(content.length);
    expect(result).toContain("could not be saved");
  });

  it("prunes to the newest stored results", async () => {
    const dir = resultsDir();
    fs.mkdirSync(dir, { recursive: true });
    for (let i = 0; i < 55; i++) {
      const file = path.join(dir, `result-old_${i}.txt`);
      fs.writeFileSync(file, "x");
      // Distinct mtimes, so "newest" is not decided by a same-millisecond tie.
      const when = new Date(1_700_000_000_000 + i * 1_000);
      fs.utimesSync(file, when, when);
    }

    await spillOversizedToolResult({
      toolName: "Bash",
      callId: "call_newest",
      content: "w".repeat(500),
    });

    const remaining = fs.readdirSync(dir);
    expect(remaining).toContain("result-call_newest.txt");
    expect(remaining).toHaveLength(50);
    expect(remaining).not.toContain("result-old_0.txt");
    expect(remaining).toContain("result-old_49.txt");
  });

  it("pruning never deletes files it did not store, however old", async () => {
    const dir = resultsDir();
    fs.mkdirSync(dir, { recursive: true });
    // Foreign residents of the session's tool-results directory (an MCP
    // image, a note, an unmarked legacy spill): not this module's to
    // delete, and they must not count toward the cap.
    const foreign = ["image.png", "notes.txt", "legacy_call.txt"];
    for (const name of foreign) {
      const file = path.join(dir, name);
      fs.writeFileSync(file, "keep me");
      const when = new Date(1_600_000_000_000);
      fs.utimesSync(file, when, when);
    }
    for (let i = 0; i < 55; i++) {
      const file = path.join(dir, `result-old_${i}.txt`);
      fs.writeFileSync(file, "x");
      const when = new Date(1_700_000_000_000 + i * 1_000);
      fs.utimesSync(file, when, when);
    }

    await spillOversizedToolResult({
      toolName: "Bash",
      callId: "call_newest",
      content: "w".repeat(500),
    });

    const remaining = fs.readdirSync(dir);
    for (const name of foreign) {
      expect(remaining).toContain(name);
      expect(fs.readFileSync(path.join(dir, name), "utf-8")).toBe("keep me");
    }
    expect(remaining).toHaveLength(50 + foreign.length);
  });
});
