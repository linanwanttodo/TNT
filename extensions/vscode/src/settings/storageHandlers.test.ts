import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { createStorageHandlers } from "./storageHandlers";

function writeFile(root: string, rel: string, bytes: number) {
  const full = path.join(root, rel);
  fs.mkdirSync(path.dirname(full), { recursive: true });
  fs.writeFileSync(full, "x".repeat(bytes));
  return full;
}

describe("storage host handlers", () => {
  let root: string;
  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-vscode-storage-"));
  });
  afterEach(() => {
    fs.rmSync(root, { recursive: true, force: true });
  });

  it("reports usage with the same categories as the CLI", async () => {
    writeFile(root, "sessions/a/s.jsonl", 100);
    writeFile(root, "cache/x.bin", 40);
    const handlers = createStorageHandlers({ globalDir: root });
    const usage = await handlers.getUsage();
    expect(usage.root).toBe(root);
    expect(
      usage.categories.find((category) => category.id === "sessions")
        ?.sizeBytes,
    ).toBe(100);
    expect(
      usage.categories.find((category) => category.id === "cache")?.sizeBytes,
    ).toBe(40);
    expect(
      usage.categories.find((category) => category.id === "cache")?.maxBytes,
    ).toBeTypeOf("number");
    expect(usage.configFiles.length).toBe(2);
  });

  it("requires confirmation before deleting a category", async () => {
    const file = writeFile(root, "cache/x.bin", 40);
    const handlers = createStorageHandlers({ globalDir: root });
    await expect(
      handlers.deleteCategories({ categories: ["cache"], confirmed: false }),
    ).rejects.toThrow(/confirmation/);
    expect(fs.existsSync(file)).toBe(true);
  });

  it("deletes selected categories and returns the fresh usage", async () => {
    writeFile(root, "cache/x.bin", 40);
    const session = writeFile(root, "sessions/s.jsonl", 10);
    const handlers = createStorageHandlers({ globalDir: root });
    const result = await handlers.deleteCategories({
      categories: ["cache"],
      confirmed: true,
    });
    expect(result.freedBytes).toBe(40);
    expect(fs.existsSync(session)).toBe(true);
    expect(
      result.usage.categories.find((category) => category.id === "cache")
        ?.sizeBytes,
    ).toBe(0);
  });

  it("rejects unknown, protected and empty selections", async () => {
    const handlers = createStorageHandlers({ globalDir: root });
    await expect(
      handlers.deleteCategories({ categories: ["nope"], confirmed: true }),
    ).rejects.toThrow(/unknown storage category/);
    await expect(
      handlers.deleteCategories({ categories: ["install"], confirmed: true }),
    ).rejects.toThrow(/not deletable/);
    await expect(
      handlers.deleteCategories({ categories: [], confirmed: true }),
    ).rejects.toThrow(/no storage categories/);
  });

  it("removes all deletable data but keeps the installed CLI program", async () => {
    writeFile(root, "settings.json", 2);
    writeFile(root, "sessions/s.jsonl", 10);
    const cli = writeFile(root, "cli/package/tnt.js", 30);
    const handlers = createStorageHandlers({ globalDir: root });
    const result = await handlers.uninstall({
      target: "data",
      confirmed: true,
    });
    expect(result.ok).toBe(true);
    expect(fs.existsSync(path.join(root, "settings.json"))).toBe(false);
    expect(fs.existsSync(cli)).toBe(true);
  });

  it("invokes the provided extension uninstall hook only when confirmed", async () => {
    const uninstallExtension = vi.fn(async () => undefined);
    const handlers = createStorageHandlers({
      globalDir: root,
      uninstallExtension,
    });
    const declined = await handlers.uninstall({
      target: "extension",
      confirmed: false,
    });
    expect(declined.ok).toBe(false);
    expect(uninstallExtension).not.toHaveBeenCalled();

    const accepted = await handlers.uninstall({
      target: "extension",
      confirmed: true,
    });
    expect(accepted.ok).toBe(true);
    expect(uninstallExtension).toHaveBeenCalledTimes(1);
  });
});

describe("storage session management", () => {
  let root: string;
  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-vscode-sessions-"));
  });
  afterEach(() => {
    fs.rmSync(root, { recursive: true, force: true });
  });

  it("lists session files with sizes and deletes only after confirmation", async () => {
    writeFile(root, "sessions/a.json", 42);
    const handlers = createStorageHandlers({
      globalDir: root,
      now: () => Date.parse("2026-12-24T00:00:00Z"),
    });
    const listed = await handlers.getSessions();
    expect(listed.sessions).toHaveLength(1);
    expect(listed.sessions[0].id).toBe("a");
    expect(listed.sessions[0].sizeBytes).toBe(42);

    const declined = await handlers.deleteSession({
      id: "a",
      kind: "vscode-file",
      confirmed: false,
    });
    expect(declined.ok).toBe(false);
    expect(fs.existsSync(path.join(root, "sessions/a.json"))).toBe(true);

    const deleted = await handlers.deleteSession({
      id: "a",
      kind: "vscode-file",
      confirmed: true,
    });
    expect(deleted.ok).toBe(true);
    expect(deleted.sessions).toHaveLength(0);
    expect(fs.existsSync(path.join(root, "sessions/a.json"))).toBe(false);
  });
});
