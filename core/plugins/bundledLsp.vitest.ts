import fs from "node:fs";
import os from "node:os";
import path from "node:path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import {
  BUILTIN_MARKETPLACE_NAME,
  BUNDLED_LSP_PLUGIN_NAME,
  getBuiltinMarketplaceRecord,
} from "./bundledMarketplace.js";
import { BUNDLED_LSP_SERVERS } from "./bundledLspServers.js";
import { loadMarketplaceCatalogs } from "./discover.js";
import { invalidatePluginCache, loadAllPlugins } from "./loader.js";
import { MarketplaceDeps } from "./marketplaceSources.js";
import { installPluginWithDependencies } from "./pluginInstall.js";

let pluginsDir: string;
let globalDir: string;
let homeDir: string;
let previousPluginsDir: string | undefined;
let previousGlobalDir: string | undefined;
let previousHome: string | undefined;

function deps(): MarketplaceDeps {
  return {
    gitAvailable: () => false,
    sshConfiguredForGitHub: async () => false,
    async fetchJson() {
      throw new Error("no fetch in these tests");
    },
    async run() {
      return { code: 0, stdout: "", stderr: "" };
    },
  };
}

beforeEach(() => {
  previousPluginsDir = process.env.TNT_PLUGINS_DIR;
  previousGlobalDir = process.env.TNT_GLOBAL_DIR;
  previousHome = process.env.HOME;
  pluginsDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-bundled-lsp-"));
  globalDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-bundled-lsp-global-"));
  homeDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-bundled-lsp-home-"));
  process.env.TNT_PLUGINS_DIR = pluginsDir;
  process.env.TNT_GLOBAL_DIR = globalDir;
  process.env.HOME = homeDir;
  process.env.TNT_CLAUDE_PLUGINS_DIR = path.join(homeDir, "empty");
  invalidatePluginCache();
});

afterEach(() => {
  invalidatePluginCache();
  const restore = (key: string, value: string | undefined) => {
    if (value === undefined) delete process.env[key];
    else process.env[key] = value;
  };
  restore("TNT_PLUGINS_DIR", previousPluginsDir);
  restore("TNT_GLOBAL_DIR", previousGlobalDir);
  restore("HOME", previousHome);
  delete process.env.TNT_CLAUDE_PLUGINS_DIR;
  fs.rmSync(pluginsDir, { recursive: true, force: true });
  fs.rmSync(globalDir, { recursive: true, force: true });
  fs.rmSync(homeDir, { recursive: true, force: true });
});

describe("the bundled LSP plugin", () => {
  it("ships presets for the common language servers", () => {
    for (const name of [
      "typescript-language-server",
      "pyright",
      "gopls",
      "rust-analyzer",
      "clangd",
      "jdtls",
    ]) {
      expect(BUNDLED_LSP_SERVERS[name]).toBeDefined();
    }
    expect(BUNDLED_LSP_SERVERS["rust-analyzer"].command).toBe("rust-analyzer");
    expect(BUNDLED_LSP_SERVERS["rust-analyzer"].rootMarkers).toContain(
      "Cargo.toml",
    );
    expect(
      BUNDLED_LSP_SERVERS["typescript-language-server"].extensionToLanguage,
    ).toMatchObject({ ".ts": "typescript", ".tsx": "typescriptreact" });
    expect(BUNDLED_LSP_SERVERS.gopls.rootMarkers).toEqual(
      expect.arrayContaining(["go.mod", "go.work"]),
    );
    expect(BUNDLED_LSP_SERVERS.clangd.rootMarkers).toContain(
      "compile_commands.json",
    );
    expect(BUNDLED_LSP_SERVERS.pyright.rootMarkers).toContain("pyproject.toml");
  });

  it("lists a bundled marketplace catalogue even when none is registered", () => {
    const catalogs = loadMarketplaceCatalogs();
    const bundled = catalogs.find(
      (catalog) => catalog.marketplace === BUILTIN_MARKETPLACE_NAME,
    );
    expect(bundled?.plugins.map((plugin) => plugin.name)).toContain(
      BUNDLED_LSP_PLUGIN_NAME,
    );
    const record = getBuiltinMarketplaceRecord();
    expect(fs.existsSync(record.installLocation)).toBe(true);
  });

  it("declares nothing until the plugin is installed", () => {
    expect(loadAllPlugins().lspServers).toEqual([]);
  });

  it("declares its servers as a normal plugin once installed", async () => {
    const plan = await installPluginWithDependencies(
      BUILTIN_MARKETPLACE_NAME,
      BUNDLED_LSP_PLUGIN_NAME,
      deps(),
    );
    const installed = plan.installed[plan.installed.length - 1];
    expect(installed.id).toBe(
      `${BUNDLED_LSP_PLUGIN_NAME}@${BUILTIN_MARKETPLACE_NAME}`,
    );

    const servers = loadAllPlugins().lspServers;
    const names = servers.map((server) => server.name);
    expect(names).toContain("lsp-typescript-language-server");
    expect(names).toContain("lsp-rust-analyzer");
    expect(names).toContain("lsp-gopls");
    const rust = servers.find((server) => server.name === "lsp-rust-analyzer");
    expect(rust?.config.command).toBe("rust-analyzer");
    expect(rust?.config.rootMarkers).toContain("Cargo.toml");
    expect(rust?.config.extensionToLanguage).toMatchObject({ ".rs": "rust" });
  });
});
