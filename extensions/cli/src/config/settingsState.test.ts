import fs from "node:fs";
import os from "node:os";
import path from "node:path";

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

describe("settingsState malformed settings.json (audit #20)", () => {
  let root: string;
  let settingsFile: string;

  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-settings-state-"));
    settingsFile = path.join(root, "settings.json");
    vi.stubEnv("TNT_GLOBAL_DIR", root);
    vi.stubEnv("TNT_DISABLE_SETTINGS_MIGRATION", "1");
    vi.resetModules();
  });

  afterEach(() => {
    vi.unstubAllEnvs();
    fs.rmSync(root, { recursive: true, force: true });
  });

  it("refuses to overwrite a malformed file on toggle write", async () => {
    fs.writeFileSync(settingsFile, "{ broken json, keep me");
    const { readSettingsSection, writeSettingsSection } =
      await import("core/config/settingsState.js");
    expect(readSettingsSection("memory")).toBeUndefined();
    writeSettingsSection("memory", { enabled: false });
    expect(fs.readFileSync(settingsFile, "utf-8")).toBe(
      "{ broken json, keep me",
    );
  });

  it("refuses to overwrite a non-object root", async () => {
    fs.writeFileSync(settingsFile, '["not", "an", "object"]');
    const { writeSettingsSection } =
      await import("core/config/settingsState.js");
    writeSettingsSection("skills", { disabled: [] });
    expect(fs.readFileSync(settingsFile, "utf-8")).toBe(
      '["not", "an", "object"]',
    );
  });

  it("still writes when the file is missing or valid, preserving keys", async () => {
    const { readSettingsSection, writeSettingsSection } =
      await import("core/config/settingsState.js");
    writeSettingsSection("memory", { enabled: true });
    expect(JSON.parse(fs.readFileSync(settingsFile, "utf-8"))).toEqual({
      memory: { enabled: true },
    });
    fs.writeFileSync(
      settingsFile,
      JSON.stringify({ language: "zh-CN", memory: { enabled: true } }),
    );
    writeSettingsSection("commands", { disabled: ["x"] });
    expect(JSON.parse(fs.readFileSync(settingsFile, "utf-8"))).toEqual({
      language: "zh-CN",
      memory: { enabled: true },
      commands: { disabled: ["x"] },
    });
    expect(readSettingsSection("language")).toBe("zh-CN");
  });
});
