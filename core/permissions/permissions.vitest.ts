import * as fs from "fs";
import * as os from "os";
import * as path from "path";
import { describe, expect, it } from "vitest";

import { evictStalePermissionEngines, PermissionEngine } from "./engine";
import { isReadOnlyCommand } from "./readOnlyCommand";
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
import { GUI_PERMISSION_MODES, PERMISSION_MODES } from "./types";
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
      expect(
        checkToolPermission(bash("git status"), { policies }).permission,
      ).toBe("allow");
      expect(
        checkToolPermission(bash("git status --short"), { policies })
          .permission,
      ).toBe("allow");
      // Segment guard: chaining, substitution, prefix lookalikes and a
      // different subcommand must not ride the allow.
      expect(
        checkToolPermission(bash("git status && rm -rf /"), { policies })
          .permission,
      ).not.toBe("allow");
      expect(
        checkToolPermission(bash("git status $(evil)"), { policies })
          .permission,
      ).not.toBe("allow");
      expect(
        checkToolPermission(bash("git push"), { policies }).permission,
      ).not.toBe("allow");
    }
    const ls = ruleListsToPolicies({ allow: ["Bash(ls*)"] });
    expect(
      checkToolPermission(bash("lsvirtual"), { policies: ls }).permission,
    ).not.toBe("allow");
  });

  it("legacy argumentMatches.command allow still segment-matches", () => {
    const policies = [
      {
        tool: "Bash",
        permission: "allow" as const,
        argumentMatches: { command: "git status*" },
      },
    ];
    expect(
      checkToolPermission(bash("git status"), { policies }).permission,
    ).toBe("allow");
    expect(
      checkToolPermission(bash("git status && rm x"), { policies }).permission,
    ).not.toBe("allow");
  });

  it("path rules map to the tool's real argument key", () => {
    expect(
      parseToolPattern("Write(src/**)", "exclude").argumentMatches,
    ).toEqual({
      filepath: "src/**",
    });
    expect(parseToolPattern("Edit(src/**)", "exclude").argumentMatches).toEqual(
      {
        file_path: "src/**",
      },
    );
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
      engine.check({ name: "Write", arguments: { filepath: "a.ts" } })
        .permission,
    ).toBe("exclude");
    engine.switchMode("default");
    expect(
      engine.check({ name: "Write", arguments: { filepath: "a.ts" } })
        .permission,
    ).not.toBe("exclude");
  });

  it("absolute modes ignore overlay widening; dontAsk denies writes", () => {
    const engine = new PermissionEngine({
      mode: "plan",
      overlayPolicies: [{ tool: "Write", permission: "allow" }],
    });
    expect(
      engine.check({ name: "Write", arguments: { filepath: "a.ts" } })
        .permission,
    ).toBe("exclude");
    engine.switchMode("dontAsk");
    expect(
      engine.check({ name: "Write", arguments: { filepath: "a.ts" } })
        .permission,
    ).toBe("exclude");
    expect(
      engine.check({ name: "Read", arguments: { filepath: "a.ts" } })
        .permission,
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
    expect(engine.check(bash("npm install && rm x")).permission).not.toBe(
      "allow",
    );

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

describe("audit #16: isReadOnlyCommand bypasses", () => {
  const notReadOnly = [
    "env rm -rf x",
    "env FOO=1 rm x",
    'echo "$(rm -rf x)"',
    "echo `rm x`",
    'echo "${HOME}"',
    "rg --pre 'rm x' pattern",
    "rg --pre=evil pattern",
    "rg -z pattern",
    "fd -x rm {}",
    "fd -X rm",
    "fd --exec rm",
    "sed -n '1e rm x' file",
    "sed 's/a/b/e' file",
    "sed -n 'w out' file",
    "sed 's/a/b/w out' file",
    "sed -i 's/a/b/' file",
    "sed -f script.sed file",
    "tree -o out.txt",
    "git grep --open-files-in-pager=evil pattern",
    "git grep -Oevil pattern",
    "git log --ext-diff",
    "git diff --output=out.patch",
    "ls > out.txt",
    "ls >> ~/.bashrc",
    "cat file > out",
    "git status > ~/.bashrc",
    "/bin/rm x",
    "./ls",
    "/tmp/ls",
    "FOO=1 rm x",
    "LD_PRELOAD=/evil.so ls",
    "PAGER=evil git log",
    "bash -c 'ls'",
    "less file",
    "more file",
    "uniq in out",
    "hostname evil",
    "date -s tomorrow",
    "git branch -D feature",
    "git tag -d v1",
    "git remote add origin https://example.com",
    "git config user.name evil",
    "sort --compress-program=evil file",
    "cloc --out=report.txt .",
    "file -C -m magic",
    "find . -exec rm {} +",
    "ls && rm x",
    "ls | tee out",
  ];
  it.each(notReadOnly)("not read-only: %s", (command) => {
    expect(isReadOnlyCommand(command)).toBe(false);
  });

  const readOnly = [
    "ls -la",
    "git status --short",
    "git log --oneline -5",
    "git branch",
    "git branch -a",
    "git tag -l",
    "git remote -v",
    "git config --get user.name",
    "grep -rn pattern src",
    "rg pattern src",
    "fd pattern",
    "sed -n '1,10p' file",
    "echo 'a > b'",
    'echo "hello"',
    "cat file",
    "FOO=1 ls",
    "/usr/bin/ls -la",
    "date +%Y-%m-%d",
    "hostname -f",
    "uniq -c file",
    "tree -L 2",
    "npm ls --depth=0",
  ];
  it.each(readOnly)("read-only: %s", (command) => {
    expect(isReadOnlyCommand(command)).toBe(true);
  });
});

describe("audit #16: deny matching cannot be spelled around", () => {
  const denyRm = ruleListsToPolicies({ deny: ["Bash(rm*)"] });
  const denied = [
    "rm x",
    "rm -rf /",
    "/bin/rm x",
    "FOO=1 rm x",
    "env rm x",
    "env FOO=1 rm x",
    "command rm x",
    "timeout 5 rm x",
    "sudo rm x",
    "bash -c 'rm x'",
    'bash -c "rm x"',
    "sh -c 'ls && rm x'",
    "eval rm x",
    'echo "$(rm x)"',
    "echo `rm x`",
    "ls && rm x",
    "xargs rm",
  ];
  it.each(denied)("Bash(rm*) denies: %s", (command) => {
    expect(
      checkToolPermission(bash(command), { policies: denyRm }).permission,
    ).toBe("exclude");
  });
  it("does not deny lookalikes", () => {
    expect(
      checkToolPermission(bash("rmdir x"), { policies: denyRm }).permission,
    ).not.toBe("exclude");
    expect(
      checkToolPermission(bash("ls rm"), { policies: denyRm }).permission,
    ).not.toBe("exclude");
  });
});

describe("audit #16: allow rules — redirection and word boundary", () => {
  const allowStatus = ruleListsToPolicies({ allow: ["Bash(git status*)"] });
  it("redirection is not covered by an allow shape", () => {
    expect(
      checkToolPermission(bash("git status > ~/.bashrc"), {
        policies: allowStatus,
      }).permission,
    ).not.toBe("allow");
    expect(
      checkToolPermission(bash("git status >> out"), { policies: allowStatus })
        .permission,
    ).not.toBe("allow");
    expect(
      checkToolPermission(bash("git status 2> err"), { policies: allowStatus })
        .permission,
    ).not.toBe("allow");
  });
  it("multi-word prefix needs a word boundary", () => {
    expect(
      checkToolPermission(bash("git status-xxx"), { policies: allowStatus })
        .permission,
    ).not.toBe("allow");
    expect(
      checkToolPermission(bash("git status"), { policies: allowStatus })
        .permission,
    ).toBe("allow");
    expect(
      checkToolPermission(bash("git status --short"), { policies: allowStatus })
        .permission,
    ).toBe("allow");
  });
});

describe("audit round2: isReadOnlyCommand new bypasses", () => {
  const notReadOnly = [
    // sed: negated addresses and flag order hid e/w from the old regex.
    "sed -n '1!e echo hi' file",
    "sed -n '1!w /tmp/x' file",
    "sed 's/a/echo hi/eg' file",
    "sed 's/a/b/ge' file",
    "sed -n '/x/!e echo hi' file",
    "sed '1,2e echo hi' file",
    "sed -e 'p' -e 'e echo hi' file",
    "sed 'y/a/b/;e echo hi' file",
    "sed --expression='e echo hi' file",
    "sed -ne 'e echo hi' file",
    "sed '1a hello' file",
    "sed -n '1r /etc/passwd' file",
    // uniq: `--` and `-` are operands, the second one is the output file.
    "uniq -- - out",
    "uniq - out",
    "uniq -- in out",
    "uniq -c -- - out",
    // Config-injection env: the config file can carry exec hooks
    // (rg --pre, git pager/fsmonitor). HOME/XDG assignments downgrade to
    // ask even for ls — safety over the rare legit override.
    "RIPGREP_CONFIG_PATH=/tmp/evil rg x",
    "HOME=/tmp/evil git log",
    "HOME=/tmp/evil ls",
    "XDG_CONFIG_HOME=/tmp/evil rg x",
    "XDG_DATA_HOME=/tmp/evil git log",
    "PERL5LIB=/tmp/evil cloc .",
    "NODE_PATH=/tmp/evil npm ls",
    "SSLKEYLOGFILE=/tmp/keys git ls-remote origin",
    "GNUPGHOME=/tmp/evil git log",
    // hostname: attached -F value, -- operand, --boot.
    "hostname -F/etc/hostname",
    "hostname -F /etc/hostname",
    "hostname --file=/etc/hostname",
    "hostname -- evil",
    "hostname -b",
  ];
  it.each(notReadOnly)("not read-only: %s", (command) => {
    expect(isReadOnlyCommand(command)).toBe(false);
  });

  const readOnly = [
    "sed 's/a/b/g' file",
    "sed -n '/pattern/p' file",
    "sed '/pattern/d' file",
    "sed -n '2,5!p' file",
    "sed -n '1!d' file",
    "sed -e 's/a/b/' -e 's/c/d/' file",
    "sed -n '$p' file",
    "sed 'y/abc/xyz/' file",
    "sed -E 's/(a|b)/c/' file",
    "uniq -- file",
    "uniq -c -",
    "uniq -f 2 file",
    "uniq --skip-fields=2 file",
    "hostname",
    "hostname --fqdn",
    "TZ=UTC date",
    "LANG=C ls",
  ];
  it.each(readOnly)("read-only: %s", (command) => {
    expect(isReadOnlyCommand(command)).toBe(true);
  });
});

describe("audit round2: deny vs wrappers with arguments", () => {
  const denyRm = ruleListsToPolicies({ deny: ["Bash(rm*)"] });
  const denied = [
    "env -u X rm x",
    "env --unset X rm x",
    "env --unset=X rm x",
    "env -uX rm x",
    "env -C /tmp rm x",
    "env --chdir=/tmp rm x",
    "env -S 'rm x'",
    "env -S 'FOO=1 rm x'",
    "nice -n 5 rm x",
    "nice --adjustment=5 rm x",
    "nice -5 rm x",
    "sudo -u user rm x",
    "sudo --user=user rm x",
    "sudo -uuser rm x",
    "sudo -E -u user rm x",
    "sudo -Eu user rm x",
    "doas -u user rm x",
    "timeout -k 5 10 rm x",
    "timeout --signal=KILL 5 rm x",
    "xargs -n 1 rm",
    "xargs -I{} rm {}",
    "stdbuf -oL rm x",
    "stdbuf -o L rm x",
    "\\rm x",
    "r\\m x",
    "rm${IFS}-rf x",
    "rm$IFS-rf x",
    "sudo env -u X nice -n 5 rm x",
    "command -p rm x",
    "exec -a foo rm x",
    "watch -n 1 rm x",
    "find . -exec rm {} +",
    "busybox rm x",
    "{ rm x; }",
    "(rm x)",
    "if true; then rm x; fi",
  ];
  it.each(denied)("Bash(rm*) denies: %s", (command) => {
    expect(
      checkToolPermission(bash(command), { policies: denyRm }).permission,
    ).toBe("exclude");
  });
  it("does not deny rm as a mere argument behind wrappers", () => {
    for (const command of [
      "env -u X ls rm",
      "nice -n 5 ls",
      "sudo -u user ls rm",
      "env -u X rmdir x",
    ]) {
      expect(
        checkToolPermission(bash(command), { policies: denyRm }).permission,
      ).not.toBe("exclude");
    }
  });
});

describe("audit #16: overlay vs deny, GUI disable", () => {
  it("overlay allow cannot override a settings bare deny", () => {
    const engine = new PermissionEngine({
      mode: "default",
      ruleRepository: {
        loadPolicies: () => ruleListsToPolicies({ deny: ["Bash"] }),
        appendAllowRule: async () => {},
      },
      overlayPolicies: [{ tool: "Bash", permission: "allow" }],
    });
    expect(engine.check(bash("ls")).permission).toBe("exclude");
  });

  it("overlay allow still respects shape deny", () => {
    const engine = new PermissionEngine({
      mode: "default",
      ruleRepository: {
        loadPolicies: () => ruleListsToPolicies({ deny: ["Bash(rm*)"] }),
        appendAllowRule: async () => {},
      },
      overlayPolicies: [{ tool: "Bash", permission: "allow" }],
    });
    expect(engine.check(bash("rm x")).permission).toBe("exclude");
    expect(engine.check(bash("/bin/rm x")).permission).toBe("exclude");
  });

  it("GUI-disabled Bash stays disabled for read-only commands", () => {
    const engine = new PermissionEngine({
      mode: "default",
      overlayPolicies: [{ tool: "Bash", permission: "exclude" }],
    });
    expect(engine.check(bash("ls -la")).permission).toBe("exclude");
    expect(engine.check(bash("git status")).permission).toBe("exclude");
  });

  it("exclude verdict is final even with readOnlyAllow merged in", () => {
    const policies = [
      { tool: "Bash", permission: "exclude" as const, readOnlyAllow: true },
    ];
    expect(checkToolPermission(bash("ls"), { policies }).permission).toBe(
      "exclude",
    );
  });
});

describe("audit #16: deny survives absolute modes", () => {
  it.each(["acceptEdits", "plan", "dontAsk", "bypassPermissions"] as const)(
    "settings deny applies in %s",
    (mode) => {
      const engine = new PermissionEngine({
        mode,
        ruleRepository: {
          loadPolicies: () =>
            ruleListsToPolicies({ deny: ["Bash(rm*)", "Write(secret/**)"] }),
          appendAllowRule: async () => {},
        },
      });
      expect(engine.check(bash("rm x")).permission).toBe("exclude");
      expect(
        engine.check({ name: "Write", arguments: { filepath: "secret/a.txt" } })
          .permission,
      ).toBe("exclude");
    },
  );

  it("settings allow does not widen plan mode", () => {
    const engine = new PermissionEngine({
      mode: "plan",
      ruleRepository: {
        loadPolicies: () => ruleListsToPolicies({ allow: ["Write"] }),
        appendAllowRule: async () => {},
      },
    });
    expect(
      engine.check({ name: "Write", arguments: { filepath: "a.ts" } })
        .permission,
    ).toBe("exclude");
  });
});

describe("audit #16: Always rule generation is not over-broad", () => {
  it("never collapses to Bash(git*)", () => {
    expect(generatePolicyRule("Bash", { command: "git -C repo status" })).toBe(
      "Bash(git -C repo status)",
    );
    expect(generatePolicyRule("Bash", { command: "git status" })).toBe(
      "Bash(git status*)",
    );
    expect(generatePolicyRule("Bash", { command: "ls -la" })).toBe("Bash(ls*)");
    expect(generatePolicyRule("Bash", { command: "ls > out" })).toBe(
      "Bash(ls > out)",
    );
    expect(generatePolicyRule("Bash", { command: "FOO=1 ls" })).toBe(
      "Bash(FOO=1 ls)",
    );
  });

  it("non-Bash always is scoped to the approved argument", () => {
    expect(generatePolicyRule("Write", { filepath: "src/a.ts" })).toBe(
      "Write(src/a.ts)",
    );
    expect(generatePolicyRule("Edit", { file_path: "src/a.ts" })).toBe(
      "Edit(src/a.ts)",
    );
    expect(generatePolicyRule("Fetch", { url: "https://example.com/x" })).toBe(
      "Fetch(https://example.com/x)",
    );
    const policies = ruleListsToPolicies({
      allow: [generatePolicyRule("Write", { filepath: "src/a.ts" })],
    });
    expect(
      checkToolPermission(
        { name: "Write", arguments: { filepath: "src/a.ts" } },
        { policies },
      ).permission,
    ).toBe("allow");
    expect(
      checkToolPermission(
        { name: "Write", arguments: { filepath: "src/b.ts" } },
        { policies },
      ).permission,
    ).not.toBe("allow");
  });
});

describe("audit #16: settingsRules Always on malformed settings", () => {
  it("refuses to overwrite and preserves the file", async () => {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-perm-bad-"));
    const globalDir = path.join(root, "global");
    const cwd = path.join(root, "project");
    fs.mkdirSync(globalDir, { recursive: true });
    fs.mkdirSync(cwd, { recursive: true });
    const file = path.join(globalDir, "settings.json");
    fs.writeFileSync(file, "{ broken, keep all my settings");
    const service = new SettingsService({ globalDir, cwd });
    const repo = new SettingsRuleRepository({ service, globalDir });
    await expect(repo.appendAllowRule("Bash(ls*)")).rejects.toThrow(
      /malformed/,
    );
    expect(fs.readFileSync(file, "utf-8")).toBe(
      "{ broken, keep all my settings",
    );
    fs.rmSync(root, { recursive: true, force: true });
  });

  it("preserves existing allow entries including bare-string form", async () => {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-perm-keep-"));
    const globalDir = path.join(root, "global");
    const cwd = path.join(root, "project");
    fs.mkdirSync(globalDir, { recursive: true });
    fs.mkdirSync(cwd, { recursive: true });
    const file = path.join(globalDir, "settings.json");
    fs.writeFileSync(
      file,
      JSON.stringify({
        language: "en",
        permissions: { allow: "Read", deny: ["Bash(rm*)"] },
      }),
    );
    const service = new SettingsService({ globalDir, cwd });
    const repo = new SettingsRuleRepository({ service, globalDir });
    await repo.appendAllowRule("Bash(ls*)");
    const saved = JSON.parse(fs.readFileSync(file, "utf-8"));
    expect(saved.language).toBe("en");
    expect(saved.permissions.allow).toEqual(["Read", "Bash(ls*)"]);
    expect(saved.permissions.deny).toEqual(["Bash(rm*)"]);
    fs.rmSync(root, { recursive: true, force: true });
  });
});

describe("audit #16: engine map eviction", () => {
  it("evicts oldest idle engines and disposes them", () => {
    const engines = new Map<string, PermissionEngine>();
    for (const id of ["a", "b", "c", "d"]) {
      engines.set(id, new PermissionEngine({ sessionId: id, mode: "default" }));
    }
    const evicted = evictStalePermissionEngines(engines, 2, (id) => id === "a");
    expect(evicted).toEqual(["b", "c"]);
    expect([...engines.keys()]).toEqual(["a", "d"]);
  });
});
