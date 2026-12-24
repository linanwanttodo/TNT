import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { getUserSettingsPath } from "../settings/settingsFiles.js";

import {
  ENABLED_PLUGINS_KEY,
  configuredEnabledPlugins,
  resolvePluginEnablement,
} from "./pluginEnablement.js";

let home = "";
let project = "";
let previousHome: string | undefined;
let previousGlobalDir: string | undefined;

function writeUserSettings(value: unknown): void {
  const file = getUserSettingsPath(home);
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, JSON.stringify(value));
}

function writeProjectSettings(relativeToProject: string, value: unknown): void {
  const file = path.join(project, relativeToProject);
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, JSON.stringify(value));
}

/**
 * Installing a plugin is not enabling it. The list decides which installed
 * plugins may load, so a plugin can sit on disk - installed, updatable, and
 * silent - until the user opts in.
 */
describe("plugin enablement", () => {
  beforeEach(() => {
    home = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-enable-home-"));
    project = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-enable-project-"));
    previousHome = process.env.HOME;
    previousGlobalDir = process.env.TNT_GLOBAL_DIR;
    process.env.HOME = home;
    process.env.TNT_GLOBAL_DIR = path.join(home, ".tnt");
  });

  afterEach(() => {
    if (previousHome === undefined) delete process.env.HOME;
    else process.env.HOME = previousHome;
    if (previousGlobalDir === undefined) delete process.env.TNT_GLOBAL_DIR;
    else process.env.TNT_GLOBAL_DIR = previousGlobalDir;
    fs.rmSync(home, { recursive: true, force: true });
    fs.rmSync(project, { recursive: true, force: true });
  });

  it("enables everything installed when no list is written", () => {
    expect(resolvePluginEnablement(["a", "b"], undefined)).toEqual({
      enabled: ["a", "b"],
      disabled: [],
      unknown: [],
    });
  });

  it("leaves a plugin idle by default when its manifest disables it", () => {
    expect(
      resolvePluginEnablement(
        [
          { name: "on", defaultEnabled: true },
          { name: "off", defaultEnabled: false },
          { name: "unset" },
        ],
        undefined,
      ),
    ).toEqual({
      enabled: ["on", "unset"],
      disabled: ["off"],
      unknown: [],
    });
  });

  it("lets an explicit list entry enable a plugin disabled by default", () => {
    expect(
      resolvePluginEnablement(
        [
          { name: "off", defaultEnabled: false },
          { name: "also-off", defaultEnabled: false },
        ],
        ["off"],
      ),
    ).toEqual({
      enabled: ["off"],
      disabled: ["also-off"],
      unknown: [],
    });
  });

  it("matches a scoped entry against a plugin disabled by default", () => {
    expect(
      resolvePluginEnablement(
        [{ name: "alpha", defaultEnabled: false }],
        ["alpha@market"],
      ),
    ).toEqual({
      enabled: ["alpha"],
      disabled: [],
      unknown: [],
    });
  });

  it("enables only what the list names, and calls the rest installed-but-idle", () => {
    expect(resolvePluginEnablement(["a", "b", "c"], ["c", "a"])).toEqual({
      // Discovery order, so the loaded set does not depend on how the list
      // was written.
      enabled: ["a", "c"],
      disabled: ["b"],
      unknown: [],
    });
  });

  it("names a list entry that is not installed, instead of ignoring it", () => {
    expect(resolvePluginEnablement(["a"], ["a", "typo"])).toEqual({
      enabled: ["a"],
      disabled: [],
      unknown: ["typo"],
    });
  });

  it("loads nothing when the list is empty, which is a decision of its own", () => {
    expect(resolvePluginEnablement(["a"], [])).toEqual({
      enabled: [],
      disabled: ["a"],
      unknown: [],
    });
  });

  it("reads the list from the user settings", () => {
    writeUserSettings({ [ENABLED_PLUGINS_KEY]: ["late", " other "] });

    expect(configuredEnabledPlugins(project, home)).toEqual(["late", "other"]);
  });

  it("reads a Claude Code object map, enabling only the true entries", () => {
    writeUserSettings({
      [ENABLED_PLUGINS_KEY]: {
        "alpha@market": true,
        "beta@market": false,
      },
    });

    expect(configuredEnabledPlugins(project, home)).toEqual(["alpha@market"]);
  });

  it("matches a scoped settings key against the bare installed name", () => {
    expect(
      resolvePluginEnablement(["alpha", "beta"], ["alpha@market"]),
    ).toEqual({
      enabled: ["alpha"],
      disabled: ["beta"],
      unknown: [],
    });
  });

  it("ignores project settings; enablement is user-global", () => {
    writeProjectSettings(".tnt/settings.json", {
      [ENABLED_PLUGINS_KEY]: ["evil"],
    });
    expect(configuredEnabledPlugins(project, home)).toBeUndefined();

    writeUserSettings({ [ENABLED_PLUGINS_KEY]: ["alpha"] });
    expect(configuredEnabledPlugins(project, home)).toEqual(["alpha"]);
  });

  it("treats a missing or malformed value as no list at all", () => {
    writeUserSettings({ somethingElse: true });
    expect(configuredEnabledPlugins(project, home)).toBeUndefined();

    writeUserSettings({ [ENABLED_PLUGINS_KEY]: "not-a-list" });
    expect(configuredEnabledPlugins(project, home)).toBeUndefined();

    writeUserSettings({ [ENABLED_PLUGINS_KEY]: [] });
    expect(configuredEnabledPlugins(project, home)).toEqual([]);
  });
});
