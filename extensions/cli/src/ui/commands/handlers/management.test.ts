import fs from "fs";
import os from "os";
import path from "path";

import { trustProject } from "core/config/trust.js";
import {
  clearContextUsage,
  recordContextUsage,
} from "core/context/contextUsageStore.js";
import { loadHooksConfig } from "core/hooks/hookConfig.js";
import { invalidatePluginCache } from "core/plugins/loader.js";
import { getCurrentSession } from "core/session/index.js";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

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
  it("lists memory and instruction files and shows their contents", async () => {
    fs.writeFileSync(path.join(globalDir, "TNT.md"), "# Global lessons\n");
    fs.writeFileSync(path.join(cwd, "AGENTS.md"), "# Project rules\n");
    fs.mkdirSync(path.join(cwd, ".git"));

    const listed = await handleMemory(["list"], deps());
    expect(listed.output).toContain("Memory injection: enabled");
    expect(listed.output).toContain(path.join(globalDir, "TNT.md"));
    expect(listed.output).toContain("AGENTS.md");
    expect(listed.output).toContain("# Project rules");

    const shown = await handleMemory(["show", "1"], deps());
    expect(shown.output).toContain("# Global lessons");
    expect(shown.output).toContain("Edit it at that path");
  });

  it("adds one memory file per note and lists it with its age", async () => {
    const added = await handleMemory(
      [
        "add",
        "Integration",
        "tests",
        "need",
        "the",
        "forks",
        "pool",
        "--tags",
        "ci",
      ],
      deps(),
    );
    const file = path.join(
      cwd,
      ".tnt",
      "memory",
      "integration-tests-need-the-forks-pool.md",
    );
    expect(added.output).toContain(file);
    expect(fs.readFileSync(file, "utf-8")).toContain("type: project");
    expect(fs.readFileSync(file, "utf-8")).toContain("tags: [ci]");

    const listed = await handleMemory(["list"], deps());
    expect(listed.output).toContain("Stored memories: 1 active");
    expect(listed.output).toContain(
      "integration-tests-need-the-forks-pool | project | today | Integration tests need the forks pool",
    );

    // A second note about the same thing points at the file instead of
    // writing a near-duplicate beside it.
    const again = await handleMemory(
      ["add", "Integration", "tests", "need", "the", "forks", "pool"],
      deps(),
    );
    expect(again.output).toContain("exists");
  });

  it("keeps a team memory under the team directory and rejects a traversal", async () => {
    const added = await handleMemory(
      ["add", "Reviews land within a day", "--team", "platform"],
      deps(),
    );
    expect(added.output).toContain(
      path.join(
        globalDir,
        "teams",
        "platform",
        "memory",
        "reviews-land-within-a-day.md",
      ),
    );

    const rejected = await handleMemory(
      ["add", "Sneaky note", "--team", "../escape"],
      deps(),
    );
    expect(rejected.output).toContain("not a usable team name");
  });

  it("prunes an expired memory into the archive, dry run first", async () => {
    const dir = path.join(globalDir, "memory");
    fs.mkdirSync(dir, { recursive: true });
    fs.writeFileSync(
      path.join(dir, "stale.md"),
      "---\ndescription: stale note\ntype: project\nexpires: 2020-01-01\n---\nbody\n",
    );

    const dry = await handleMemory(["prune", "--dry-run"], deps());
    expect(dry.output).toContain("would archive");
    expect(fs.existsSync(path.join(dir, "stale.md"))).toBe(true);

    const pruned = await handleMemory(["prune"], deps());
    expect(pruned.output).toContain("archived");
    expect(fs.existsSync(path.join(dir, "stale.md"))).toBe(false);
    expect(fs.existsSync(path.join(dir, "archive", "stale.md"))).toBe(true);
  });

  it("switches recall off without switching memory off", async () => {
    expect((await handleMemory(["recall", "off"], deps())).output).toContain(
      "recall off",
    );
    expect((await handleMemory(["list"], deps())).output).toContain(
      "Recall: off",
    );
    expect((await handleMemory(["list"], deps())).output).toContain(
      "Memory injection: enabled",
    );
    expect((await handleMemory(["recall", "on"], deps())).output).toContain(
      "recall on",
    );
    expect((await handleMemory(["max", "3"], deps())).output).toContain(
      "At most 3 memories",
    );
    expect((await handleMemory(["max", "99"], deps())).output).toContain(
      "Use a number from 0 to 10",
    );
  });

  it("toggles memory injection through the real state file", async () => {
    expect((await handleMemory(["disable"], deps())).output).toContain(
      "disabled",
    );
    expect((await handleMemory(["list"], deps())).output).toContain(
      "Memory injection: disabled",
    );
    expect((await handleMemory(["enable"], deps())).output).toContain(
      "enabled",
    );
  });

  it("toggles background consolidation and the small-model pass", async () => {
    expect((await handleMemory(["list"], deps())).output).toContain(
      "Auto-consolidate: on",
    );
    expect((await handleMemory(["auto", "off"], deps())).output).toContain(
      "Background consolidation disabled",
    );
    expect((await handleMemory(["list"], deps())).output).toContain(
      "Auto-consolidate: off",
    );
    expect((await handleMemory(["auto", "on"], deps())).output).toContain(
      "Background consolidation enabled",
    );
    expect((await handleMemory(["model", "on"], deps())).output).toContain(
      "summarize-role",
    );
    expect((await handleMemory(["list"], deps())).output).toContain(
      "Small-model distillation: on",
    );
    expect((await handleMemory(["model", "off"], deps())).output).toContain(
      "Small-model distillation disabled",
    );
  });

  it("disables, re-enables, removes and reports an unknown memory", async () => {
    await handleMemory(["add", "Use", "pnpm", "in", "this", "repo"], deps());
    const slug = "use-pnpm-in-this-repo";
    expect((await handleMemory(["disable", slug], deps())).output).toContain(
      `Disabled ${slug}`,
    );
    expect((await handleMemory(["list"], deps())).output).not.toContain(
      `  ${slug} |`,
    );
    expect((await handleMemory(["enable", slug], deps())).output).toContain(
      `Enabled ${slug}`,
    );
    expect((await handleMemory(["list"], deps())).output).toContain(
      `${slug} | project | today`,
    );
    expect((await handleMemory(["remove", slug], deps())).output).toContain(
      "Archived",
    );
    expect(
      fs.existsSync(path.join(cwd, ".tnt", "memory", "archive", `${slug}.md`)),
    ).toBe(true);
    expect((await handleMemory(["remove", slug], deps())).output).toContain(
      "No active memory named",
    );
  });

  it("reports when there is no consolidation run to undo", async () => {
    expect((await handleMemory(["undo"], deps())).output).toContain(
      "No consolidation run to undo",
    );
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
    expect(result.output).toContain("System prompt:");
    expect(result.output).toContain("Tool definitions:");
    expect(result.output).toContain("conversation:");
    expect(result.localOnly).toBe(true);
  });

  it("renders the shared request breakdown with remaining and cache", () => {
    const session = getCurrentSession();
    recordContextUsage(session.sessionId, {
      contextWindow: 200_000,
      systemPrompt: 1_000,
      tools: 5_000,
      conversation: 4_000,
      messageCount: 2,
      measuredPromptTokens: 10_500,
      cacheReadTokens: 8_000,
      cacheWriteTokens: 500,
    });
    try {
      const result = handleContext([], deps());
      expect(result.output).toContain("Context window: 200k");
      expect(result.output).toContain("System prompt: 1k tokens");
      expect(result.output).toContain("Tool definitions: 5k tokens");
      expect(result.output).toContain("conversation: 4k tokens");
      expect(result.output).toContain("Remaining: 190k tokens (95.0%)");
      expect(result.output).toContain("Cache: read 8k tokens, write 500");
      expect(result.output).toContain("Provider-measured");
    } finally {
      clearContextUsage();
    }
  });

  it("sets the context window with /context <tokens>", () => {
    const set = handleContext(["400000"], deps());
    expect(set.output).toContain("Set context.contextWindow = 400000");
    expect(set.output).toContain("user layer");
    const settings = JSON.parse(
      fs.readFileSync(path.join(globalDir, "settings.json"), "utf-8"),
    );
    expect(settings.context.contextWindow).toBe(400000);

    const viaSet = handleContext(["set", "300000"], deps());
    expect(viaSet.output).toContain("Set context.contextWindow = 300000");

    const bad = handleContext(["500"], deps());
    expect(bad.output).toContain("must be an integer between");
    const nonNumeric = handleContext(["big"], deps());
    expect(nonNumeric.output).toContain("must be an integer between");
  });
});
