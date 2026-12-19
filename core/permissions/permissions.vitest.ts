import * as fs from "fs";
import * as os from "os";
import * as path from "path";
import { describe, expect, it } from "vitest";

import { PermissionEngine } from "./engine";
import { checkToolPermission } from "./permissionChecker";
import { ToolPermissionManager } from "./permissionManager";
import {
  generatePolicyRule,
  parseToolPattern,
  resolvePermissionPrecedence,
  ruleListsToPolicies,
} from "./rules";
import { SettingsRuleRepository } from "./settingsRules";
import { SettingsService } from "../settings/service";
import {
  GUI_PERMISSION_MODES,
  PERMISSION_MODES,
} from "./types";
import { WorkspaceBoundary } from "./workspacePath";

const bash = (command: string) => ({ name: "Bash", arguments: { command } });

describe("mode single source of truth", () => {
  it("has 6 modes, GUI subset excludes dontAsk", () => {
    expect(PERMISSION_MODES).toHaveLength(6);
    expect(PERMISSION_MODES).toContain("dontAsk");
    expect(GUI_PERMISSION_MODES).not.toContain("dontAsk");
    expect(GUI_PERMISSION_MODES).toHaveLength(5);
  });
});

describe("rule single representation", () => {
  it("Bash rule keeps segment shape from every entry point", () => {
    const flag = resolvePermissionPrecedence({
      commandLineFlags: { allow: ["Bash(git status*)"] },
    });
    const settings = ruleListsToPolicies({ allow: ["Bash(git status*)"] });
    const always = ruleListsToPolicies({
      allow: [generatePolicyRule("Bash", { command: "git status" })],
    });
    for (const policies of [flag, settings, always]) {
      expect(checkToolPermission(bash("git status"), { policies }).permission).toBe("allow");
      expect(checkToolPermission(bash("git status --short"), { policies }).permission).toBe("allow");
      // Segment guard: chaining, substitution, prefix lookalikes and a
      // different subcommand must not ride the allow.
      expect(checkToolPermission(bash("git status && rm -rf /"), { policies }).permission).not.toBe("allow");
      expect(checkToolPermission(bash("git status $(evil)"), { policies }).permission).not.toBe("allow");
      expect(checkToolPermission(bash("git push"), { policies }).permission).not.toBe("allow");
    }
    const ls = ruleListsToPolicies({ allow: ["Bash(ls*)"] });
    expect(checkToolPermission(bash("lsvirtual"), { policies: ls }).permission).not.toBe("allow");
  });

  it("legacy argumentMatches.command allow still segment-matches", () => {
    const policies = [
      {
        tool: "Bash",
        permission: "allow" as const,
        argumentMatches: { command: "git status*" },
      },
    ];
    expect(checkToolPermission(bash("git status"), { policies }).permission).toBe("allow");
    expect(checkToolPermission(bash("git status && rm x"), { policies }).permission).not.toBe("allow");
  });

  it("path rules map to the tool's real argument key", () => {
    expect(parseToolPattern("Write(src/**)", "exclude").argumentMatches).toEqual({
      filepath: "src/**",
    });
    expect(parseToolPattern("Edit(src/**)", "exclude").argumentMatches).toEqual({
      file_path: "src/**",
    });
    const policies = ruleListsToPolicies({ deny: ["Write(src/**)"] });
    expect(
      checkToolPermission(
        { name: "Write", arguments: { filepath: "src/a.ts", content: "x" } },
        { policies },
      ).permission,
    ).toBe("exclude");
    expect(
      checkToolPermission(
        { name: "Write", arguments: { filepath: "docs/a.md", content: "x" } },
        { policies },
      ).permission,
    ).not.toBe("exclude");
  });
});

describe("PermissionEngine instances", () => {
  it("reload keeps flag overrides and picks up external rule changes", () => {
    let settings = ruleListsToPolicies({ allow: ["Bash(git status*)"] });
    const engine = new PermissionEngine({
      mode: "default",
      flagOverrides: { exclude: ["Bash(rm*)"] },
      ruleRepository: {
        loadPolicies: () => settings,
        appendAllowRule: async () => {},
      },
    });
    expect(engine.check(bash("git status")).permission).toBe("allow");
    settings = ruleListsToPolicies({ deny: ["Bash(git status*)"] });
    engine.reload();
    expect(engine.check(bash("git status")).permission).toBe("exclude");
    // Flag exclude survived the reload.
    expect(engine.check(bash("rm x")).permission).toBe("exclude");
  });

  it("switchMode re-resolves immediately and resets the denial streak", () => {
    const engine = new PermissionEngine({ mode: "default" });
    engine.denialTracker.noteDenial();
    engine.switchMode("plan");
    expect(engine.denialTracker.snapshot().consecutive).toBe(0);
    expect(
      engine.check({ name: "Write", arguments: { filepath: "a.ts" } }).permission,
    ).toBe("exclude");
    engine.switchMode("default");
    expect(
      engine.check({ name: "Write", arguments: { filepath: "a.ts" } }).permission,
    ).not.toBe("exclude");
  });

  it("absolute modes ignore overlay widening; dontAsk denies writes", () => {
    const engine = new PermissionEngine({
      mode: "plan",
      overlayPolicies: [{ tool: "Write", permission: "allow" }],
    });
    expect(
      engine.check({ name: "Write", arguments: { filepath: "a.ts" } }).permission,
    ).toBe("exclude");
    engine.switchMode("dontAsk");
    expect(
      engine.check({ name: "Write", arguments: { filepath: "a.ts" } }).permission,
    ).toBe("exclude");
    expect(
      engine.check({ name: "Read", arguments: { filepath: "a.ts" } }).permission,
    ).toBe("allow");
  });

  it("two engines do not share approvals or denial trackers", async () => {
    const a = new PermissionEngine({ sessionId: "a", mode: "default" });
    const b = new PermissionEngine({ sessionId: "b", mode: "default" });
    a.approvals.remember("Bash", { command: "git status" });
    expect(a.approvals.has("Bash", { command: "git status" })).toBe(true);
    expect(b.approvals.has("Bash", { command: "git status" })).toBe(false);
    a.denialTracker.noteDenial();
    expect(b.denialTracker.snapshot().consecutive).toBe(0);
  });

  it("authorize: always persists through the repository, denyStop stops", async () => {
    const appended: string[] = [];
    const engine = new PermissionEngine({
      mode: "default",
      ruleRepository: {
        loadPolicies: () => ruleListsToPolicies({ allow: appended }),
        appendAllowRule: async (rule) => {
          appended.push(rule);
        },
      },
      prompter: async () => ({ approved: true, decision: "always" as const }),
    });
    const result = await engine.authorize(bash("npm install"));
    expect(result.approved).toBe(true);
    expect(appended).toEqual(["Bash(npm install*)"]);
    // The persisted rule now answers without a prompt.
    expect(engine.check(bash("npm install --save")).permission).toBe("allow");
    expect(engine.check(bash("npm install && rm x")).permission).not.toBe("allow");

    const stopper = new PermissionEngine({
      mode: "default",
      prompter: async () => ({
        approved: false,
        decision: "denyStop" as const,
        stopStream: true,
      }),
    });
    const denied = await stopper.authorize(bash("git push"));
    expect(denied.approved).toBe(false);
    expect(denied.stopStream).toBe(true);
  });

  it("dual-host parity: same settings rule, same verdict", () => {
    const repo = {
      loadPolicies: () => ruleListsToPolicies({ allow: ["Bash(git status*)"] }),
      appendAllowRule: async () => {},
    };
    const cli = new PermissionEngine({ mode: "auto", ruleRepository: repo });
    const gui = new PermissionEngine({
      mode: "auto",
      ruleRepository: repo,
      boundary: new WorkspaceBoundary(process.cwd()),
      overlayPolicies: [{ tool: "Bash", permission: "ask" }],
    });
    for (const command of ["git status", "git status && rm x", "git push"]) {
      expect(gui.check(bash(command)).permission).toBe(
        cli.check(bash(command)).permission,
      );
    }
  });
});

describe("ToolPermissionManager settlement", () => {
  it("abort and cancelAll settle pending prompts", async () => {
    const manager = new ToolPermissionManager();
    const controller = new AbortController();
    const aborted = manager.requestPermission(bash("git push"), 60_000, {
      signal: controller.signal,
    });
    controller.abort();
    expect((await aborted).aborted).toBe(true);

    const pending = manager.requestPermission(bash("git push"), 60_000);
    manager.cancelAll("aborted");
    expect((await pending).approved).toBe(false);
  });

  it("timeout settles and emits resolved", async () => {
    const manager = new ToolPermissionManager();
    const resolved: unknown[] = [];
    manager.on("permissionResponse", (event) => resolved.push(event));
    const result = await manager.requestPermission(bash("git push"), 10);
    expect(result.timedOut).toBe(true);
    expect(resolved).toHaveLength(1);
  });
});

describe("SettingsRuleRepository", () => {
  it("appendAllowRule writes only the user layer and reloads", async () => {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-perm-"));
    const globalDir = path.join(root, "global");
    const cwd = path.join(root, "project");
    fs.mkdirSync(globalDir, { recursive: true });
    fs.mkdirSync(cwd, { recursive: true });
    const service = new SettingsService({ globalDir, cwd });
    const repo = new SettingsRuleRepository({ service, globalDir });
    await repo.appendAllowRule("Bash(git status*)");
    const policies = repo.loadPolicies();
    expect(
      checkToolPermission(bash("git status"), { policies }).permission,
    ).toBe("allow");
    expect(
      checkToolPermission(bash("git status && rm x"), { policies }).permission,
    ).not.toBe("allow");
    // No project-layer file was created by the append.
    expect(fs.existsSync(path.join(cwd, ".tnt", "settings.json"))).toBe(false);
    fs.rmSync(root, { recursive: true, force: true });
  });
});
