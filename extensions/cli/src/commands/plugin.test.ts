import fs from "fs";
import os from "os";
import path from "path";

import { runMarketplaceCommand } from "core/plugins/marketplaceCommand.js";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { pluginCommand } from "./plugin.js";

let root: string;
let marketDir: string;
let previousPluginsDir: string | undefined;
let previousGlobalDir: string | undefined;

beforeEach(async () => {
  root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-plugin-cmd-"));
  marketDir = path.join(root, "market");
  const manifest = path.join(marketDir, ".claude-plugin", "marketplace.json");
  fs.mkdirSync(path.dirname(manifest), { recursive: true });
  fs.writeFileSync(
    manifest,
    JSON.stringify({
      name: "local-market",
      owner: { name: "Ops" },
      plugins: [{ name: "formatter", source: "./plugins/formatter" }],
    }),
  );
  const pluginDir = path.join(marketDir, "plugins", "formatter");
  fs.mkdirSync(pluginDir, { recursive: true });
  fs.writeFileSync(
    path.join(pluginDir, "plugin.json"),
    JSON.stringify({ name: "formatter", description: "Formats code" }),
  );

  previousPluginsDir = process.env.TNT_PLUGINS_DIR;
  previousGlobalDir = process.env.TNT_GLOBAL_DIR;
  process.env.TNT_PLUGINS_DIR = path.join(root, "plugins-home");
  process.env.TNT_GLOBAL_DIR = path.join(root, "global");
  await runMarketplaceCommand(["add", "local", `directory:${marketDir}`]);
});

afterEach(() => {
  if (previousPluginsDir === undefined) delete process.env.TNT_PLUGINS_DIR;
  else process.env.TNT_PLUGINS_DIR = previousPluginsDir;
  if (previousGlobalDir === undefined) delete process.env.TNT_GLOBAL_DIR;
  else process.env.TNT_GLOBAL_DIR = previousGlobalDir;
  fs.rmSync(root, { recursive: true, force: true });
});

describe("tnt plugin", () => {
  it("installs with --yes and lists/enables/disables/uninstalls", async () => {
    const lines: string[] = [];
    const print = (text: string) => lines.push(text);

    expect(
      await pluginCommand(["install", "formatter", "--yes"], { print }),
    ).toBe(0);
    expect(lines.join("\n")).toContain("Installed formatter@local");

    expect(await pluginCommand(["list"], { print })).toBe(0);
    expect(lines.join("\n")).toContain("formatter");

    expect(await pluginCommand(["disable", "formatter"], { print })).toBe(0);
    expect(await pluginCommand(["enable", "formatter"], { print })).toBe(0);
    expect(
      await pluginCommand(["uninstall", "formatter@local"], { print }),
    ).toBe(0);
  });

  it("refuses to install without confirmation and exits non-zero", async () => {
    const lines: string[] = [];
    const code = await pluginCommand(["install", "formatter"], {
      print: (text) => lines.push(text),
      // No confirm callback and no TTY under vitest: the trust gate stops.
    });
    expect(code).toBe(1);
    expect(lines.join("\n")).toContain("Plugin source:");
    expect(lines.join("\n")).toContain("--yes");
  });

  it("asks through the confirm callback and honours a no", async () => {
    const lines: string[] = [];
    const code = await pluginCommand(["install", "formatter"], {
      print: (text) => lines.push(text),
      confirm: async (disclosure) => {
        expect(disclosure).toContain("formatter@local");
        return false;
      },
    });
    expect(code).toBe(1);
    expect(lines.join("\n")).toContain("cancelled");
  });

  it("exits non-zero for an unknown plugin", async () => {
    const code = await pluginCommand(["disable", "ghost"], {
      print: () => {},
    });
    expect(code).toBe(1);
  });
});
