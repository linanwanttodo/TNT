import fs from "fs";
import os from "os";
import path from "path";

import {
  addSettingsPolicyRule,
  applyContextSettingsToEnv,
  loadPermissionPoliciesFromSettings,
  loadSettings,
  resolveContextSettings,
  settingsPermissionsToPolicies,
  settingsPath,
} from "core/config/settings.js";
import { trustProject } from "core/config/trust.js";
import { describe, expect, it, beforeEach, afterAll, vi } from "vitest";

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
      // top-level defaultMode normalizes into permissions.defaultMode
      defaultMode: "plan",
    });
    expect(settings.locale).toBe("zh-CN");
    expect(settings.language).toBe("zh-CN");
    expect(settings.defaultMode).toBe("plan");
    expect(settings.permissions?.defaultMode).toBe("plan");
  });

  it("reads the advisor settings and drops invalid modes", () => {
    write({ advisor: { mode: "model", model: "strong" } });
    expect(loadSettings().advisor).toEqual({
      mode: "model",
      model: "strong",
    });

    write({ advisor: { mode: "bogus", model: "strong" } });
    expect(loadSettings().advisor).toEqual({ model: "strong" });
  });

  it("keeps model fields: settings is the unified home now", () => {
    write({
      model: "claude",
      models: [{ name: "x", provider: "anthropic" }],
      permissions: { allow: ["Read"] },
    });

    const settings = loadSettings();
    expect(settings.permissions).toEqual({ allow: ["Read"] });
    expect(settings.model).toBe("claude");
    expect(settings.models).toEqual([{ name: "x", provider: "anthropic" }]);
  });

  it("reads permissions.defaultMode and projects it for old consumers", () => {
    write({
      permissions: {
        allow: ["Read"],
        defaultMode: "acceptEdits",
        additionalDirectories: ["/tmp"],
      },
    });

    const settings = loadSettings();

    expect(settings.permissions).toEqual({
      allow: ["Read"],
      defaultMode: "acceptEdits",
      additionalDirectories: ["/tmp"],
    });
    expect(settings.defaultMode).toBe("acceptEdits");
  });

  it("normalizes locale to language and applies env without overriding", () => {
    process.env.TNT_SETTINGS_TEST_ENV = "from-shell";
    write({
      locale: "zh",
      env: {
        TNT_SETTINGS_TEST_ENV: "from-settings",
        TNT_SETTINGS_TEST_NEW: "injected",
      },
    });

    const settings = loadSettings();
    expect(settings.language).toBe("zh-CN");
    expect(settings.locale).toBe("zh-CN");
    expect(process.env.TNT_SETTINGS_TEST_ENV).toBe("from-shell");
    expect(process.env.TNT_SETTINGS_TEST_NEW).toBe("injected");
    delete process.env.TNT_SETTINGS_TEST_ENV;
    delete process.env.TNT_SETTINGS_TEST_NEW;
  });

  it("degrades per field instead of dropping the whole file", () => {
    write({
      permissions: { allow: ["Read"], ask: "not-a-list" },
      outputStyle: "concise",
    });

    const settings = loadSettings();
    expect(settings.outputStyle).toBe("concise");
    expect(settings.permissions?.allow).toEqual(["Read"]);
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

  it("fails closed when a deny entry is dropped as invalid (I8)", () => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    try {
      write({
        permissions: { allow: ["Read"], deny: ["Bash", 42] },
      });
      const policies = loadPermissionPoliciesFromSettings();
      // Surviving deny stays, the allow is dropped, and ask-everything
      // beats the default allows until the file is fixed.
      expect(policies).toContainEqual({ tool: "Bash", permission: "exclude" });
      expect(policies).not.toContainEqual({
        tool: "Read",
        permission: "allow",
      });
      expect(policies?.[policies.length - 1]).toEqual({
        tool: "*",
        permission: "ask",
      });
      expect(warn.mock.calls.flat().join(" ")).toContain("failing closed");
    } finally {
      warn.mockRestore();
    }
  });

  it("fails closed on malformed settings.json instead of losing deny (I8)", () => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    try {
      fs.writeFileSync(settingsPath(), "{ not json", "utf-8");
      // Legacy YAML must not resurrect stale allows underneath either.
      fs.writeFileSync(
        path.join(process.env.TNT_GLOBAL_DIR!, "permissions.yaml"),
        "allow:\n  - Bash\n",
        "utf-8",
      );
      expect(loadPermissionPoliciesFromSettings()).toEqual([
        { tool: "*", permission: "ask" },
      ]);
    } finally {
      warn.mockRestore();
    }
  });

  it("addSettingsPolicyRule refuses to overwrite malformed settings (I8)", async () => {
    const malformed = '{ "permissions": { "deny": ["Bash"] }, ';
    fs.writeFileSync(settingsPath(), malformed, "utf-8");
    await expect(addSettingsPolicyRule("Read")).rejects.toThrow(/malformed/);
    expect(fs.readFileSync(settingsPath(), "utf-8")).toBe(malformed);
  });

  it("addSettingsPolicyRule refuses a non-array allow list (I8)", async () => {
    write({ permissions: { allow: "Read", deny: ["Bash"] } });
    const before = fs.readFileSync(settingsPath(), "utf-8");
    await expect(addSettingsPolicyRule("Write")).rejects.toThrow(
      /not an array of strings/,
    );
    expect(fs.readFileSync(settingsPath(), "utf-8")).toBe(before);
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

  it("reads the global context window override and drops invalid values", () => {
    expect(
      resolveContextSettings({ context: { contextWindow: 1_000_000 } }, {})
        .contextWindow,
    ).toBe(1_000_000);
    expect(resolveContextSettings({}, {}).contextWindow).toBeUndefined();
    for (const value of [0, -1, 1.5, 99_999_999]) {
      expect(
        resolveContextSettings({ context: { contextWindow: value } }, {})
          .contextWindow,
      ).toBeUndefined();
    }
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
