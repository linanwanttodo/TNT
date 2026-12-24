import fs from "fs";
import os from "os";
import path from "path";

import { getLocale, setLocale } from "core/i18n/index.js";
import { LspManager, getLspManager } from "core/lsp/manager.js";
import { getBuiltinMarketplaceRecord } from "core/plugins/bundledMarketplace.js";
import { invalidatePluginCache, loadAllPlugins } from "core/plugins/loader.js";
import { installPluginWithDependencies } from "core/plugins/pluginInstall.js";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { handleLsp } from "../ui/commands/handlers/lsp.js";
import { runPluginCommand } from "../ui/commands/handlers/plugins.js";


const SERVER = path.join(process.cwd(), "test-fixtures", "fake-lsp-server.mjs");

let pluginsDir: string;
let workDir: string;
let previousPluginsDir: string | undefined;
let previousLocale: string;

function deps() {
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

async function installBundledPlugin(): Promise<void> {
  const plan = await installPluginWithDependencies("tnt", "lsp", deps());
  const installed = plan.installed[plan.installed.length - 1];
  const lspJson = path.join(installed.installPath, "lsp.json");
  const servers = JSON.parse(fs.readFileSync(lspJson, "utf-8")) as Record<
    string,
    { command: string; args: string[] }
  >;
  for (const server of Object.values(servers)) {
    server.command = "tnt-missing-lsp-binary";
    server.args = [];
  }
  for (const name of ["typescript-language-server", "pyright"]) {
    servers[name].command = process.execPath;
    servers[name].args = [SERVER];
  }
  fs.writeFileSync(lspJson, JSON.stringify(servers));
  invalidatePluginCache();
}

function writeCustomPlugin(lspServers: unknown): void {
  const root = path.join(pluginsDir, "cache", "custom", "mine", "1.0.0");
  fs.mkdirSync(path.join(root, ".claude-plugin"), { recursive: true });
  fs.writeFileSync(
    path.join(root, ".claude-plugin", "plugin.json"),
    JSON.stringify({ name: "mine", lspServers }),
  );
}

function workspaceFile(name: string, content = ""): string {
  const file = path.join(workDir, name);
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, content);
  return file;
}

beforeEach(() => {
  previousPluginsDir = process.env.TNT_PLUGINS_DIR;
  previousLocale = getLocale();
  pluginsDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-lsp-plugin-"));
  workDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-lsp-workspace-"));
  process.env.TNT_PLUGINS_DIR = pluginsDir;
  setLocale("en");
  invalidatePluginCache();
});

afterEach(async () => {
  await getLspManager(workDir).dispose();
  invalidatePluginCache();
  setLocale(previousLocale as never);
  if (previousPluginsDir === undefined) delete process.env.TNT_PLUGINS_DIR;
  else process.env.TNT_PLUGINS_DIR = previousPluginsDir;
  fs.rmSync(pluginsDir, { recursive: true, force: true });
  fs.rmSync(workDir, { recursive: true, force: true });
});

describe("bundled language server plugin", () => {
  it("starts nothing when the plugin is not installed", async () => {
    workspaceFile("tsconfig.json", "{}");
    const tsFile = workspaceFile("a.ts", "const a = 1;\n");

    const count = await getLspManager(workDir).ensureStarted(workDir, tsFile);

    expect(count).toBe(0);
    expect(getLspManager(workDir).runningServers()).toEqual([]);
  });

  it("starts only the server whose language the requested file uses", async () => {
    workspaceFile("tsconfig.json", "{}");
    workspaceFile("pyproject.toml", "");
    const tsFile = workspaceFile("a.ts", "const a = 1;\n");
    const pyFile = workspaceFile("a.py", "x = 1\n");
    await installBundledPlugin();

    const manager = getLspManager(workDir);
    const first = await manager.ensureStarted(workDir, tsFile);
    expect(first).toBe(1);
    expect(manager.runningServers()).toEqual([
      "lsp-typescript-language-server",
    ]);

    const second = await manager.ensureStarted(workDir, pyFile);
    expect(second).toBeGreaterThanOrEqual(1);
    expect(manager.runningServers()).toEqual([
      "lsp-pyright",
      "lsp-typescript-language-server",
    ]);
  });

  it("does not start a server whose root marker is absent", async () => {
    workspaceFile("tsconfig.json", "{}");
    const pyFile = workspaceFile("a.py", "x = 1\n");
    await installBundledPlugin();

    const count = await getLspManager(workDir).ensureStarted(workDir, pyFile);

    expect(count).toBe(0);
  });

  it("coexists with a user plugin and never starts the same name twice", async () => {
    workspaceFile("tsconfig.json", "{}");
    const tsFile = workspaceFile("a.ts", "const a = 1;\n");
    await installBundledPlugin();
    const duplicate = {
      fake: { command: process.execPath, args: [SERVER] },
    };
    writeCustomPlugin([duplicate, duplicate]);

    const manager = getLspManager(workDir);
    await manager.ensureStarted(workDir, tsFile);

    const running = manager.runningServers();
    expect(running).toContain("mine-fake");
    expect(running).toContain("lsp-typescript-language-server");
    expect(running.filter((name) => name === "mine-fake")).toHaveLength(1);
  });

  it("reclaims an idle server and starts it again on the next request", async () => {
    workspaceFile("tsconfig.json", "{}");
    const tsFile = workspaceFile("a.ts", "const BAD = 1;\n");
    await installBundledPlugin();

    const manager = new LspManager(150);
    await manager.ensureStarted(workDir, tsFile);
    expect(manager.runningServers()).toEqual([
      "lsp-typescript-language-server",
    ]);
    await manager.collectDiagnostics(tsFile);

    await new Promise((resolve) => setTimeout(resolve, 350));
    expect(manager.runningServers()).toEqual([]);
    expect(
      manager
        .describeServers(workDir)
        .find((server) => server.name === "lsp-typescript-language-server")
        ?.reclaimed,
    ).toBe(true);

    const diagnostics = await manager.collectDiagnostics(tsFile);
    expect(diagnostics.length).toBeGreaterThan(0);
    expect(manager.runningServers()).toEqual([
      "lsp-typescript-language-server",
    ]);
    await manager.dispose();
  });

  it("describes declared, discovered, running and missing servers in /lsp", async () => {
    workspaceFile("tsconfig.json", "{}");
    workspaceFile("marker.txt", "");
    const tsFile = workspaceFile("a.ts", "const a = 1;\n");
    await installBundledPlugin();
    writeCustomPlugin({
      ghost: {
        command: "tnt-missing-lsp-binary",
        args: ["--stdio"],
        rootMarkers: ["marker.txt"],
        installHint: "npm install -g ghost-lsp",
      },
    });

    const previousCwd = process.cwd();
    process.chdir(workDir);
    try {
      const before = await handleLsp([]);
      expect(before.output).toContain("lsp-typescript-language-server");
      expect(before.output).toContain("discovered, not started");
      expect(before.output).toContain("ghost");
      expect(before.output).toContain("not installed");
      expect(before.output).toContain("npm install -g ghost-lsp");

      await getLspManager(workDir).ensureStarted(workDir, tsFile);
      const after = await handleLsp([]);
      expect(after.output).toContain("running");
    } finally {
      process.chdir(previousCwd);
    }
  });

  it("guides a user with no plugin installed toward the bundled plugin", async () => {
    const previousCwd = process.cwd();
    process.chdir(workDir);
    try {
      const result = await handleLsp([]);
      expect(result.output).toContain("/plugins install lsp@tnt --yes");
      expect(result.output).toContain("lspServers");
    } finally {
      process.chdir(previousCwd);
    }
  });

  it("installs from the bundled marketplace through /plugins install", async () => {
    const outcome = await runPluginCommand(["install", "lsp@tnt", "--yes"]);

    expect(outcome.ok).toBe(true);
    expect(outcome.output).toContain("lsp@tnt");
    expect(loadAllPlugins().lspServers.length).toBeGreaterThan(10);
  });

  it("keeps the bundled marketplace discoverable without a registered one", () => {
    const record = getBuiltinMarketplaceRecord();
    expect(fs.existsSync(record.installLocation)).toBe(true);
    expect(loadAllPlugins().lspServers).toEqual([]);
  });
});
