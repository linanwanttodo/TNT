import * as fs from "fs";
import * as os from "os";
import * as path from "path";
import { describe, expect, it } from "vitest";

import {
  bashCommandMatches,
  bashCommandMatchesAnySegment,
  commandSegments,
  hasRedirection,
} from "./bashCommandRule";
import { evictStalePermissionEngines, PermissionEngine } from "./engine";
import { isReadOnlyCommand } from "./readOnlyCommand";
import { withPermissionWriteLock } from "./permissionWriteLock";
import { checkToolPermission, matchesArguments } from "./permissionChecker";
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
      allow: [generatePolicyRule("Bash", { command: "git status" })!],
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
    const policies = repo.loadPolicies() ?? [];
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
      allow: [generatePolicyRule("Write", { filepath: "src/a.ts" })!],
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

  it("refuses a non-array allow list and preserves the file (external audit I8)", async () => {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-perm-keep-"));
    const globalDir = path.join(root, "global");
    const cwd = path.join(root, "project");
    fs.mkdirSync(globalDir, { recursive: true });
    fs.mkdirSync(cwd, { recursive: true });
    const file = path.join(globalDir, "settings.json");
    const original = JSON.stringify({
      language: "en",
      permissions: { allow: "Read", deny: ["Bash(rm*)"] },
    });
    fs.writeFileSync(file, original);
    const service = new SettingsService({ globalDir, cwd });
    const repo = new SettingsRuleRepository({ service, globalDir });
    await expect(repo.appendAllowRule("Bash(ls*)")).rejects.toThrow(
      /not an array of strings/,
    );
    expect(fs.readFileSync(file, "utf-8")).toBe(original);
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

describe("external audit #16 F1: allow shapes cannot approve indirect execution/write", () => {
  const blocked: [string, string][] = [
    ["find . -exec touch /tmp/PWNED {} +", "find .*"],
    ["find . -exec touch /tmp/PWNED {} +", "find*"],
    ["find . -delete", "find*"],
    ["find . -fprint /tmp/x", "find*"],
    ["/usr/bin/find . -exec rm {} +", "find*"],
    ["env find . -exec rm {} +", "env*"],
    ["sed -n '1w /tmp/PWNED' file", "sed*"],
    ["sed -n '1e rm x' file", "sed*"],
    ["sed -n 's/a/b/e' file", "sed*"],
    ["sed -i 's/a/b/' file", "sed*"],
    ["sort --out=/tmp/x f", "sort*"],
    ["sort --o=/tmp/x f", "sort*"],
    ["sort -o /tmp/x f", "sort*"],
    ["sort --compress-program=evil f", "sort*"],
    ["fd . -x touch /tmp/PWNED", "fd*"],
    ["fd --exec rm", "fd*"],
    ["git stash push -m list", "git stash*"],
    ["git stash", "git stash*"],
    ["git stash pop", "git stash*"],
    ["git worktree add list", "git worktree*"],
    ["git worktree remove list", "git worktree*"],
    ["git log --upload-pack=evil", "git log*"],
    ["git log --output=/tmp/x", "git log*"],
    ["git branch -D feature", "git branch*"],
    ["git config user.name evil", "git config*"],
    ["git remote add origin url", "git remote*"],
    ["git -c core.pager=evil log", "git*"],
    ["git fetch --upload-pack=evil origin", "git fetch*"],
    ["git clone ext::sh -c id", "git clone*"],
    ["awk 'BEGIN{system(\"id\")}' f", "awk*"],
    ["gawk '{print > \"/tmp/x\"}' f", "gawk*"],
    ["perl -e 'unlink q(x)'", "perl*"],
    ["xargs rm", "xargs*"],
    ["rg --pre evil pattern", "rg*"],
    ["uniq in /tmp/out", "uniq*"],
    ["hostname evilname", "hostname*"],
    ["tar --checkpoint-action=exec=evil -cf x.tar .", "tar*"],
    ["LD_PRELOAD=evil ls", "LD_PRELOAD=evil ls*"],
  ];
  it.each(blocked)("shape %s does not cover: %s", (command, pattern) => {
    expect(bashCommandMatches(command, pattern)).toBe(false);
  });

  const covered: [string, string][] = [
    ["find . -name '*.ts' -type f", "find*"],
    ["fd pattern src", "fd*"],
    ["sed -n '1,5p' file", "sed*"],
    ["sort -r f", "sort*"],
    ["git stash list", "git stash*"],
    ["git stash show -p", "git stash*"],
    ["git worktree list --porcelain", "git worktree*"],
    ["git branch -a", "git branch*"],
    ["git config --get user.name", "git config*"],
    ["git config --global --get user.name", "git config*"],
    ["git remote -v", "git remote*"],
    ["git log --oneline -5", "git log*"],
    ["git status --short", "git status*"],
    ["git commit -m x", "git commit*"],
    ["rg -n pattern src", "rg*"],
    ["ls -la", "ls*"],
  ];
  it.each(covered)("shape %s still covers: %s", (command, pattern) => {
    expect(bashCommandMatches(command, pattern)).toBe(true);
  });

  it("exact-line rules still cover screened commands", () => {
    expect(
      bashCommandMatches(
        "find . -exec touch /tmp/x {} +",
        "find . -exec touch /tmp/x {} +",
      ),
    ).toBe(true);
    expect(
      bashCommandMatches("git stash push -m list", "git stash push -m list"),
    ).toBe(true);
  });

  it("read-only judgment agrees on the mixed git forms", () => {
    expect(isReadOnlyCommand("git stash push -m list")).toBe(false);
    expect(isReadOnlyCommand("git worktree add list")).toBe(false);
    expect(isReadOnlyCommand("git log --upload-pack=evil")).toBe(false);
    expect(isReadOnlyCommand("sort --out=/tmp/x f")).toBe(false);
    expect(isReadOnlyCommand("git stash list")).toBe(true);
    expect(isReadOnlyCommand("git worktree list")).toBe(true);
  });

  it("Always generation writes the exact line for screened commands", () => {
    expect(
      generatePolicyRule("Bash", { command: "find . -exec rm {} +" }),
    ).toBe("Bash(find . -exec rm {} +)");
    expect(
      generatePolicyRule("Bash", { command: "sed -n '1w /tmp/x' f" }),
    ).toBe("Bash(sed -n '1w /tmp/x' f)");
    expect(generatePolicyRule("Bash", { command: "git stash push" })).toBe(
      "Bash(git stash push)",
    );
  });
});

describe("external audit #16 F2: escaped quotes cannot hide redirection", () => {
  it("sees redirection after an escaped quote", () => {
    expect(hasRedirection('git status \\" > /tmp/PWNED')).toBe(true);
    expect(
      bashCommandMatches('git status \\" > /tmp/PWNED', "git status*"),
    ).toBe(false);
    expect(
      checkToolPermission(bash('git status \\" > /tmp/PWNED'), {
        policies: ruleListsToPolicies({ allow: ["Bash(git status*)"] }),
      }).permission,
    ).not.toBe("allow");
  });

  it("quoted or escaped redirection characters are text", () => {
    expect(hasRedirection('echo "a > b"')).toBe(false);
    expect(hasRedirection("echo 'a > b'")).toBe(false);
    expect(hasRedirection("echo $'a>b'")).toBe(false);
    expect(hasRedirection("echo \\> not-a-redirection")).toBe(false);
    expect(hasRedirection("git status # > /tmp/x")).toBe(false);
  });

  it("ANSI-C quoting ends where the shell ends it", () => {
    expect(hasRedirection("echo $'\\x3e' > /tmp/x")).toBe(true);
    expect(hasRedirection("echo $'a\\'b' > /tmp/x")).toBe(true);
  });

  it("unterminated quotes fail closed and segments honor quotes", () => {
    expect(hasRedirection('echo "abc > /tmp/x')).toBe(true);
    expect(commandSegments('echo "a; rm x"')).toEqual(['echo "a; rm x"']);
    expect(commandSegments("cat <(rm x; ls)")).toEqual(["cat <(rm x; ls)"]);
    expect(commandSegments("ls 2>&1")).toEqual(["ls 2>&1"]);
    expect(commandSegments("ls # rm x\npwd")).toEqual(["ls", "pwd"]);
  });
});

describe("external audit #16 F3: deny sees process substitution", () => {
  const denied = [
    "cat <(rm x)",
    "tee >(rm x)",
    "diff <(ls) <(rm x)",
    "cat <(cat <(rm x))",
    "source <(rm x)",
    "bash -c 'cat <(rm x)'",
    "cat <(ls; rm x)",
    'echo "$(cat <(rm x))"',
    "if rm x; then echo hi; fi",
    "f() { rm x; }",
  ];
  it.each(denied)("Bash(rm*) denies: %s", (command) => {
    expect(bashCommandMatchesAnySegment(command, "rm*")).toBe(true);
    expect(
      checkToolPermission(bash(command), {
        policies: ruleListsToPolicies({ deny: ["Bash(rm*)"] }),
      }).permission,
    ).toBe("exclude");
  });

  const inert = [
    "echo '<(rm x)'",
    "echo '$(rm x)'",
    'echo "<(rm x)"',
    "cat <(ls)",
    "diff <(ls) <(pwd)",
  ];
  it.each(inert)("Bash(rm*) does not deny inert text: %s", (command) => {
    expect(bashCommandMatchesAnySegment(command, "rm*")).toBe(false);
  });
});

describe("external audit #16 I9: path rules match resolved locations", () => {
  function fixture() {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-ws-"));
    const outside = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-outside-"));
    fs.mkdirSync(path.join(root, "src"));
    fs.mkdirSync(path.join(root, "outside"));
    fs.symlinkSync(outside, path.join(root, "src", "link"));
    fs.symlinkSync(
      path.join(outside, "not-yet.txt"),
      path.join(root, "src", "dangling.txt"),
    );
    return { root, outside, boundary: new WorkspaceBoundary(root) };
  }

  it("traversal and symlink escapes do not wear an inside pattern", () => {
    const { root, boundary } = fixture();
    const match = (candidate: string, pattern: string) =>
      matchesArguments(
        { filepath: candidate },
        { filepath: pattern },
        "allow",
        {
          boundary,
        },
      );
    expect(match("src/../outside/x.ts", "src/**")).toBe(false);
    expect(match("src/link/evil.ts", "src/**")).toBe(false);
    expect(match("src/dangling.txt", "src/**")).toBe(false);
    expect(match("src/a.ts", "src/**")).toBe(true);
    expect(match("src/sub/../a.ts", "src/**")).toBe(true);
    expect(match(path.join(root, "src/a.ts"), "src/**")).toBe(true);
    expect(match("src/./a.ts", "src/a.ts")).toBe(true);
    fs.rmSync(root, { recursive: true, force: true });
  });

  it("explicit outside patterns still match what they name", () => {
    const { root, outside, boundary } = fixture();
    expect(
      matchesArguments(
        { filepath: path.join(outside, "x.ts") },
        { filepath: `${outside}/**` },
        "allow",
        { boundary },
      ),
    ).toBe(true);
    expect(
      matchesArguments(
        { filepath: "../shared/x.ts" },
        { filepath: "../shared/**" },
        "allow",
        { boundary },
      ),
    ).toBe(true);
    expect(
      matchesArguments(
        { filepath: "src/../outside/x.ts" },
        { filepath: "outside/**" },
        "exclude",
        { boundary },
      ),
    ).toBe(true);
    fs.rmSync(root, { recursive: true, force: true });
    fs.rmSync(outside, { recursive: true, force: true });
  });

  it("ApplyPatch rules match every/any named file without a host extractor", () => {
    const { root, boundary } = fixture();
    const patch = (files: string[]) =>
      [
        "*** Begin Patch",
        ...files.flatMap((file) => [
          `*** Update File: ${file}`,
          "@@",
          "-x",
          "+y",
        ]),
        "*** End Patch",
      ].join("\n");
    const check = (
      files: string[],
      rules: ReturnType<typeof ruleListsToPolicies>,
    ) =>
      checkToolPermission(
        { name: "ApplyPatch", arguments: { patch: patch(files) } },
        { policies: rules },
        { boundary },
      ).permission;

    expect(parseToolPattern("ApplyPatch(src/**)", "allow")).toEqual({
      tool: "ApplyPatch",
      permission: "allow",
      argumentMatches: { patch: "src/**" },
    });
    expect(
      check(
        ["src/a.ts", "src/b.ts"],
        ruleListsToPolicies({ allow: ["ApplyPatch(src/**)"] }),
      ),
    ).toBe("allow");
    expect(
      check(
        ["src/a.ts", "outside/b.ts"],
        ruleListsToPolicies({ allow: ["ApplyPatch(src/**)"] }),
      ),
    ).toBe("ask");
    expect(
      check(
        ["src/../outside/b.ts"],
        ruleListsToPolicies({ allow: ["ApplyPatch(src/**)"] }),
      ),
    ).toBe("ask");
    expect(
      check(
        ["src/a.ts", "outside/b.ts"],
        ruleListsToPolicies({ deny: ["ApplyPatch(outside/**)"] }),
      ),
    ).toBe("exclude");
    expect(
      checkToolPermission(
        { name: "ApplyPatch", arguments: { patch: "not a patch" } },
        { policies: ruleListsToPolicies({ deny: ["ApplyPatch(src/**)"] }) },
        { boundary },
      ).permission,
    ).toBe("exclude");
    fs.rmSync(root, { recursive: true, force: true });
  });

  it("Always generation scopes ApplyPatch to its named files", () => {
    const patch = (files: string[]) =>
      [
        "*** Begin Patch",
        ...files.flatMap((file) => [
          `*** Update File: ${file}`,
          "@@",
          "-x",
          "+y",
        ]),
        "*** End Patch",
      ].join("\n");
    expect(
      generatePolicyRule("ApplyPatch", { patch: patch(["src/a.ts"]) }),
    ).toBe("ApplyPatch(src/a.ts)");
    expect(
      generatePolicyRule("ApplyPatch", {
        patch: patch(["src/a.ts", "src/deep/b.ts"]),
      }),
    ).toBe("ApplyPatch(src/**)");
    expect(
      generatePolicyRule("ApplyPatch", { patch: "not a patch" }),
    ).toBeUndefined();
  });
});

describe("external audit #16 I11: engine owns its issued policy tables", () => {
  it("a stale snapshot is still the engine's table after a grant", async () => {
    const rules: string[] = [];
    const engine = new PermissionEngine({
      mode: "default",
      ruleRepository: {
        loadPolicies: () => ruleListsToPolicies({ allow: rules }),
        appendAllowRule: async (rule: string) => {
          rules.push(rule);
        },
      },
    });
    const stale = engine.state.permissions.policies;
    expect(engine.ownsPolicyTable(stale)).toBe(true);
    await engine.persistAllowRule("Bash", { command: "npm test" });
    expect(engine.state.permissions.policies).not.toBe(stale);
    expect(engine.ownsPolicyTable(stale)).toBe(true);
    expect(engine.ownsPolicyTable([...stale])).toBe(false);
    expect(engine.check(bash("npm test --watch")).permission).toBe("allow");
    engine.dispose();
  });
});

describe("review fixes: overlay, absolute modes, always scope, full access", () => {
  it("exclude overlay for an unlisted tool precedes the wildcard catch-all", () => {
    const engine = new PermissionEngine({
      mode: "default",
      overlayPolicies: [{ tool: "mcp__srv__tool", permission: "exclude" }],
    });
    expect(
      engine.check({ name: "mcp__srv__tool", arguments: {} }).permission,
    ).toBe("exclude");
    engine.dispose();
  });

  it("exclusive agent policies narrow absolute modes instead of widening them", () => {
    const engine = new PermissionEngine({ mode: "plan" });
    engine.setAgentPolicies(
      [
        { tool: "Write", permission: "allow" },
        { tool: "*", permission: "allow" },
      ],
      true,
    );
    expect(
      engine.check({
        name: "Write",
        arguments: { filepath: "src/a.ts", content: "x" },
      }).permission,
    ).toBe("exclude");
    engine.switchMode("dontAsk");
    expect(
      engine.check({ name: "Read", arguments: { filepath: "x" } }).permission,
    ).toBe("allow");
    engine.setAgentPolicies([{ tool: "Read", permission: "exclude" }], true);
    expect(
      engine.check({ name: "Read", arguments: { filepath: "x" } }).permission,
    ).toBe("exclude");
    engine.dispose();
  });

  it("always refuses to persist bare rules for unscoped stateful tools", () => {
    expect(generatePolicyRule("Workflow", { script: "x" })).toBeUndefined();
    expect(generatePolicyRule("Computer", { action: "click" })).toBeUndefined();
    expect(generatePolicyRule("SummonTeam", {})).toBeUndefined();
    expect(generatePolicyRule("mcp__srv__tool", {})).toBeUndefined();
    expect(generatePolicyRule("Bash", {})).toBeUndefined();
  });

  it("persistAllowRule does not write anything when no safe rule exists", async () => {
    const rules: string[] = [];
    const engine = new PermissionEngine({
      mode: "default",
      ruleRepository: {
        loadPolicies: () => null,
        appendAllowRule: async (rule) => {
          rules.push(rule);
        },
      },
    });
    await engine.persistAllowRule("Computer", { action: "click" });
    expect(rules).toEqual([]);
    await engine.persistAllowRule("Bash", { command: "ls" });
    expect(rules).toEqual(["Bash(ls*)"]);
    engine.dispose();
  });

  it("authorize full access does not bypass destructive Bash protection", async () => {
    let prompted = 0;
    const engine = new PermissionEngine({
      mode: "default",
      prompter: async () => {
        prompted += 1;
        return { approved: false, decision: "deny" };
      },
    });
    engine.approvals.grantFullAccess();
    const result = await engine.authorize(bash("git reset --hard"));
    expect(result.approved).toBe(false);
    expect(prompted).toBe(1);
    engine.dispose();
  });

  it("authorize rechecks the table when a prompt changes the mode", async () => {
    let engine: PermissionEngine;
    engine = new PermissionEngine({
      mode: "default",
      prompter: async () => {
        engine.switchMode("plan");
        return { approved: true, decision: "once" };
      },
    });
    const result = await engine.authorize({
      name: "Write",
      arguments: { filepath: "src/a.ts", content: "x" },
    });
    expect(result.approved).toBe(false);
    expect(result.check.permission).toBe("exclude");
    engine.dispose();
  });
});

describe("review fixes: lock ownership and empty permissions section", () => {
  it("releasing a broken lock does not remove a successor's lock", async () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-lock-"));
    const lockPath = path.join(dir, "settings.json.lock");
    try {
      await withPermissionWriteLock(
        lockPath,
        async () => {
          // Simulate a stale-break + successor acquisition while this
          // holder is still running.
          fs.writeFileSync(lockPath, "successor-token", "utf8");
        },
        { waitMs: 100 },
      );
      expect(fs.readFileSync(lockPath, "utf8")).toBe("successor-token");
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });

  it("an explicit empty permissions section skips legacy permissions.yaml", () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-rules-"));
    try {
      fs.writeFileSync(
        path.join(dir, "permissions.yaml"),
        "allow:\n  - Bash(ls*)\n",
        "utf8",
      );
      const repo = new SettingsRuleRepository({
        service: {
          load: () => ({
            layers: [{ settings: { permissions: { allow: [] } } }],
            errors: [],
          }),
          watch: () => () => {},
        } as never,
        globalDir: dir,
      });
      expect(repo.loadPolicies()).toEqual([]);
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });
});
