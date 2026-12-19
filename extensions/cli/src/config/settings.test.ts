import fs from "fs";
import os from "os";
import path from "path";

import { describe, expect, it, beforeEach, afterAll, vi } from "vitest";

import { logger } from "../utils/logger.js";

import {
  applyContextSettingsToEnv,
  loadPermissionPoliciesFromSettings,
  loadSettings,
  resolveContextSettings,
  settingsPermissionsToPolicies,
  settingsPath,
} from "./settings.js";
import { trustProject } from "./trust.js";

describe("settings.json", () => {
  const previousHome = process.env.TNT_GLOBAL_DIR;

  beforeEach(() => {
    process.env.TNT_GLOBAL_DIR = fs.mkdtempSync(
      path.join(os.tmpdir(), "tnt-settings-"),
    );
  });

  afterAll(() => {
    if (previousHome === undefined) {
      delete process.env.TNT_GLOBAL_DIR;
    } else {
      process.env.TNT_GLOBAL_DIR = previousHome;
    }
  });

  const write = (value: unknown) =>
    fs.writeFileSync(settingsPath(), JSON.stringify(value), "utf-8");

  it("reads the user settings", () => {
    write({
      permissions: { allow: ["Read"], ask: ["Write"], deny: ["Bash"] },
      env: { TNT_LOG_LEVEL: "debug" },
      locale: "zh-CN",
      outputStyle: "concise",
      defaultMode: "plan",
    });

    const settings = loadSettings();
    expect(settings.permissions).toEqual({
      allow: ["Read"],
      ask: ["Write"],
      deny: ["Bash"],
    });
    expect(settings.locale).toBe("zh-CN");
    expect(settings.defaultMode).toBe("plan");
  });

  it("drops model fields but keeps the rest of the file", () => {
    write({
      model: "claude",
      models: [{ name: "x" }],
      permissions: { allow: ["Read"] },
    });

    const settings = loadSettings();
    expect(settings.permissions).toEqual({ allow: ["Read"] });
    expect("model" in settings).toBe(false);
    expect("models" in settings).toBe(false);
  });

  it("drops model fields without an alarming warning", () => {
    const warn = vi.spyOn(logger, "warn");
    write({ model: "claude", permissions: { allow: ["Read"] } });

    loadSettings();

    expect(warn).not.toHaveBeenCalled();
    warn.mockRestore();
  });

  it("keeps the permission lists when Claude-only keys ride along", () => {
    const warn = vi.spyOn(logger, "warn");
    write({
      permissions: {
        allow: ["Read"],
        defaultMode: "acceptEdits",
        additionalDirectories: ["/tmp"],
      },
    });

    const settings = loadSettings();

    expect(settings.permissions).toEqual({ allow: ["Read"] });
    expect(warn).not.toHaveBeenCalled();
    warn.mockRestore();
  });

  it("maps deny to exclude, most restrictive first", () => {
    const policies = settingsPermissionsToPolicies({
      allow: ["Read"],
      ask: ["Write"],
      deny: ["Bash"],
    });

    expect(policies).toEqual([
      { tool: "Bash", permission: "exclude" },
      { tool: "Write", permission: "ask" },
      { tool: "Read", permission: "allow" },
    ]);
  });

  it("layers a project settings file over the user file", () => {
    write({ permissions: { allow: ["Read"] } });
    const project = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-project-"));
    fs.mkdirSync(path.join(project, ".tnt"));
    fs.writeFileSync(
      path.join(project, ".tnt", "settings.json"),
      JSON.stringify({
        permissions: { deny: ["Bash"] },
        locale: "zh-CN",
        defaultMode: "acceptEdits",
      }),
      "utf-8",
    );
    trustProject(project);

    expect(loadPermissionPoliciesFromSettings(project)).toEqual([
      { tool: "Bash", permission: "exclude" },
      { tool: "Read", permission: "allow" },
    ]);
    expect(loadSettings(project).locale).toBe("zh-CN");
    expect(loadSettings(project).defaultMode).toBe("acceptEdits");
  });

  it("prefers settings permissions over the legacy YAML", () => {
    fs.writeFileSync(
      path.join(process.env.TNT_GLOBAL_DIR!, "permissions.yaml"),
      "allow:\n  - Bash\n",
      "utf-8",
    );
    write({ permissions: { allow: ["Read"] } });

    expect(loadPermissionPoliciesFromSettings()).toEqual([
      { tool: "Read", permission: "allow" },
    ]);
  });

  it("falls back to permissions.yaml for one version", () => {
    fs.writeFileSync(
      path.join(process.env.TNT_GLOBAL_DIR!, "permissions.yaml"),
      "exclude:\n  - Bash\n",
      "utf-8",
    );

    expect(loadPermissionPoliciesFromSettings()).toEqual([
      { tool: "Bash", permission: "exclude" },
    ]);
  });
});

describe("context settings", () => {
  it("defaults to a one-hour cache and the shared thresholds", () => {
    const effective = resolveContextSettings({}, {});
    expect(effective.cacheRetention).toBe("long");
    expect(effective.cacheTtlMs).toBe(3_600_000);
    expect(effective.cacheTtlExplicit).toBe(false);
    expect(effective.compactRatio).toBe(0.9);
    expect(effective.retainRatio).toBe(0.16);
    expect(effective.keepRecentTokens).toBe(32_000);
    expect(effective.defaultContextLength).toBe(200_000);
    expect(effective.ollamaContextLength).toBe(8192);
    expect(effective.contextPolicy.compactRatio).toBe(0.9);
  });

  it("reads cache and context tuning from settings", () => {
    const effective = resolveContextSettings(
      {
        context: {
          cacheTtl: "30m",
          compactRatio: 0.8,
          keepRecentTokens: 16_000,
          reserveTokens: 32_000,
          defaultContextLength: 500_000,
          ollamaContextLength: 32_768,
        },
      },
      {},
    );
    expect(effective.cacheTtlMs).toBe(1_800_000);
    expect(effective.cacheTtlExplicit).toBe(true);
    expect(effective.compactRatio).toBe(0.8);
    expect(effective.keepRecentTokens).toBe(16_000);
    expect(effective.reserveTokens).toBe(32_000);
    expect(effective.defaultContextLength).toBe(500_000);
    expect(effective.ollamaContextLength).toBe(32_768);
  });

  it("lets the environment override settings", () => {
    const effective = resolveContextSettings(
      { context: { cacheRetention: "short", cacheTtlMs: 300_000 } },
      { TNT_CACHE_RETENTION: "long", TNT_CACHE_TTL: "12h" },
    );
    expect(effective.cacheRetention).toBe("long");
    expect(effective.cacheTtlMs).toBe(43_200_000);
  });

  it("drops invalid context fields without losing the file", () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-settings-"));
    process.env.TNT_GLOBAL_DIR = dir;
    fs.writeFileSync(
      settingsPath(),
      JSON.stringify({
        locale: "zh-CN",
        context: {
          cacheRetention: "forever",
          cacheTtlMs: "soon",
          compactRatio: 0.85,
          mystery: true,
        },
      }),
      "utf-8",
    );
    const settings = loadSettings(dir);
    expect(settings.locale).toBe("zh-CN");
    expect(settings.context).toEqual({ compactRatio: 0.85 });
  });

  it("bridges the settings cache request into the environment", () => {
    const environ: Record<string, string | undefined> = {};
    applyContextSettingsToEnv(
      { context: { cacheRetention: "short", cacheTtl: "5m" } },
      environ,
    );
    expect(environ.TNT_CACHE_RETENTION).toBe("short");
    expect(environ.TNT_CACHE_TTL_MS).toBe("300000");

    // A later load replaces its own bridge...
    applyContextSettingsToEnv({ context: { cacheTtlMs: 3_600_000 } }, environ);
    expect(environ.TNT_CACHE_RETENTION).toBeUndefined();
    expect(environ.TNT_CACHE_TTL_MS).toBe("3600000");

    // ...but never overwrites a value the user set themselves.
    environ.TNT_CACHE_TTL_MS = "999";
    applyContextSettingsToEnv({ context: { cacheTtlMs: 60_000 } }, environ);
    expect(environ.TNT_CACHE_TTL_MS).toBe("999");
  });
});
