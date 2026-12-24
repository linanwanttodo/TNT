import * as fs from "fs";
import * as os from "os";
import * as path from "path";

import { spillOversizedToolResult } from "core/stream/toolResultStorage.js";
import { readFileTool } from "core/tools/readFile.js";
import { spillToolOutput } from "core/tools/toolOutput.js";
import {
  advanceCurrentSessionToolResultCache,
  parseToolResultUri,
  TOOL_RESULT_INDEX_FILE,
} from "core/tools/toolResultCache.js";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { textRun } from "../../test-utils/toolText.js";

const readText = textRun(readFileTool);

const SESSION_ID = "test-session";

function resultsDir(): string {
  return path.join(globalDir, "sessions", SESSION_ID, "tool-results");
}

function indexPath(): string {
  return path.join(globalDir, "sessions", SESSION_ID, TOOL_RESULT_INDEX_FILE);
}

function spilledPath(text: string): string {
  const match = /saved to (\S+)/.exec(text);
  return match ? match[1] : "";
}

let globalDir: string;
let previous: Record<string, string | undefined>;

beforeEach(() => {
  globalDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-result-cache-int-"));
  previous = {
    TNT_GLOBAL_DIR: process.env.TNT_GLOBAL_DIR,
    TNT_TEST_SESSION_ID: process.env.TNT_TEST_SESSION_ID,
    TNT_MAX_TOOL_RESULT_CHARS: process.env.TNT_MAX_TOOL_RESULT_CHARS,
    TNT_TOOL_RESULT_CACHE_MAX_ENTRIES:
      process.env.TNT_TOOL_RESULT_CACHE_MAX_ENTRIES,
    TNT_TOOL_RESULT_CACHE_IDLE_ITERATIONS:
      process.env.TNT_TOOL_RESULT_CACHE_IDLE_ITERATIONS,
  };
  process.env.TNT_GLOBAL_DIR = globalDir;
  process.env.TNT_TEST_SESSION_ID = SESSION_ID;
  process.env.TNT_MAX_TOOL_RESULT_CHARS = "100";
  delete process.env.TNT_TOOL_RESULT_CACHE_MAX_ENTRIES;
  delete process.env.TNT_TOOL_RESULT_CACHE_IDLE_ITERATIONS;
});

afterEach(() => {
  for (const [key, value] of Object.entries(previous)) {
    if (value === undefined) delete process.env[key];
    else process.env[key] = value;
  }
  fs.rmSync(globalDir, { recursive: true, force: true });
});

describe("tool result cache integration", () => {
  it("indexes a spilled result and lets Read recall it by id", async () => {
    const content = `head marker\n${"x".repeat(500)}`;
    const spilled = await spillOversizedToolResult({
      toolName: "Bash",
      callId: "call_big",
      content,
    });

    const token = /Read (tnt-result:\/\/[a-z0-9._-]+)/.exec(spilled)?.[1];
    expect(token).toBeDefined();
    const id = parseToolResultUri(token!)!;
    const index = JSON.parse(fs.readFileSync(indexPath(), "utf-8"));
    expect(index.entries[0]).toMatchObject({
      id,
      toolName: "Bash",
      fileName: `result-${id}.txt`,
    });

    const recalled = await readText({ filepath: token! });
    expect(recalled).toContain("head marker");
    expect(recalled).toContain("x".repeat(100));
  });

  it("answers a Read of an evicted path or id with a recovery hint", async () => {
    process.env.TNT_TOOL_RESULT_CACHE_MAX_ENTRIES = "1";
    const first = await spillOversizedToolResult({
      toolName: "Bash",
      callId: "call_first",
      content: "a".repeat(500),
    });
    const firstPath = spilledPath(first);
    const firstToken = /Read (tnt-result:\/\/[a-z0-9._-]+)/.exec(first)?.[1];
    await spillOversizedToolResult({
      toolName: "Bash",
      callId: "call_second",
      content: "b".repeat(500),
    });
    expect(fs.existsSync(firstPath)).toBe(false);

    const byPath = await readText({ filepath: firstPath }).catch(
      (error: Error) => error.message,
    );
    expect(byPath).toContain("no longer available");
    expect(byPath).toContain("evicted");
    expect(byPath).toContain("Original tool: Bash");
    expect(byPath).toContain("Next step:");

    const byId = await readText({ filepath: firstToken! }).catch(
      (error: Error) => error.message,
    );
    expect(byId).toContain("no longer available");
    expect(byId).toContain("Next step:");
  });

  it("keeps the global spill folder and indexes the spill for the session", () => {
    process.env.TNT_TOOL_RESULT_CACHE_MAX_ENTRIES = "1";
    const first = spillToolOutput("Search", "first search output")!;
    expect(first).toContain(path.join(globalDir, "cache", "tool-output"));
    const second = spillToolOutput("Search", "second search output")!;

    expect(fs.existsSync(second)).toBe(true);
    expect(fs.existsSync(first)).toBe(false);
    const index = JSON.parse(fs.readFileSync(indexPath(), "utf-8"));
    expect(index.entries).toHaveLength(1);
    expect(index.entries[0].path).toBe(second);
    expect(index.evicted[0].path).toBe(first);
  });

  it("evicts results the model stops referencing after the idle iterations", async () => {
    process.env.TNT_TOOL_RESULT_CACHE_IDLE_ITERATIONS = "2";
    const spilled = await spillOversizedToolResult({
      toolName: "Search",
      callId: "call_idle",
      content: "c".repeat(500),
    });
    const filePath = spilledPath(spilled);

    expect(advanceCurrentSessionToolResultCache()).toBe(0);
    expect(fs.existsSync(filePath)).toBe(true);
    // A read restarts the idle clock; without one the next round evicts it.
    expect(advanceCurrentSessionToolResultCache()).toBe(1);
    expect(fs.existsSync(filePath)).toBe(false);
    expect(fs.readdirSync(resultsDir())).toHaveLength(0);
  });
});
