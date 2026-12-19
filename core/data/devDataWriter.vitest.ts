import fs from "fs";
import os from "os";
import path from "path";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { BatchedRotatingAppendWriter } from "./devDataWriter.js";

describe("BatchedRotatingAppendWriter", () => {
  let root: string;
  let versionDir: string;
  let filepath: string;

  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-devdata-"));
    versionDir = path.join(root, "0.2.0");
    fs.mkdirSync(versionDir, { recursive: true });
    filepath = path.join(versionDir, "tokensGenerated.jsonl");
  });

  afterEach(() => {
    fs.rmSync(root, { recursive: true, force: true });
  });

  it("batches lines and writes them on flush", async () => {
    const writer = new BatchedRotatingAppendWriter({
      flushIntervalMs: 60_000,
    });
    writer.append(filepath, '{"a":1}');
    writer.append(filepath, '{"a":2}');
    expect(fs.existsSync(filepath)).toBe(false);

    await writer.flush();
    expect(fs.readFileSync(filepath, "utf8")).toBe('{"a":1}\n{"a":2}\n');
  });

  it("rotates at the file cap and keeps only maxFiles files", async () => {
    const writer = new BatchedRotatingAppendWriter({
      maxFileBytes: 100,
      maxFiles: 3,
      flushIntervalMs: 60_000,
    });
    const line = (n: number) => JSON.stringify({ n, pad: "x".repeat(40) });
    for (let batch = 0; batch < 6; batch++) {
      writer.append(filepath, line(batch));
      await writer.flush();
    }
    const files = fs.readdirSync(versionDir).sort();
    expect(files).toEqual([
      "tokensGenerated.jsonl",
      "tokensGenerated.jsonl.1",
      "tokensGenerated.jsonl.2",
    ]);
    for (const file of files) {
      expect(fs.statSync(path.join(versionDir, file)).size).toBeLessThan(200);
    }
    // Newest batch is in the active file.
    expect(fs.readFileSync(filepath, "utf8")).toContain('"n":5');
  });

  it("deletes oldest rotated files to enforce the total cap", async () => {
    // Pre-fill rotated files from "previous runs" plus another event.
    const old = path.join(versionDir, "autocomplete.jsonl.1");
    const newer = path.join(versionDir, "autocomplete.jsonl.2");
    fs.writeFileSync(old, "x".repeat(600));
    fs.writeFileSync(newer, "x".repeat(600));
    const past = new Date(Date.now() - 60_000);
    fs.utimesSync(old, past, past);

    const writer = new BatchedRotatingAppendWriter({
      maxTotalBytes: 1000,
      flushIntervalMs: 60_000,
    });
    writer.append(filepath, '{"a":1}');
    await writer.flush();

    expect(fs.existsSync(old)).toBe(false);
    expect(fs.existsSync(newer)).toBe(true);
    expect(fs.existsSync(filepath)).toBe(true);
  });

  it("never throws when the target directory is unwritable", async () => {
    const writer = new BatchedRotatingAppendWriter({
      flushIntervalMs: 60_000,
    });
    const blocker = path.join(root, "blocker");
    fs.writeFileSync(blocker, "not a directory");
    writer.append(path.join(blocker, "0.2.0", "x.jsonl"), '{"a":1}');
    await expect(writer.flush()).resolves.toBeUndefined();
  });
});
