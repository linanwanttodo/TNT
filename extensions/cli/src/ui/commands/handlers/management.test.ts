import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { trustProject } from "../../../config/trust.js";
import { loadHooksConfig } from "../../../hooks/hookConfig.js";
import { invalidatePluginCache } from "../../../plugins/loader.js";

import {
  handleAgents,
  handleConfig,
  handleContext,
  handleHooks,
  handleMemory,
  handlePermissions,
} from "./management.js";

let root: string;
let cwd: string;
let home: string;
let globalDir: string;
const previousEnv: Record<string, string | undefined> = {};

beforeEach(() => {
  root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-management-"));
  cwd = path.join(root, "project");
  home = path.join(root, "home");
  globalDir = path.join(root, "global");
  fs.mkdirSync(cwd, { recursive: true });
  fs.mkdirSync(home, { recursive: true });
  fs.mkdirSync(globalDir, { recursive: true });
  for (const key of ["TNT_GLOBAL_DIR", "TNT_PLUGINS_DIR"]) {
    previousEnv[key] = process.env[key];
  }
  process.env.TNT_GLOBAL_DIR = globalDir;
  process.env.TNT_PLUGINS_DIR = path.join(root, "plugins");
  invalidatePluginCache();
});

afterEach(() => {
  for (const [key, value] of Object.entries(previousEnv)) {
    if (value === undefined) delete process.env[key];
    else process.env[key] = value;
  }
  invalidatePluginCache();
  fs.rmSync(root, { recursive: true, force: true });
});

const deps = () => ({ cwd, homeDir: home });

function writeJson(file: string, value: unknown): void {
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, JSON.stringify(value, null, 2));
}

describe("/config", () => {
  it("sets, gets and unsets a known key in the user layer", () => {
    const set = handleConfig(["set", "defaultMode", "plan"], deps());
    expect(set.output).toContain('Set defaultMode = "plan"');
    expect(
      JSON.parse(
        fs.readFileSync(path.join(globalDir, "settings.json"), "utf-8"),
      ).defaultMode,
    ).toBe("plan");

    const got = handleConfig(["get", "defaultMode"], deps());
    expect(got.output).toContain('defaultMode = "plan"');
    expect(got.output).toContain("settings.json");

    const unset = handleConfig(["unset", "defaultMode"], deps());
    expect(unset.output).toContain("Removed defaultMode");
    expect(handleConfig(["get", "defaultMode"], deps()).output).toContain(
      "unset",
    );
  });

  it("refuses unknown keys and invalid values, listing what is known", () => {
    const unknown = handleConfig(["set", "nope", "1"], deps());
    expect(unknown.output).toContain('Unknown settings key "nope"');
    expect(unknown.output).toContain("defaultMode");
    expect(fs.existsSync(path.join(globalDir, "settings.json"))).toBe(false);

    const invalid = handleConfig(["set", "defaultMode", "yolo"], deps());
    expect(invalid.output).toContain("expects one of");
    const badBool = handleConfig(["set", "disableAllHooks", "yes"], deps());
    expect(badBool.output).toContain("expects true or false");
  });

  it("writes the project layer on request and parses booleans/lists", () => {
    const set = handleConfig(
      ["set", "--project", "userBrief", "false"],
      deps(),
    );
    expect(set.output).toContain("project layer");
    expect(
      JSON.parse(
        fs.readFileSync(path.join(cwd, ".tnt", "settings.json"), "utf-8"),
      ).userBrief,
    ).toBe(false);

    handleConfig(["set", "enabledPlugins", "a, b"], deps());
    expect(
      JSON.parse(
        fs.readFileSync(path.join(globalDir, "settings.json"), "utf-8"),
      ).enabledPlugins,
    ).toEqual(["a", "b"]);
  });
});

describe("/permissions", () => {
  it("lists rules with their layer and adds/removes user rules", async () => {
    writeJson(path.join(globalDir, "settings.json"), {
      permissions: { allow: ["Read"], deny: ["Bash(rm*)"] },
    });
    const listed = await handlePermissions(["list"], deps());
    expect(listed.output).toContain("allow: Read");
    expect(listed.output).toContain("deny: Bash(rm*)");
    expect(listed.output).toContain("Mode:");

    const added = await handlePermissions(
      ["add", "allow", "Bash(ls*)"],
      deps(),
    );
    expect(added.output).toContain("Added allow rule Bash(ls*)");
    let settings = JSON.parse(
      fs.readFileSync(path.join(globalDir, "settings.json"), "utf-8"),
    );
    expect(settings.permissions.allow).toEqual(["Read", "Bash(ls*)"]);

    const removed = await handlePermissions(
      ["remove", "allow", "Bash(ls*)"],
      deps(),
    );
    expect(removed.output).toContain("Removed allow rule");
    settings = JSON.parse(
      fs.readFileSync(path.join(globalDir, "settings.json"), "utf-8"),
    );
    expect(settings.permissions.allow).toEqual(["Read"]);

    const missing = await handlePermissions(
      ["remove", "allow", "Bash(ls*)"],
      deps(),
    );
    expect(missing.output).toContain("No allow rule in user settings");
  });

  it("shows and switches the session mode, refusing unknown modes", async () => {
    const shown = await handlePermissions(["mode"], deps());
    expect(shown.output).toContain("Mode:");
    const bad = await handlePermissions(["mode", "yolo"], deps());
    expect(bad.output).toContain("Unknown mode yolo");
    const switched = await handlePermissions(["mode", "plan"], deps());
    expect(switched.output).toContain("switched to plan");
    expect((await handlePermissions(["mode"], deps())).output).toContain(
      "Mode: plan",
    );
    await handlePermissions(["mode", "default"], deps());
  });
});

describe("/memory", () => {
  it("lists memory and instruction files and shows their contents", () => {
    fs.writeFileSync(path.join(globalDir, "TNT.md"), "# Global lessons\n");
    fs.writeFileSync(path.join(cwd, "AGENTS.md"), "# Project rules\n");
    fs.mkdirSync(path.join(cwd, ".git"));

    const listed = handleMemory(["list"], deps());
    expect(listed.output).toContain("Memory injection: enabled");
    expect(listed.output).toContain(path.join(globalDir, "TNT.md"));
    expect(listed.output).toContain("AGENTS.md");
    expect(listed.output).toContain("# Project rules");

    const shown = handleMemory(["show", "1"], deps());
    expect(shown.output).toContain("# Global lessons");
    expect(shown.output).toContain("Edit it at that path");
  });

  it("toggles memory injection through the real state file", () => {
    expect(handleMemory(["disable"], deps()).output).toContain("disabled");
    expect(handleMemory(["list"], deps()).output).toContain(
      "Memory injection: disabled",
    );
    expect(handleMemory(["enable"], deps()).output).toContain("enabled");
  });
});

describe("/hooks", () => {
  it("lists hooks and disables one the loader then skips", () => {
    writeJson(path.join(globalDir, "settings.json"), {
      hooks: {
        PreToolUse: [
          {
            matcher: "Bash",
            hooks: [{ type: "command", command: "echo check" }],
          },
        ],
        SessionStart: [{ hooks: [{ type: "command", command: "echo hello" }] }],
      },
    });
    trustProject(cwd);

    const listed = handleHooks(["list"], deps());
    expect(listed.output).toContain("PreToolUse [Bash] command: echo check");
    expect(listed.output).toContain("SessionStart");

    const disabled = handleHooks(["disable", "1"], deps());
    expect(disabled.output).toContain("Disabled hook 1");
    // The loader is the consumer that matters: the disabled hook is gone
    // from the merged config, the other stays.
    const loaded = loadHooksConfig(cwd, home);
    expect(loaded.hooks.PreToolUse).toBeUndefined();
    expect(loaded.hooks.SessionStart).toHaveLength(1);
    expect(handleHooks(["list"], deps()).output).toContain("[disabled]");

    const enabled = handleHooks(["enable", "1"], deps());
    expect(enabled.output).toContain("Enabled hook 1");
    expect(loadHooksConfig(cwd, home).hooks.PreToolUse).toHaveLength(1);
  });
});

describe("/agents and /context", () => {
  it("lists built-in and markdown agents", () => {
    const agentDir = path.join(cwd, ".claude", "agents");
    fs.mkdirSync(agentDir, { recursive: true });
    fs.writeFileSync(
      path.join(agentDir, "reviewer.md"),
      "---\nname: reviewer\ndescription: Reviews diffs\n---\nYou review.\n",
    );
    const listed = handleAgents([], deps());
    expect(listed.output).toContain("explore [built-in]");
    expect(listed.output).toContain("reviewer");
    expect(listed.output).toContain("Reviews diffs");
  });

  it("reports a context estimate for the current session", () => {
    const result = handleContext();
    expect(result.output).toContain("History estimate");
    expect(result.localOnly).toBe(true);
  });
});
