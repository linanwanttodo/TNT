import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import {
  formatToolResultCacheMiss,
  parseToolResultUri,
  ToolResultCache,
  toolResultUri,
} from "./toolResultCache.js";

const ENV_KEYS = [
  "TNT_TOOL_RESULT_CACHE_MAX_ENTRIES",
  "TNT_TOOL_RESULT_CACHE_MAX_BYTES",
  "TNT_TOOL_RESULT_CACHE_IDLE_ITERATIONS",
] as const;

function readIndex(cache: ToolResultCache): {
  iteration: number;
  entries: { id: string; toolName: string; fileName: string }[];
  evicted: { id: string; reason: string }[];
} {
  return JSON.parse(fs.readFileSync(cache.indexFilePath, "utf-8"));
}

describe("ToolResultCache", () => {
  it("keeps an oversized spilled result out of the index instead of evicting it", () => {
    const spillDir = path.join(root, "tool-results");
    fs.mkdirSync(spillDir, { recursive: true });
    const oversized = path.join(spillDir, "result-spilled.txt");
    fs.writeFileSync(oversized, "x".repeat(64));
    process.env.TNT_TOOL_RESULT_CACHE_MAX_BYTES = "16";
    const stored = cache.store({ toolName: "Search", content: "small" });
    expect(stored).toBeDefined();
    expect(fs.existsSync(oversized)).toBe(true);
    const index = readIndex(cache);
    expect(index.entries.map((entry) => entry.id)).toEqual([stored!.id]);
  });
  let root: string;
  let cache: ToolResultCache;
  const previous = new Map<string, string | undefined>();

  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-result-cache-"));
    cache = new ToolResultCache({ dir: path.join(root, "tool-results") });
    for (const key of ENV_KEYS) {
      previous.set(key, process.env[key]);
      delete process.env[key];
    }
  });

  afterEach(() => {
    for (const key of ENV_KEYS) {
      const value = previous.get(key);
      if (value === undefined) delete process.env[key];
      else process.env[key] = value;
    }
    fs.rmSync(root, { recursive: true, force: true });
  });

  it("stores a result under an id and indexes id to file", () => {
    const stored = cache.store({
      toolName: "Search",
      content: "many matches",
    })!;

    expect(stored.id).toMatch(/^[a-f0-9]+$/);
    expect(stored.path).toBe(
      path.join(cache.directory, `result-${stored.id}.txt`),
    );
    expect(fs.readFileSync(stored.path, "utf-8")).toBe("many matches");

    const index = readIndex(cache);
    expect(index.entries).toHaveLength(1);
    expect(index.entries[0]).toMatchObject({
      id: stored.id,
      toolName: "Search",
      fileName: `result-${stored.id}.txt`,
    });
  });

  it("uses an explicit id and replaces a previous result for the same call", () => {
    const first = cache.store({
      toolName: "Bash",
      content: "first output",
      callId: "call_1",
    })!;
    const second = cache.store({
      toolName: "Bash",
      content: "second output",
      callId: "call_1",
    })!;

    expect(second.id).not.toBe(first.id);
    expect(fs.existsSync(first.path)).toBe(false);
    expect(fs.readFileSync(second.path, "utf-8")).toBe("second output");
    expect(readIndex(cache).entries).toHaveLength(1);
  });

  it("evicts the oldest entries past the entry cap and keeps the newest", () => {
    process.env.TNT_TOOL_RESULT_CACHE_MAX_ENTRIES = "2";
    const first = cache.store({ toolName: "Search", content: "one" })!;
    const second = cache.store({ toolName: "Search", content: "two" })!;
    const third = cache.store({ toolName: "Search", content: "three" })!;

    expect(fs.existsSync(first.path)).toBe(false);
    expect(fs.existsSync(second.path)).toBe(true);
    expect(fs.existsSync(third.path)).toBe(true);
    const index = readIndex(cache);
    expect(index.entries.map((entry) => entry.id)).toEqual([
      second.id,
      third.id,
    ]);
    expect(index.evicted[0]).toMatchObject({ id: first.id, reason: "entries" });
  });

  it("protects a recently referenced entry from the entry cap", () => {
    process.env.TNT_TOOL_RESULT_CACHE_MAX_ENTRIES = "2";
    const first = cache.store({ toolName: "Search", content: "one" })!;
    const second = cache.store({ toolName: "Search", content: "two" })!;

    expect(cache.touch(toolResultUri(first.id)).status).toBe("found");
    const third = cache.store({ toolName: "Search", content: "three" })!;

    expect(fs.existsSync(first.path)).toBe(true);
    expect(fs.existsSync(second.path)).toBe(false);
    expect(fs.existsSync(third.path)).toBe(true);
  });

  it("evicts entries past the byte cap", () => {
    process.env.TNT_TOOL_RESULT_CACHE_MAX_BYTES = "10";
    const first = cache.store({ toolName: "Search", content: "123456" })!;
    const second = cache.store({ toolName: "Search", content: "abcdef" })!;

    expect(fs.existsSync(first.path)).toBe(false);
    expect(fs.existsSync(second.path)).toBe(true);
    expect(readIndex(cache).evicted[0]).toMatchObject({
      id: first.id,
      reason: "bytes",
    });
    // A single result larger than the whole cap is not cached at all.
    expect(
      cache.store({ toolName: "Bash", content: "x".repeat(11) }),
    ).toBeUndefined();
  });

  it("evicts a result after the idle iterations", () => {
    process.env.TNT_TOOL_RESULT_CACHE_IDLE_ITERATIONS = "2";
    const dropped = cache.store({ toolName: "Search", content: "dropped" })!;

    expect(cache.advanceIteration()).toBe(0);
    expect(fs.existsSync(dropped.path)).toBe(true);
    expect(cache.advanceIteration()).toBe(1);
    expect(fs.existsSync(dropped.path)).toBe(false);
    expect(cache.lookup(toolResultUri(dropped.id))).toMatchObject({
      status: "evicted",
      evicted: { reason: "idle" },
    });
  });

  it("restarts the idle clock when a result is referenced again", () => {
    process.env.TNT_TOOL_RESULT_CACHE_IDLE_ITERATIONS = "2";
    const kept = cache.store({ toolName: "Read", content: "kept" })!;

    cache.advanceIteration();
    cache.touch(toolResultUri(kept.id));
    cache.advanceIteration();
    expect(fs.existsSync(kept.path)).toBe(true);
    cache.advanceIteration();
    expect(fs.existsSync(kept.path)).toBe(false);
  });

  it("explains a miss for an evicted id and for an evicted path", () => {
    process.env.TNT_TOOL_RESULT_CACHE_MAX_ENTRIES = "1";
    const first = cache.store({ toolName: "Bash", content: "old output" })!;
    cache.store({ toolName: "Bash", content: "new output" });

    const byUri = cache.lookup(toolResultUri(first.id));
    expect(byUri.status).toBe("evicted");
    const hint = formatToolResultCacheMiss({
      ref: toolResultUri(first.id),
      evicted: byUri.status === "evicted" ? byUri.evicted : undefined,
      cacheDir: cache.directory,
    });
    expect(hint).toContain("no longer available");
    expect(hint).toContain("evicted");
    expect(hint).toContain("Original tool: Bash");
    expect(hint).toContain("Next step:");
    expect(hint).toContain("re-run");
    // Says not to repeat side-effecting commands blindly.
    expect(hint).toContain("changes state");

    const byPath = cache.lookup(first.path);
    expect(byPath.status).toBe("evicted");
  });

  it("reports missing for a result that was never cached", () => {
    const lookup = cache.lookup("tnt-result://doesnotexist");
    expect(lookup.status).toBe("missing");
    const hint = formatToolResultCacheMiss({
      ref: "tnt-result://doesnotexist",
    });
    expect(hint).toContain("not in this session's tool-result cache");
  });

  it("recalls a cached result by its uri", () => {
    const stored = cache.store({ toolName: "Glob", content: "a\nb\nc" })!;
    const found = cache.lookup(toolResultUri(stored.id));

    expect(found.status).toBe("found");
    if (found.status === "found") {
      expect(found.filePath).toBe(stored.path);
      expect(fs.readFileSync(found.filePath, "utf-8")).toBe("a\nb\nc");
    }
  });

  it("adopts result files the index has not seen yet and ignores foreign files", () => {
    fs.mkdirSync(cache.directory, { recursive: true });
    const legacy = path.join(cache.directory, "result-legacy.txt");
    fs.writeFileSync(legacy, "legacy");
    const old = new Date(Date.now() - 60_000);
    fs.utimesSync(legacy, old, old);
    fs.writeFileSync(path.join(cache.directory, "notes.txt"), "not ours");
    process.env.TNT_TOOL_RESULT_CACHE_MAX_ENTRIES = "1";

    const fresh = cache.store({ toolName: "Search", content: "fresh" })!;

    const remaining = fs.readdirSync(cache.directory);
    expect(remaining).toContain("notes.txt");
    expect(remaining).toContain(path.basename(fresh.path));
    // The adopted legacy file is the oldest entry, so the cap evicts it.
    expect(remaining).not.toContain("result-legacy.txt");
    expect(readIndex(cache).evicted[0]).toMatchObject({
      id: "legacy",
      reason: "entries",
    });
  });

  it("indexes a result stored outside the cache folder and finds it by path", () => {
    const external = path.join(root, "tool-output", "Bash-stamp-abc123.txt");
    const stored = cache.store({
      toolName: "Bash",
      content: "outside output",
      filePath: external,
    })!;

    expect(stored.path).toBe(external);
    const found = cache.lookup(external);
    expect(found.status).toBe("found");
    if (found.status === "found") {
      expect(found.filePath).toBe(external);
    }
    // Caps apply to external entries too, and eviction removes their file.
    process.env.TNT_TOOL_RESULT_CACHE_MAX_ENTRIES = "1";
    cache.store({ toolName: "Search", content: "newest" });
    expect(fs.existsSync(external)).toBe(false);
    expect(cache.lookup(external).status).toBe("evicted");
  });

  it("parses only its own uri scheme into an id", () => {
    expect(parseToolResultUri("tnt-result://abc123")).toBe("abc123");
    expect(parseToolResultUri("tnt-result://a/b")).toBeUndefined();
    expect(parseToolResultUri("other://abc")).toBeUndefined();
  });
});
