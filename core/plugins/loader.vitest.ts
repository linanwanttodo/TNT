import * as fs from "fs";
import * as os from "os";
import * as path from "path";

import { getPluginCacheDirectory, getPluginsDirectory } from "./directories.js";
import { env } from "../util/env.js";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import {
  invalidatePluginCache,
  isBlockedMarketplaceName,
  loadAllPlugins,
  selectForcedOutputStyle,
} from "./loader.js";

// The loader reads `~/.claude/plugins` and `~/.claude/settings.json` as
// migration sources; the CLI lane isolates both per worker, so point them at
// empty temp trees rather than at whoever runs this suite.
const claudePluginsDir = fs.mkdtempSync(
  path.join(os.tmpdir(), "tnt-claude-plugins-"),
);
const homeDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-home-"));
process.env.TNT_CLAUDE_PLUGINS_DIR = claudePluginsDir;
process.env.HOME = homeDir;
process.on("exit", () => {
  fs.rmSync(claudePluginsDir, { recursive: true, force: true });
  fs.rmSync(homeDir, { recursive: true, force: true });
});

function writeJson(target: string, value: unknown): void {
  fs.mkdirSync(path.dirname(target), { recursive: true });
  fs.writeFileSync(target, JSON.stringify(value));
}

function writeFile(target: string, value: string): void {
  fs.mkdirSync(path.dirname(target), { recursive: true });
  fs.writeFileSync(target, value);
}

describe("plugin directories", () => {
  it("places plugins under the TNT home", () => {
    expect(getPluginsDirectory()).toBe(path.join(env.continueHome, "plugins"));
  });

  it("honours the cache dir override with tilde expansion", () => {
    const previous = process.env.TNT_PLUGINS_DIR;
    process.env.TNT_PLUGINS_DIR = "~/custom-plugins";
    try {
      expect(getPluginsDirectory()).toBe(
        path.join(os.homedir(), "custom-plugins"),
      );
    } finally {
      if (previous === undefined) {
        delete process.env.TNT_PLUGINS_DIR;
      } else {
        process.env.TNT_PLUGINS_DIR = previous;
      }
    }
  });
});

describe("isBlockedMarketplaceName", () => {
  it("allows the reserved official names", () => {
    expect(isBlockedMarketplaceName("claude-plugins-official")).toBe(false);
  });

  it("blocks names that impersonate the official catalog", () => {
    expect(isBlockedMarketplaceName("claude-official")).toBe(true);
    expect(isBlockedMarketplaceName("official-anthropic-plugins")).toBe(true);
  });

  it("blocks non-ASCII homograph names", () => {
    expect(isBlockedMarketplaceName("аnthropic")).toBe(true);
  });

  it("allows ordinary third-party names", () => {
    expect(isBlockedMarketplaceName("acme-tools")).toBe(false);
  });
});

describe("loadAllPlugins", () => {
  const cacheRoot = getPluginCacheDirectory();
  let created: string[] = [];

  beforeEach(() => {
    created = [];
    invalidatePluginCache();
  });

  afterEach(() => {
    invalidatePluginCache();
    for (const dir of created) {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });

  function installPlugin(
    marketplace: string,
    plugin: string,
    version: string,
  ): string {
    const root = path.join(cacheRoot, marketplace, plugin, version);
    created.push(path.join(cacheRoot, marketplace));
    return root;
  }

  it("returns nothing when no plugins are installed", () => {
    const result = loadAllPlugins();
    expect(Array.isArray(result.plugins)).toBe(true);
    expect(result.plugins.length).toBe(0);
  });

  it("picks up a plugin installed after the memoized load", () => {
    expect(loadAllPlugins().plugins.length).toBe(0);

    const root = installPlugin("acme", "late", "1.0.0");
    writeJson(path.join(root, ".claude-plugin", "plugin.json"), {
      name: "late",
      version: "1.0.0",
      description: "Installed after the first load",
    });

    // The fingerprint watches the cache roots, so a directory-tree change
    // reloads without an explicit invalidation - install cannot go unnoticed.
    expect(loadAllPlugins().plugins.map((p) => p.name)).toContain("late");
  });

  it("picks up an in-place plugin file edit without an explicit invalidation", () => {
    const root = installPlugin("acme", "edited", "1.0.0");
    writeJson(path.join(root, ".claude-plugin", "plugin.json"), {
      name: "edited",
      version: "1.0.0",
      description: "Edited in place",
    });
    writeFile(path.join(root, "commands", "sync.md"), "first body");
    expect(
      loadAllPlugins().commands.find((c) => c.name === "edited:sync")?.content,
    ).toBe("first body");

    // Same root directory, only a nested file changes - the recursive
    // fingerprint must notice it without invalidatePluginCache().
    writeFile(
      path.join(root, "commands", "sync.md"),
      "second body edited longer",
    );
    expect(
      loadAllPlugins().commands.find((c) => c.name === "edited:sync")?.content,
    ).toBe("second body edited longer");
  });

  it("loads manifest, hooks, commands, agents, skills and mcp servers", () => {
    const root = installPlugin("acme", "demo", "1.0.0");

    writeJson(path.join(root, ".claude-plugin", "plugin.json"), {
      name: "demo",
      version: "1.0.0",
      description: "Demo plugin",
      mcpServers: {
        docs: { command: "node", args: ["${CLAUDE_PLUGIN_ROOT}/server.js"] },
      },
    });

    writeJson(path.join(root, "hooks", "hooks.json"), {
      hooks: {
        PreToolUse: [
          {
            matcher: "Bash",
            hooks: [{ type: "command", command: "echo guard" }],
          },
        ],
      },
    });

    writeFile(
      path.join(root, "commands", "sync.md"),
      "Sync the project using ${CLAUDE_PLUGIN_ROOT}",
    );
    writeFile(path.join(root, "agents", "reviewer.md"), "You review code.");
    writeFile(
      path.join(root, "skills", "helper", "SKILL.md"),
      "name: helper\ndescription: Helps out\n",
    );

    const result = loadAllPlugins();

    expect(result.plugins).toHaveLength(1);
    expect(result.plugins[0].id).toBe("demo@acme");
    expect(result.plugins[0].path).toBe(root);

    expect(result.hooks.config.PreToolUse).toHaveLength(1);
    expect(result.hooks.config.PreToolUse[0].matcher).toBe("Bash");

    expect(result.commands[0].name).toBe("demo:sync");
    expect(result.commands[0].content).toContain(root);

    // An agent is named for the plugin that contributed it, the same way a
    // command is: the model asks for it by this name.
    expect(result.agents[0].name).toBe("demo:reviewer");

    expect(result.skills[0].name).toBe("helper");
    expect(result.skills[0].description).toBe("Helps out");

    const mcpServer = result.mcpServers["demo-docs"] as {
      command: string;
      args: string[];
    };
    expect(mcpServer.command).toBe("node");
    // The separator between the plugin root and the script is the plugin
    // author's, so the substituted string can mix spellings; `path.resolve`
    // compares the directory, not the slash.
    expect(path.resolve(mcpServer.args[0])).toBe(path.join(root, "server.js"));
  });

  it("keeps two plugins that both ship agents/reviewer.md apart", () => {
    const first = installPlugin("acme", "one", "1.0.0");
    const second = installPlugin("acme", "two", "1.0.0");
    writeJson(path.join(first, ".claude-plugin", "plugin.json"), {
      name: "one",
    });
    writeJson(path.join(second, ".claude-plugin", "plugin.json"), {
      name: "two",
    });
    writeFile(path.join(first, "agents", "reviewer.md"), "review as one");
    writeFile(path.join(second, "agents", "reviewer.md"), "review as two");

    const result = loadAllPlugins();

    // Under bare names the model could only ever reach whichever plugin the
    // directory scan happened to return first.
    expect(result.agents.map((agent) => agent.name)).toEqual([
      "one:reviewer",
      "two:reviewer",
    ]);
  });

  it("lists contributed files in name order, not in directory order", () => {
    const root = installPlugin("acme", "ordered", "1.0.0");
    writeJson(path.join(root, ".claude-plugin", "plugin.json"), {
      name: "ordered",
    });
    writeFile(path.join(root, "commands", "zeta.md"), "z");
    writeFile(path.join(root, "commands", "alpha.md"), "a");
    writeFile(path.join(root, "commands", "middle.md"), "m");

    const result = loadAllPlugins();

    // A listing the model sees is part of the request; an order that changes
    // between runs cannot stay cached.
    expect(result.commands.map((command) => command.name)).toEqual([
      "ordered:alpha",
      "ordered:middle",
      "ordered:zeta",
    ]);
  });

  it("keeps the first of two files that name the same command", () => {
    const root = installPlugin("acme", "doubled", "1.0.0");
    writeJson(path.join(root, ".claude-plugin", "plugin.json"), {
      name: "doubled",
      commands: ["./commands", "./commands"],
    });
    writeFile(path.join(root, "commands", "sync.md"), "first body");

    const result = loadAllPlugins();

    expect(result.commands).toHaveLength(1);
    expect(result.commands[0].content).toBe("first body");
  });

  it("uses the newest version directory", () => {
    const older = installPlugin("acme", "versioned", "1.0.0");
    const newer = installPlugin("acme", "versioned", "2.0.0");

    writeJson(path.join(older, "plugin.json"), { name: "versioned" });
    writeJson(path.join(newer, "plugin.json"), {
      name: "versioned",
      version: "2.0.0",
    });

    const result = loadAllPlugins();
    const plugin = result.plugins.find((p) => p.name === "versioned");

    expect(plugin?.path).toBe(newer);
    expect(plugin?.version).toBe("2.0.0");
  });

  it("skips a plugin whose manifest is invalid", () => {
    const root = installPlugin("acme", "broken", "1.0.0");
    writeFile(path.join(root, "plugin.json"), "not json");

    const result = loadAllPlugins();
    expect(result.plugins.find((p) => p.name === "broken")).toBeUndefined();
  });

  it("loads manifest output styles and replaces the default scan", () => {
    const root = installPlugin("acme", "stylepack", "1.0.0");

    writeJson(path.join(root, ".claude-plugin", "plugin.json"), {
      name: "stylepack",
      version: "1.0.0",
      outputStyles: "./styles/extra.md",
    });

    // Declaring outputStyles replaces the default directory scan, so this
    // default-directory style must not load.
    writeFile(
      path.join(root, "output-styles", "terse.md"),
      "---\nname: terse\ndescription: Short answers\nforce-for-plugin: true\n---\n\nAnswer in one line.\n",
    );
    writeFile(
      path.join(root, "styles", "extra.md"),
      "Explain your reasoning using ${CLAUDE_PLUGIN_ROOT} notes.",
    );

    const styles = loadAllPlugins().outputStyles.filter(
      (style) => style.plugin === "stylepack",
    );

    expect(styles.map((style) => style.name)).toEqual(["stylepack:extra"]);

    const extra = styles.find((style) => style.name === "stylepack:extra");
    expect(extra?.description).toBe("Output style from stylepack");
    expect(extra?.forceForPlugin).toBeUndefined();
    expect(extra?.prompt).toContain(root);
  });

  it("reads the force flag written as a string", () => {
    const root = installPlugin("acme", "stringflag", "1.0.0");

    writeJson(path.join(root, "plugin.json"), { name: "stringflag" });
    writeFile(
      path.join(root, "output-styles", "loud.md"),
      '---\nforce-for-plugin: "true"\n---\n\nBe loud.\n',
    );

    const styles = loadAllPlugins().outputStyles.filter(
      (style) => style.plugin === "stringflag",
    );

    expect(styles).toHaveLength(1);
    expect(styles[0].forceForPlugin).toBe(true);
  });

  it("selects the forced style and ignores the offered ones", () => {
    const offered = {
      name: "demo:offered",
      plugin: "demo",
      description: "",
      prompt: "offered",
    };
    const forced = {
      name: "demo:forced",
      plugin: "demo",
      description: "",
      prompt: "forced",
      forceForPlugin: true,
    };

    expect(selectForcedOutputStyle([offered])).toBeUndefined();
    expect(selectForcedOutputStyle([offered, forced])?.name).toBe(
      "demo:forced",
    );
  });

  it("loads lsp servers from an inline entry and a config file", () => {
    const root = installPlugin("acme", "lspack", "1.0.0");

    writeJson(path.join(root, ".claude-plugin", "plugin.json"), {
      name: "lspack",
      version: "1.0.0",
      lspServers: [
        {
          typescript: {
            command: "typescript-language-server",
            args: ["--stdio"],
            root: "${CLAUDE_PLUGIN_ROOT}",
          },
        },
        "./lsp/python.json",
      ],
    });
    writeJson(path.join(root, "lsp", "python.json"), {
      pyright: { command: "pyright-langserver", args: ["--stdio"] },
    });

    const servers = loadAllPlugins().lspServers.filter(
      (server) => server.plugin === "lspack",
    );
    const names = servers.map((server) => server.name);

    expect(names).toContain("lspack-typescript");
    expect(names).toContain("lspack-pyright");

    const typescript = servers.find(
      (server) => server.name === "lspack-typescript",
    );
    expect(typescript?.config.command).toBe("typescript-language-server");
    expect(typescript?.config.root).toBe(root);
  });

  it("installs without enabling when the settings list is in charge", () => {
    const root = installPlugin("market", "idle", "1.0.0");
    writeJson(path.join(root, ".claude-plugin", "plugin.json"), {
      name: "idle",
      version: "1.0.0",
      description: "Installed and idle",
    });
    // The real settings file, in this worker's own global directory.
    const settingsFile = path.join(
      process.env.TNT_GLOBAL_DIR as string,
      "settings.json",
    );
    writeJson(settingsFile, { enabledPlugins: ["someone-else", "typo"] });

    try {
      const result = loadAllPlugins();

      // The precondition, so a missing manifest cannot make this pass by itself.
      expect(result.plugins.map((plugin) => plugin.name)).not.toContain("idle");
      expect(result.disabledPlugins).toEqual(["idle"]);
      // Both names in the list are unknown: neither is installed.
      expect(result.unknownEnabledPlugins).toEqual(["someone-else", "typo"]);
    } finally {
      fs.rmSync(settingsFile, { force: true });
    }
  });

  it("loads the same plugin once the list names it", () => {
    // The mirror of the case above: same plugin, a list that allows it.
    const root = installPlugin("market", "allowed", "1.0.0");
    writeJson(path.join(root, ".claude-plugin", "plugin.json"), {
      name: "allowed",
      version: "1.0.0",
      description: "Installed and enabled",
    });

    const result = loadAllPlugins();

    expect(result.plugins.map((plugin) => plugin.name)).toContain("allowed");
    expect(result.disabledPlugins).toEqual([]);
  });
});
