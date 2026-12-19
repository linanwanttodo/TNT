import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { addMarketplace } from "./marketplaceManager.js";
import { loadInstalledPlugins } from "./marketplaceRegistry.js";
import { MarketplaceDeps } from "./marketplaceSources.js";
import {
  PluginInstallError,
  describePluginInstallSource,
  installPluginWithDependencies,
} from "./pluginInstall.js";

let pluginsDir: string;
let marketDir: string;
let secondMarketDir: string;
let previousOverride: string | undefined;

function deps(): MarketplaceDeps {
  return {
    gitAvailable: () => false,
    sshConfiguredForGitHub: async () => false,
    async fetchJson() {
      throw new Error("no fetch in these tests");
    },
    async run() {
      throw new Error("no command in these tests");
    },
  };
}

function writePlugin(root: string, name: string): void {
  const dir = path.join(root, "plugins", name);
  fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(
    path.join(dir, "plugin.json"),
    JSON.stringify({ name, description: name }),
  );
}

function writeManifest(
  root: string,
  name: string,
  plugins: { name: string; dependencies?: string[] }[],
  extra: Record<string, unknown> = {},
): void {
  const target = path.join(root, ".claude-plugin", "marketplace.json");
  fs.mkdirSync(path.dirname(target), { recursive: true });
  fs.writeFileSync(
    target,
    JSON.stringify({
      name,
      owner: { name: "Ops" },
      plugins: plugins.map((entry) => ({
        name: entry.name,
        source: `./plugins/${entry.name}`,
        dependencies: entry.dependencies,
      })),
      ...extra,
    }),
  );
}

beforeEach(() => {
  previousOverride = process.env.TNT_PLUGINS_DIR;
  pluginsDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-deps-"));
  marketDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-deps-main-"));
  secondMarketDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-deps-other-"));
  process.env.TNT_PLUGINS_DIR = pluginsDir;
});

afterEach(() => {
  if (previousOverride === undefined) {
    delete process.env.TNT_PLUGINS_DIR;
  } else {
    process.env.TNT_PLUGINS_DIR = previousOverride;
  }
  fs.rmSync(pluginsDir, { recursive: true, force: true });
  fs.rmSync(marketDir, { recursive: true, force: true });
  fs.rmSync(secondMarketDir, { recursive: true, force: true });
});

describe("installing with dependencies", () => {
  it("installs a dependency before the plugin that needs it", async () => {
    writePlugin(marketDir, "formatter");
    writePlugin(marketDir, "reviewer");
    writeManifest(marketDir, "team", [
      { name: "formatter" },
      { name: "reviewer", dependencies: ["formatter"] },
    ]);
    await addMarketplace(
      "team",
      { source: "directory", path: marketDir },
      deps(),
    );

    const plan = await installPluginWithDependencies(
      "team",
      "reviewer",
      deps(),
    );

    expect(plan.installed.map((entry) => entry.id)).toEqual([
      "formatter@team",
      "reviewer@team",
    ]);
    expect(Object.keys(loadInstalledPlugins().plugins).sort()).toEqual([
      "formatter@team",
      "reviewer@team",
    ]);
  });

  it("installs a shared dependency once", async () => {
    writePlugin(marketDir, "shared");
    writePlugin(marketDir, "left");
    writePlugin(marketDir, "right");
    writeManifest(marketDir, "team", [
      { name: "shared" },
      { name: "left", dependencies: ["shared"] },
      { name: "right", dependencies: ["shared"] },
    ]);
    await addMarketplace(
      "team",
      { source: "directory", path: marketDir },
      deps(),
    );

    const plan = await installPluginWithDependencies("team", "right", deps());

    expect(plan.installed.map((entry) => entry.id)).toEqual([
      "shared@team",
      "right@team",
    ]);
  });

  it("refuses a dependency cycle instead of looping", async () => {
    writePlugin(marketDir, "first");
    writePlugin(marketDir, "second");
    writeManifest(marketDir, "team", [
      { name: "first", dependencies: ["second"] },
      { name: "second", dependencies: ["first"] },
    ]);
    await addMarketplace(
      "team",
      { source: "directory", path: marketDir },
      deps(),
    );

    await expect(
      installPluginWithDependencies("team", "first", deps()),
    ).rejects.toThrow(/Dependency cycle/);
  });

  it("names a dependency the marketplace does not have", async () => {
    writePlugin(marketDir, "reviewer");
    writeManifest(marketDir, "team", [
      { name: "reviewer", dependencies: ["missing"] },
    ]);
    await addMarketplace(
      "team",
      { source: "directory", path: marketDir },
      deps(),
    );

    await expect(
      installPluginWithDependencies("team", "reviewer", deps()),
    ).rejects.toThrow(/no plugin named missing/);
  });

  it("refuses a dependency in another marketplace by default", async () => {
    writePlugin(marketDir, "reviewer");
    writePlugin(secondMarketDir, "helper");
    writeManifest(secondMarketDir, "other", [{ name: "helper" }]);
    writeManifest(marketDir, "team", [
      { name: "reviewer", dependencies: ["helper@other"] },
    ]);
    await addMarketplace(
      "team",
      { source: "directory", path: marketDir },
      deps(),
    );
    await addMarketplace(
      "other",
      { source: "directory", path: secondMarketDir },
      deps(),
    );

    await expect(
      installPluginWithDependencies("team", "reviewer", deps()),
    ).rejects.toThrow(/does not allow dependencies/);
  });

  it("allows a declared cross-marketplace dependency", async () => {
    writePlugin(marketDir, "reviewer");
    writePlugin(secondMarketDir, "helper");
    writeManifest(secondMarketDir, "other", [{ name: "helper" }]);
    writeManifest(
      marketDir,
      "team",
      [{ name: "reviewer", dependencies: ["helper@other"] }],
      { allowCrossMarketplaceDependenciesOn: ["other"] },
    );
    await addMarketplace(
      "team",
      { source: "directory", path: marketDir },
      deps(),
    );
    await addMarketplace(
      "other",
      { source: "directory", path: secondMarketDir },
      deps(),
    );

    const plan = await installPluginWithDependencies(
      "team",
      "reviewer",
      deps(),
    );

    expect(plan.installed.map((entry) => entry.id)).toEqual([
      "helper@other",
      "reviewer@team",
    ]);
  });

  it("still refuses a marketplace that is not registered", async () => {
    await expect(
      installPluginWithDependencies("ghost", "reviewer", deps()),
    ).rejects.toThrow(PluginInstallError);
  });

  it("rolls back newly installed dependencies when the main install fails", async () => {
    writePlugin(marketDir, "formatter");
    // "reviewer" is declared but its source directory does not exist, so
    // the dependency installs and the main plugin then fails.
    writeManifest(marketDir, "team", [
      { name: "formatter" },
      { name: "reviewer", dependencies: ["formatter"] },
    ]);
    await addMarketplace(
      "team",
      { source: "directory", path: marketDir },
      deps(),
    );

    await expect(
      installPluginWithDependencies("team", "reviewer", deps()),
    ).rejects.toThrow();

    // Neither the dependency's record nor its files survive: discovery
    // scans the cache tree, so a leftover directory would still load.
    expect(loadInstalledPlugins().plugins).toEqual({});
    const cache = path.join(pluginsDir, "cache", "team", "formatter", "0.0.0");
    expect(fs.existsSync(cache)).toBe(false);
  });

  it("rollback restores a dependency's prior version record and files", async () => {
    writePlugin(marketDir, "formatter");
    writeManifest(marketDir, "team", [
      { name: "formatter" },
      { name: "reviewer", dependencies: ["formatter"] },
    ]);
    await addMarketplace(
      "team",
      { source: "directory", path: marketDir },
      deps(),
    );
    // formatter 0.9.0 was already installed before this attempt; the
    // attempt installs 0.0.0 (no version declared) and then fails on
    // reviewer, whose source directory does not exist.
    const oldPath = path.join(
      pluginsDir,
      "cache",
      "team",
      "formatter",
      "0.9.0",
    );
    fs.mkdirSync(oldPath, { recursive: true });
    fs.writeFileSync(path.join(oldPath, "marker.txt"), "old version");
    fs.writeFileSync(
      path.join(pluginsDir, "installed_plugins.json"),
      JSON.stringify({
        version: 2,
        plugins: {
          "formatter@team": [
            {
              scope: "user",
              installPath: oldPath,
              version: "0.9.0",
              installedAt: "2026-01-01T00:00:00.000Z",
            },
          ],
        },
      }),
    );

    await expect(
      installPluginWithDependencies("team", "reviewer", deps()),
    ).rejects.toThrow();

    const records = loadInstalledPlugins().plugins["formatter@team"];
    expect(records).toHaveLength(1);
    expect(records[0].version).toBe("0.9.0");
    expect(fs.readFileSync(path.join(oldPath, "marker.txt"), "utf-8")).toBe(
      "old version",
    );
    expect(
      fs.existsSync(
        path.join(pluginsDir, "cache", "team", "formatter", "0.0.0"),
      ),
    ).toBe(false);
  });

  it("describe discloses transitive cross-marketplace dependency sources", async () => {
    writePlugin(marketDir, "reviewer");
    writePlugin(secondMarketDir, "helper");
    writeManifest(secondMarketDir, "other", [{ name: "helper" }]);
    writeManifest(
      marketDir,
      "team",
      [{ name: "reviewer", dependencies: ["helper@other"] }],
      { allowCrossMarketplaceDependenciesOn: ["other"] },
    );
    await addMarketplace(
      "team",
      { source: "directory", path: marketDir },
      deps(),
    );
    await addMarketplace(
      "other",
      { source: "directory", path: secondMarketDir },
      deps(),
    );

    const source = describePluginInstallSource("team", "reviewer");
    expect(source.dependencySources).toHaveLength(1);
    expect(source.dependencySources[0].id).toBe("helper@other");
    expect(source.dependencySources[0].marketplace).toBe("other");
    expect(source.dependencySources[0].crossMarketplace).toBe(true);
    expect(source.dependencySources[0].pluginSource).toContain("helper");
  });
});
