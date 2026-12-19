import fs from "fs";
import os from "os";
import path from "path";

import { describe, expect, it, beforeEach, afterAll, vi } from "vitest";

import { logger } from "../utils/logger.js";

import {
  loadPermissionPoliciesFromSettings,
  loadSettings,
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
      // top-level defaultMode normalizes into permissions.defaultMode
      defaultMode: "plan",
    });
    expect(settings.locale).toBe("zh-CN");
    expect(settings.language).toBe("zh-CN");
    expect(settings.defaultMode).toBe("plan");
    expect(settings.permissions?.defaultMode).toBe("plan");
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
});
