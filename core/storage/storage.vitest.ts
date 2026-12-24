import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { enforceStorageCaps, maybeEnforceStorageCaps } from "./caps.js";
import {
  deleteAllDeletableCategories,
  deleteStorageCategories,
  deleteStorageCategory,
} from "./delete.js";
import {
  classifyRelativePath,
  migrateLegacyStorage,
  storageVoiceModelsDir,
} from "./layout.js";
import {
  DEFAULT_CACHE_MAX_BYTES,
  DEFAULT_INDEX_MAX_BYTES,
  resolveStorageLimits,
} from "./limits.js";
import { deleteStorageSession, listStorageSessions } from "./sessions.js";
import { planUninstall, runUninstall } from "./uninstall.js";
import { collectStorageUsage } from "./usage.js";

function writeFile(root: string, rel: string, bytes: number, mtime?: number) {
  const full = path.join(root, rel);
  fs.mkdirSync(path.dirname(full), { recursive: true });
  fs.writeFileSync(full, "x".repeat(bytes));
  if (mtime !== undefined) {
    const when = new Date(mtime);
    fs.utimesSync(full, when, when);
  }
  return full;
}

describe("storage layout and usage", () => {
  let root: string;
  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-storage-"));
  });
  afterEach(() => {
    fs.rmSync(root, { recursive: true, force: true });
  });

  it("classifies entries into the documented categories", () => {
    expect(classifyRelativePath("sessions/a/session.jsonl")).toBe("sessions");
    expect(classifyRelativePath("trash/old")).toBe("sessions");
    expect(classifyRelativePath("index/index.sqlite")).toBe("index");
    expect(classifyRelativePath("cache/tool-output/x.txt")).toBe("cache");
    expect(classifyRelativePath("logs/core.log")).toBe("logs");
    expect(classifyRelativePath("models/voice/m.bin")).toBe("models");
    expect(classifyRelativePath("plugins/cache/p/x.js")).toBe("plugins");
    expect(classifyRelativePath("settings.json")).toBe("config");
    expect(classifyRelativePath("config.yaml.bak-1")).toBe("config");
    expect(classifyRelativePath("cli/package/dist/tnt.js")).toBe("install");
    expect(classifyRelativePath("mystery.bin")).toBe("other");
    // Legacy `.utils` split: voice models are models, the rest cache.
    expect(classifyRelativePath(".utils/voice-models/m")).toBe("models");
    expect(classifyRelativePath(".utils/esbuild")).toBe("cache");
    expect(classifyRelativePath(".utils")).toBeNull();
  });

  it("reports per-category sizes, totals, caps and config paths", async () => {
    writeFile(root, "sessions/a/session.jsonl", 100);
    writeFile(root, "index/index.sqlite", 200);
    writeFile(root, "cache/tool-output/o.txt", 50);
    writeFile(root, "logs/core.log", 25);
    writeFile(root, "models/voice/m.bin", 400);
    writeFile(root, "settings.json", 10);
    writeFile(root, "unknown.bin", 7);

    const report = await collectStorageUsage(root, { env: {} });
    const byId = new Map(report.categories.map((c) => [c.id, c]));
    expect(byId.get("sessions")?.sizeBytes).toBe(100);
    expect(byId.get("index")?.sizeBytes).toBe(200);
    expect(byId.get("cache")?.sizeBytes).toBe(50);
    expect(byId.get("logs")?.sizeBytes).toBe(25);
    expect(byId.get("models")?.sizeBytes).toBe(400);
    expect(byId.get("config")?.sizeBytes).toBe(10);
    expect(byId.get("other")?.sizeBytes).toBe(7);
    expect(report.totalBytes).toBe(792);
    expect(byId.get("index")?.maxBytes).toBe(DEFAULT_INDEX_MAX_BYTES);
    expect(byId.get("cache")?.maxBytes).toBe(DEFAULT_CACHE_MAX_BYTES);
    expect(report.configFiles).toEqual([
      path.join(root, "settings.json"),
      path.join(root, "config.yaml"),
    ]);
    expect(report.warnings).toEqual([]);
  });

  it("warns when index or cache exceed their caps", async () => {
    writeFile(root, "index/index.sqlite", 500);
    writeFile(root, "cache/x", 500);
    const report = await collectStorageUsage(root, {
      env: {},
      limits: { indexMaxBytes: 100, cacheMaxBytes: 100 },
    });
    expect(report.warnings.some((w) => w.startsWith("Index uses"))).toBe(true);
    expect(report.warnings.some((w) => w.startsWith("Cache uses"))).toBe(true);
  });
});

describe("legacy storage migration", () => {
  let root: string;
  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-storage-migrate-"));
  });
  afterEach(() => {
    fs.rmSync(root, { recursive: true, force: true });
  });

  it("moves scattered legacy paths into canonical subdirectories once", () => {
    writeFile(root, ".utils/voice-models/m.bin", 10);
    writeFile(root, ".utils/esbuild", 5);
    writeFile(root, "repo-map/abc.json", 4);
    writeFile(root, "tool-output/t.txt", 3);

    const first = migrateLegacyStorage(root);
    expect(first.errors).toEqual([]);
    expect(first.moved.map((m) => m.to).sort()).toEqual([
      "cache/tool-output",
      "cache/utils",
      "index/repo-map",
      "models/voice",
    ]);
    expect(fs.existsSync(path.join(root, "models/voice/m.bin"))).toBe(true);
    expect(fs.existsSync(path.join(root, "cache/utils/esbuild"))).toBe(true);
    expect(fs.existsSync(path.join(root, "index/repo-map/abc.json"))).toBe(
      true,
    );
    expect(fs.existsSync(path.join(root, "cache/tool-output/t.txt"))).toBe(
      true,
    );
    expect(fs.existsSync(path.join(root, ".utils"))).toBe(false);

    const second = migrateLegacyStorage(root);
    expect(second.moved).toEqual([]);
  });

  it("skips a move when the destination already exists, leaving the source readable", () => {
    writeFile(root, "models/voice/new.bin", 1);
    writeFile(root, ".utils/voice-models/old.bin", 1);
    const result = migrateLegacyStorage(root);
    expect(result.moved).toEqual([]);
    expect(result.skipped.length).toBeGreaterThan(0);
    expect(fs.existsSync(path.join(root, ".utils/voice-models/old.bin"))).toBe(
      true,
    );
  });

  it("reads voice models from either location", () => {
    writeFile(root, ".utils/voice-models/old.bin", 1);
    expect(storageVoiceModelsDir(root, { forRead: true })).toBe(
      path.join(root, ".utils", "voice-models"),
    );
    writeFile(root, "models/voice/new.bin", 1);
    expect(storageVoiceModelsDir(root, { forRead: true })).toBe(
      path.join(root, "models", "voice"),
    );
  });
});

describe("storage limits", () => {
  let root: string;
  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-storage-limits-"));
  });
  afterEach(() => {
    fs.rmSync(root, { recursive: true, force: true });
  });

  it("uses defaults, settings and env overrides in that order", () => {
    const initial = resolveStorageLimits(root, {});
    expect(initial.limits).toEqual({
      indexMaxBytes: DEFAULT_INDEX_MAX_BYTES,
      cacheMaxBytes: DEFAULT_CACHE_MAX_BYTES,
    });
    expect(initial.sources).toEqual({ index: "default", cache: "default" });

    fs.writeFileSync(
      path.join(root, "settings.json"),
      JSON.stringify({
        storage: { indexMaxBytes: "100MiB", cacheMaxBytes: 1024 * 1024 },
      }),
    );
    const fromSettings = resolveStorageLimits(root, {});
    expect(fromSettings.limits.indexMaxBytes).toBe(100 * 1024 * 1024);
    expect(fromSettings.limits.cacheMaxBytes).toBe(1024 * 1024);
    expect(fromSettings.sources).toEqual({
      index: "settings",
      cache: "settings",
    });

    const fromEnv = resolveStorageLimits(root, {
      TNT_INDEX_MAX_BYTES: "2048",
    });
    expect(fromEnv.limits.indexMaxBytes).toBe(2048);
    expect(fromEnv.limits.cacheMaxBytes).toBe(1024 * 1024);
    expect(fromEnv.sources.index).toBe("env");
  });

  it("ignores invalid values and reports why", () => {
    const resolved = resolveStorageLimits(root, {
      TNT_INDEX_MAX_BYTES: "lots",
    });
    expect(resolved.limits.indexMaxBytes).toBe(DEFAULT_INDEX_MAX_BYTES);
    expect(resolved.errors.length).toBe(1);
  });
});

describe("storage caps", () => {
  let root: string;
  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-storage-caps-"));
  });
  afterEach(() => {
    fs.rmSync(root, { recursive: true, force: true });
  });

  it("evicts the oldest cache files until under the cap", async () => {
    writeFile(root, "cache/old.bin", 60, 1000);
    writeFile(root, "cache/mid.bin", 60, 2000);
    writeFile(root, "cache/new.bin", 60, 3000);
    const report = await enforceStorageCaps(root, {
      env: {},
      limits: { indexMaxBytes: 1000, cacheMaxBytes: 100 },
    });
    expect(report.actions.map((a) => a.relativePath)).toEqual([
      "cache/old.bin",
      "cache/mid.bin",
    ]);
    expect(report.after.cacheBytes).toBeLessThanOrEqual(100);
    expect(fs.existsSync(path.join(root, "cache/new.bin"))).toBe(true);
    expect(fs.existsSync(path.join(root, "cache/old.bin"))).toBe(false);
  });

  it("drops disposable index caches before the code index", async () => {
    writeFile(root, "index/autocompleteCache.sqlite", 60);
    writeFile(root, "index/docs.sqlite", 60);
    writeFile(root, "index/index.sqlite", 100);
    writeFile(root, "index/repo-map/a.json", 40);
    const report = await enforceStorageCaps(root, {
      env: {},
      limits: { indexMaxBytes: 150, cacheMaxBytes: 1000 },
    });
    // 260 bytes total, need to free 110: the 3 cache artifacts (160) suffice.
    expect(report.degraded).toBe(false);
    expect(report.actions.every((a) => a.reason === "index-cache")).toBe(true);
    expect(fs.existsSync(path.join(root, "index/index.sqlite"))).toBe(true);
    expect(report.after.indexBytes).toBeLessThanOrEqual(150);
  });

  it("degrades by dropping the code index when disposable caches are not enough", async () => {
    writeFile(root, "index/index.sqlite", 200);
    writeFile(root, "index/index.sqlite-wal", 20);
    const report = await enforceStorageCaps(root, {
      env: {},
      limits: { indexMaxBytes: 100, cacheMaxBytes: 1000 },
    });
    expect(report.degraded).toBe(true);
    expect(fs.existsSync(path.join(root, "index/index.sqlite"))).toBe(false);
    expect(fs.existsSync(path.join(root, "index/index.sqlite-wal"))).toBe(
      false,
    );
    expect(report.warnings.some((w) => w.includes("dropped"))).toBe(true);
  });

  it("dry run reports the plan without deleting anything", async () => {
    writeFile(root, "cache/a.bin", 200);
    const report = await enforceStorageCaps(root, {
      env: {},
      limits: { indexMaxBytes: 1000, cacheMaxBytes: 50 },
      dryRun: true,
    });
    expect(report.actions.length).toBe(1);
    expect(fs.existsSync(path.join(root, "cache/a.bin"))).toBe(true);
  });

  it("runs automatically at most once a day and can be disabled", async () => {
    writeFile(root, "cache/a.bin", 200);
    const now = Date.parse("2026-12-24T00:00:00Z");
    const env = { TNT_CACHE_MAX_BYTES: "50" };
    const first = await maybeEnforceStorageCaps(root, { env, now });
    expect(first.ran).toBe(true);
    expect(first.report?.actions.length).toBe(1);
    const second = await maybeEnforceStorageCaps(root, {
      env,
      now: now + 1000,
    });
    expect(second.ran).toBe(false);
    expect(second.reason).toBe("not-due");
    const disabled = await maybeEnforceStorageCaps(root, {
      env: { ...env, TNT_STORAGE_CAPS: "off" },
      now: now + 2 * 24 * 60 * 60 * 1000,
    });
    expect(disabled.reason).toBe("disabled");
  });
});

describe("storage category deletion", () => {
  let root: string;
  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-storage-delete-"));
  });
  afterEach(() => {
    fs.rmSync(root, { recursive: true, force: true });
  });

  it("deletes only the selected category", () => {
    writeFile(root, "cache/a.bin", 100);
    writeFile(root, "logs/l.log", 50);
    writeFile(root, "settings.json", 10);
    const result = deleteStorageCategory(root, "cache");
    expect(result.freedBytes).toBe(100);
    expect(fs.existsSync(path.join(root, "cache"))).toBe(false);
    expect(fs.existsSync(path.join(root, "logs/l.log"))).toBe(true);
    expect(fs.existsSync(path.join(root, "settings.json"))).toBe(true);
  });

  it("handles the mixed legacy .utils root without deleting models", () => {
    writeFile(root, ".utils/voice-models/m.bin", 100);
    writeFile(root, ".utils/esbuild", 50);
    const result = deleteStorageCategory(root, "cache");
    expect(result.freedBytes).toBe(50);
    expect(fs.existsSync(path.join(root, ".utils/voice-models/m.bin"))).toBe(
      true,
    );
    expect(fs.existsSync(path.join(root, ".utils/esbuild"))).toBe(false);
  });

  it("rejects unknown and non-deletable categories", () => {
    writeFile(root, "cli/package/bin", 10);
    expect(
      deleteStorageCategory(root, "install" as never).errors.length,
    ).toBeGreaterThan(0);
    expect(
      deleteStorageCategory(root, "other" as never).errors.length,
    ).toBeGreaterThan(0);
    expect(
      deleteStorageCategories(root, ["install" as never]).errors.length,
    ).toBeGreaterThan(0);
    expect(fs.existsSync(path.join(root, "cli/package/bin"))).toBe(true);
  });

  it("deletes every deletable category for clean-all", () => {
    writeFile(root, "sessions/a", 10);
    writeFile(root, "settings.json", 1);
    writeFile(root, "unknown.bin", 5);
    writeFile(root, "cli/program", 10);
    const result = deleteAllDeletableCategories(root);
    expect(result.freedBytes).toBe(11);
    expect(fs.existsSync(path.join(root, "other.bin"))).toBe(false);
    expect(fs.existsSync(path.join(root, "unknown.bin"))).toBe(true);
    expect(fs.existsSync(path.join(root, "cli/program"))).toBe(true);
  });
});

describe("uninstall", () => {
  let tmp: string;
  beforeEach(() => {
    tmp = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-uninstall-"));
  });
  afterEach(() => {
    fs.rmSync(tmp, { recursive: true, force: true });
  });

  it("keeps user data by default and removes the installed program", () => {
    const root = path.join(tmp, ".tnt");
    const home = path.join(tmp, "home");
    const installDir = path.join(root, "cli", "package");
    const binLink = path.join(home, ".local", "bin", "tnt");
    fs.mkdirSync(installDir, { recursive: true });
    fs.writeFileSync(path.join(installDir, "tnt.js"), "//");
    fs.mkdirSync(path.dirname(binLink), { recursive: true });
    fs.writeFileSync(binLink, "#!/usr/bin/env node");
    fs.mkdirSync(path.join(root, "sessions"), { recursive: true });
    fs.writeFileSync(path.join(root, "sessions", "s.jsonl"), "chat");

    const plan = planUninstall({ root, home, platform: "linux", env: {} });
    expect(plan.installDirs[0].exists).toBe(true);
    expect(plan.binLinks[0].exists).toBe(true);
    expect(plan.purge).toBe(false);

    const result = runUninstall(plan);
    expect(result.errors).toEqual([]);
    expect(fs.existsSync(path.join(root, "cli"))).toBe(false);
    expect(fs.existsSync(binLink)).toBe(false);
    expect(fs.existsSync(path.join(root, "sessions", "s.jsonl"))).toBe(true);
    expect(result.keptDataBytes).toBe(4);
  });

  it("purges configuration and all data when asked", () => {
    const root = path.join(tmp, ".tnt");
    const home = path.join(tmp, "home");
    fs.mkdirSync(path.join(root, "cli", "package"), { recursive: true });
    fs.writeFileSync(path.join(root, "settings.json"), "{}");
    fs.mkdirSync(path.join(root, "sessions"), { recursive: true });
    fs.writeFileSync(path.join(root, "sessions", "s.jsonl"), "chat");
    const plan = planUninstall({
      root,
      home,
      platform: "linux",
      env: {},
      purge: true,
    });
    expect(plan.dataBytes).toBeGreaterThan(0);
    const result = runUninstall(plan);
    expect(result.errors).toEqual([]);
    expect(fs.existsSync(root)).toBe(false);
  });

  it("supports the Windows install layout", () => {
    const root = path.join(tmp, ".tnt");
    const home = path.join(tmp, "home");
    const localAppData = path.join(home, "AppData", "Local");
    const installDir = path.join(localAppData, "tnt", "cli");
    fs.mkdirSync(installDir, { recursive: true });
    const plan = planUninstall({
      root,
      home,
      platform: "win32",
      env: { LOCALAPPDATA: localAppData },
    });
    expect(plan.installDirs[0].path).toBe(installDir);
    expect(plan.installDirs[0].exists).toBe(true);
  });
});

describe("storage session files", () => {
  let root: string;
  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-storage-sessions-"));
  });
  afterEach(() => {
    fs.rmSync(root, { recursive: true, force: true });
  });

  it("lists CLI directories and VS Code files with sizes and titles", () => {
    writeFile(root, "sessions/cli-1/session.jsonl", 120);
    writeFile(
      root,
      "sessions/cli-1/meta.json",
      JSON.stringify({ sessionId: "cli-1", title: "CLI chat" }).length,
    );
    fs.writeFileSync(
      path.join(root, "sessions/cli-1/meta.json"),
      JSON.stringify({
        sessionId: "cli-1",
        title: "CLI chat",
        updatedAt: "2026-12-20T10:00:00.000Z",
      }),
    );
    writeFile(root, "sessions/vs-1.json", 60);
    fs.writeFileSync(
      path.join(root, "sessions/sessions.json"),
      JSON.stringify([
        { sessionId: "vs-1", title: "VS chat", dateCreated: "1700000000000" },
      ]),
    );
    const sessions = listStorageSessions(root);
    expect(sessions.length).toBe(2);
    const cli = sessions.find((entry) => entry.id === "cli-1");
    expect(cli?.kind).toBe("cli-dir");
    expect(cli?.title).toBe("CLI chat");
    expect(cli?.sizeBytes).toBeGreaterThan(120);
    const vs = sessions.find((entry) => entry.id === "vs-1");
    expect(vs?.kind).toBe("vscode-file");
    expect(vs?.title).toBe("VS chat");
    expect(vs?.sizeBytes).toBe(60);
  });

  it("moves a deleted session to the trash and prunes the VS Code index", () => {
    writeFile(root, "sessions/vs-1.json", 60);
    writeFile(root, "sessions/keep.json", 10);
    fs.writeFileSync(
      path.join(root, "sessions/sessions.json"),
      JSON.stringify([{ sessionId: "vs-1" }, { sessionId: "keep" }]),
    );
    const result = deleteStorageSession(
      root,
      { id: "vs-1", kind: "vscode-file" },
      { now: Date.parse("2026-12-24T00:00:00Z") },
    );
    expect(result.ok).toBe(true);
    expect(fs.existsSync(path.join(root, "sessions/vs-1.json"))).toBe(false);
    expect(fs.existsSync(result.trashedTo as string)).toBe(true);
    expect(fs.existsSync(path.join(root, "sessions/keep.json"))).toBe(true);
    const index = JSON.parse(
      fs.readFileSync(path.join(root, "sessions/sessions.json"), "utf8"),
    );
    expect(index).toEqual([{ sessionId: "keep" }]);
  });

  it("refuses a leased session and reports a missing one", () => {
    writeFile(root, "sessions/busy/session.jsonl", 10);
    fs.writeFileSync(
      path.join(root, "sessions/busy/lock"),
      JSON.stringify({ pid: process.pid }),
    );
    const trashed = deleteStorageSession(root, { id: "busy" });
    expect(trashed.ok).toBe(false);
    expect(trashed.error).toMatch(/open in another process/);
    expect(fs.existsSync(path.join(root, "sessions/busy/session.jsonl"))).toBe(
      true,
    );
    const missing = deleteStorageSession(root, { id: "nope" });
    expect(missing.ok).toBe(false);
    expect(missing.error).toMatch(/not found/);
  });
});
