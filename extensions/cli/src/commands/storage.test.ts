import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { formatStorageReport, storageCommand } from "./storage.js";

function writeFile(root: string, rel: string, bytes: number) {
  const full = path.join(root, rel);
  fs.mkdirSync(path.dirname(full), { recursive: true });
  fs.writeFileSync(full, "x".repeat(bytes));
  return full;
}

describe("tnt storage command", () => {
  let root: string;
  let output: string[];
  const write = (text: string) => output.push(text);

  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-storage-cli-"));
    output = [];
  });
  afterEach(() => {
    fs.rmSync(root, { recursive: true, force: true });
  });

  it("prints categories, totals, caps and config paths", async () => {
    writeFile(root, "sessions/a/session.jsonl", 100);
    writeFile(root, "cache/x.bin", 50);
    writeFile(root, "settings.json", 2);
    await storageCommand({ root, env: {}, write });
    const text = output.join("\n");
    expect(text).toContain("TNT storage:");
    expect(text).toContain("Sessions");
    expect(text).toContain("Cache");
    expect(text).toContain("Total:");
    expect(text).toContain("Config files:");
    expect(text).toContain(path.join(root, "settings.json"));
    expect(text).toContain("Caps: index");
    expect(text).toContain("indexMaxBytes");
  });

  it("emits JSON when asked", async () => {
    writeFile(root, "logs/core.log", 10);
    await storageCommand({ root, env: {}, write, json: true });
    const parsed = JSON.parse(output.join("\n"));
    expect(parsed.root).toBe(root);
    expect(
      parsed.categories.find((c: { id: string }) => c.id === "logs").sizeBytes,
    ).toBe(10);
  });

  it("refuses to clean without confirmation when stdin is not a TTY", async () => {
    const file = writeFile(root, "cache/x.bin", 50);
    const outcome = await storageCommand({
      root,
      env: {},
      write,
      clean: "cache",
      isTTY: false,
    });
    expect(outcome.needsConfirmation).toBe(true);
    expect(outcome.cleaned).toBe(false);
    expect(fs.existsSync(file)).toBe(true);
  });

  it("deletes the selected categories after confirmation and keeps the rest", async () => {
    writeFile(root, "cache/x.bin", 50);
    writeFile(root, "logs/core.log", 10);
    const session = writeFile(root, "sessions/a.jsonl", 30);
    const outcome = await storageCommand({
      root,
      env: {},
      write,
      clean: "cache,logs",
      isTTY: true,
      confirm: async () => "y",
    });
    expect(outcome.cleaned).toBe(true);
    expect(fs.existsSync(path.join(root, "cache"))).toBe(false);
    expect(fs.existsSync(path.join(root, "logs"))).toBe(false);
    expect(fs.existsSync(session)).toBe(true);
  });

  it("aborts when the confirmation is declined", async () => {
    const file = writeFile(root, "cache/x.bin", 50);
    const outcome = await storageCommand({
      root,
      env: {},
      write,
      clean: "cache",
      isTTY: true,
      confirm: async () => "n",
    });
    expect(outcome.cleaned).toBe(false);
    expect(fs.existsSync(file)).toBe(true);
  });

  it("accepts --clean all with --yes and rejects unknown or protected names", async () => {
    writeFile(root, "sessions/a.jsonl", 10);
    writeFile(root, "settings.json", 1);
    writeFile(root, "mystery.bin", 5);
    await storageCommand({
      root,
      env: {},
      write,
      clean: "all",
      yes: true,
    });
    expect(fs.existsSync(path.join(root, "sessions"))).toBe(false);
    expect(fs.existsSync(path.join(root, "settings.json"))).toBe(false);
    expect(fs.existsSync(path.join(root, "mystery.bin"))).toBe(true);

    output = [];
    await storageCommand({
      root,
      env: {},
      write,
      clean: "nonsense",
      yes: true,
    });
    expect(output.join("\n")).toContain("unknown storage category");

    output = [];
    await storageCommand({
      root,
      env: {},
      write,
      clean: "install",
      yes: true,
    });
    expect(output.join("\n")).toContain("cannot be deleted");
  });

  it("formats over-cap warnings in the text report", async () => {
    writeFile(root, "index/index.sqlite", 1000);
    await storageCommand({ root, env: { TNT_INDEX_MAX_BYTES: "100" }, write });
    const text = output.join("\n");
    expect(text).toContain("OVER CAP");
    expect(text).toContain("Warnings:");
    expect(formatStorageReport).toBeTypeOf("function");
  });
});
