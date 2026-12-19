import { execFileSync } from "child_process";
import fs from "fs";
import os from "os";
import path from "path";
import { fileURLToPath } from "url";

import { afterEach, describe, expect, it } from "vitest";

import { MeetingRoom } from "../room.js";
import type { MeetingMember } from "../types.js";
import { AcpMemberSession } from "./acpMember.js";
import { listKernels, parseKernelRegistry, resolveKernel } from "./kernels.js";
import { assertPathInScope, ScopeViolation } from "./scope.js";
import { WorktreeManager } from "./worktree.js";

const FIXTURE = path.join(
  path.dirname(fileURLToPath(import.meta.url)),
  "fixtures",
  "mockAcpAgent.mjs",
);

const tmpDirs: string[] = [];
function tmpDir(prefix = "tnt-meeting-"): string {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), prefix));
  tmpDirs.push(dir);
  return dir;
}
afterEach(() => {
  for (const dir of tmpDirs.splice(0)) {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

function git(cwd: string, args: string[]): string {
  return execFileSync("git", args, { cwd, encoding: "utf8" });
}

function makeRepo(): string {
  const repo = tmpDir("tnt-meeting-repo-");
  git(repo, ["init", "-q", "-b", "main"]);
  git(repo, ["config", "user.email", "test@tnt.local"]);
  git(repo, ["config", "user.name", "Test"]);
  fs.writeFileSync(path.join(repo, "shared.txt"), "base\n");
  git(repo, ["add", "-A"]);
  git(repo, ["commit", "-qm", "base"]);
  return repo;
}

const member = (over: Partial<MeetingMember> = {}): MeetingMember => ({
  id: "ext",
  name: "外部",
  role: "external",
  status: "idle",
  roundsSpoken: 0,
  kind: "acp",
  kernelId: "mock",
  kernelName: "Mock",
  ...over,
});

function mockSession(cwd: string, mode: string): AcpMemberSession {
  return new AcpMemberSession({
    kernel: {
      id: "mock",
      name: "Mock",
      command: process.execPath,
      args: [FIXTURE],
      env: { MOCK_ACP_MODE: mode },
    },
    cwd,
  });
}

describe("kernel registry", () => {
  it("parses valid entries, reports malformed ones, later wins", () => {
    const { kernels, errors } = parseKernelRegistry([
      { id: "a", name: "A", command: "agent-a" },
      { id: "bad id!", name: "B", command: "x" },
      { id: "a", name: "A2", command: "agent-a2", args: ["--acp"] },
      "nope",
    ]);
    expect(kernels).toHaveLength(1);
    expect(kernels[0].command).toBe("agent-a2");
    expect(errors).toHaveLength(2);
    expect(() => resolveKernel(kernels, "missing")).toThrow(
      /Configured kernels: a/,
    );
    expect(listKernels(kernels, () => false)[0].installed).toBe(false);
  });
});

describe("scope gate (adversarial)", () => {
  it("refuses escapes, .git, symlink exits and dangling symlinks", () => {
    const root = tmpDir();
    const outside = tmpDir("tnt-meeting-outside-");
    fs.mkdirSync(path.join(root, "sub"));
    fs.symlinkSync(outside, path.join(root, "link-out"));
    fs.symlinkSync(
      path.join(outside, "nope.txt"),
      path.join(root, "dangling.txt"),
    );
    fs.symlinkSync(path.join(root, "sub"), path.join(root, "link-in"));

    expect(assertPathInScope(root, "sub/file.txt", { write: true })).toContain(
      "sub",
    );
    expect(
      assertPathInScope(root, "link-in/file.txt", { write: true }),
    ).toBeTruthy();
    for (const target of [
      "../escape.txt",
      path.join(outside, "evil.txt"),
      ".git/config",
      "sub/../../escape.txt",
      "link-out/evil.txt",
      "dangling.txt",
    ]) {
      expect(
        () => assertPathInScope(root, target, { write: true }),
        target,
      ).toThrow(ScopeViolation);
    }
    // Reading through a dangling symlink is refused too.
    expect(() =>
      assertPathInScope(root, "dangling.txt", { write: false }),
    ).toThrow(ScopeViolation);
  });
});

describe("worktree isolation and merge", () => {
  it("isolates member writes, plans, requires confirmation, merges", async () => {
    const repo = makeRepo();
    const manager = new WorktreeManager(repo, "room1");
    expect(await manager.isUsable()).toBe(true);
    const wt = await manager.createFor("alice");
    expect(wt.branch).toBe("tnt-meeting/room1/alice");
    fs.writeFileSync(path.join(wt.path, "alice.txt"), "alice work\n");
    // Host tree untouched while the member works.
    expect(fs.existsSync(path.join(repo, "alice.txt"))).toBe(false);

    const plan = await manager.planMerge("alice");
    expect(plan.changedFiles).toEqual(["alice.txt"]);
    expect(plan.conflicts).toEqual([]);
    expect(plan.empty).toBe(false);

    await expect(
      manager.applyMerge("alice", { confirmed: false }),
    ).rejects.toThrow(/explicit host confirmation/);
    expect(fs.existsSync(path.join(repo, "alice.txt"))).toBe(false);

    await manager.applyMerge("alice", { confirmed: true });
    expect(fs.readFileSync(path.join(repo, "alice.txt"), "utf8")).toBe(
      "alice work\n",
    );
    await manager.remove("alice");
  });

  it("names conflicts and applies nothing", async () => {
    const repo = makeRepo();
    const manager = new WorktreeManager(repo, "room2");
    const wt = await manager.createFor("bob");
    fs.writeFileSync(path.join(wt.path, "shared.txt"), "bob version\n");
    await manager.commitMemberWork("bob", "bob");
    // Host moves the same line after the fork.
    fs.writeFileSync(path.join(repo, "shared.txt"), "host version\n");
    git(repo, ["commit", "-qam", "host move"]);

    const plan = await manager.planMerge("bob");
    expect(plan.conflicts).toContain("shared.txt");
    await expect(
      manager.applyMerge("bob", { confirmed: true }),
    ).rejects.toThrow(/would conflict in: shared\.txt/);
    expect(fs.readFileSync(path.join(repo, "shared.txt"), "utf8")).toBe(
      "host version\n",
    );
    expect(git(repo, ["status", "--porcelain"]).trim()).toBe("");
    await manager.remove("bob", { force: true });
  });

  it("refuses to merge over a dirty host tree", async () => {
    const repo = makeRepo();
    const manager = new WorktreeManager(repo, "room3");
    const wt = await manager.createFor("carol");
    fs.writeFileSync(path.join(wt.path, "carol.txt"), "x\n");
    fs.writeFileSync(path.join(repo, "shared.txt"), "dirty\n");
    await expect(
      manager.applyMerge("carol", { confirmed: true }),
    ).rejects.toThrow(/uncommitted changes/);
    await manager.remove("carol", { force: true });
  });
});

describe("external ACP member end to end", () => {
  it("syncs body only, forwards permission, writes inside scope, reuses session", async () => {
    const cwd = tmpDir();
    const session = mockSession(cwd, "normal");
    const asks: string[] = [];
    const context = {
      requestPermission: async (ask: {
        title: string;
        options: { id: string }[];
      }) => {
        asks.push(ask.title);
        return "allow-once";
      },
    };
    const first = await session.run(
      member(),
      "## Board\nGoal: x",
      new AbortController().signal,
      context,
    );
    expect(first.body).toContain("permission granted");
    expect(first.body).not.toContain("SECRET");
    expect(first.processLog).toContain("SECRET-TOOL");
    expect(first.usage?.tokens).toBe(150);
    expect(fs.existsSync(path.join(cwd, "notes.txt"))).toBe(true);
    expect(asks).toHaveLength(1);

    const second = await session.run(
      member(),
      "again",
      new AbortController().signal,
      context,
    );
    expect(second.body).toContain("round 2");
    expect(second.sessionId).toBe(first.sessionId);
    session.dispose();
  });

  it("denied permission means no write, and the body says so", async () => {
    const cwd = tmpDir();
    const session = mockSession(cwd, "normal");
    const result = await session.run(
      member(),
      "hi",
      new AbortController().signal,
      {
        requestPermission: async () => null,
      },
    );
    expect(result.body).toContain("permission denied");
    expect(fs.existsSync(path.join(cwd, "notes.txt"))).toBe(false);
    session.dispose();
  });

  it("scope gate refuses every escape the agent attempts", async () => {
    const repo = makeRepo();
    const manager = new WorktreeManager(repo, "roomX");
    const wt = await manager.createFor("ext");
    fs.symlinkSync(repo, path.join(wt.path, "link-out"));
    fs.symlinkSync(
      path.join(repo, "nope.txt"),
      path.join(wt.path, "dangling.txt"),
    );
    const session = mockSession(wt.path, "escape");
    const result = await session.run(
      member(),
      "try",
      new AbortController().signal,
      {
        requestPermission: async () => "allow-once",
      },
    );
    expect(result.body).toContain("escape.txt:refused");
    expect(result.body).toContain("tnt-meeting-escape.txt:refused");
    expect(result.body).toContain("config:refused");
    expect(result.body).toContain("evil.txt:refused");
    expect(result.body).toContain("dangling.txt:refused");
    expect(result.body).not.toContain("WROTE");
    expect(fs.existsSync(path.join(repo, "evil.txt"))).toBe(false);
    session.dispose();
    await manager.remove("ext", { force: true });
  });

  it("empty body and crashed agent are explicit failures", async () => {
    const cwd = tmpDir();
    const empty = mockSession(cwd, "empty");
    await expect(
      empty.run(member(), "hi", new AbortController().signal),
    ).rejects.toThrow(/no conclusion body/);
    empty.dispose();

    const failing = mockSession(cwd, "fail");
    await expect(
      failing.run(member(), "hi", new AbortController().signal),
    ).rejects.toThrow(/External member/);
    failing.dispose();

    const missing = new AcpMemberSession({
      kernel: {
        id: "ghost",
        name: "Ghost",
        command: "tnt-no-such-agent-binary",
      },
      cwd,
    });
    await expect(
      missing.run(
        member({ kernelId: "ghost" }),
        "hi",
        new AbortController().signal,
      ),
    ).rejects.toThrow(/failed to start/);
    missing.dispose();
  });

  it("kernel lock: a member cannot run on a different kernel", async () => {
    const session = mockSession(tmpDir(), "normal");
    await expect(
      session.run(
        member({ kernelId: "other" }),
        "hi",
        new AbortController().signal,
      ),
    ).rejects.toThrow(/locked to kernel "other"/);
    session.dispose();
  });
});

describe("room with external member: permission forwarding + context ledger", () => {
  it("forwards permission through room events and keeps process out of context", async () => {
    const cwd = tmpDir();
    const session = mockSession(cwd, "normal");
    const room = new MeetingRoom({
      topic: "外部成员联调",
      members: [
        {
          id: "ext",
          name: "外部",
          role: "external",
          kind: "acp",
          kernelId: "mock",
          kernelName: "Mock",
        },
        { id: "nat", name: "原生", role: "explore" },
      ],
      runner: (m, prompt, signal, context) =>
        m.kind === "acp"
          ? session.run(m, prompt, signal, context)
          : Promise.resolve({ body: "原生汇报", processLog: "SECRET-NATIVE" }),
    });
    const permissionEvents: string[] = [];
    room.on((event) => {
      if (event.type === "permission") {
        permissionEvents.push(event.request.id);
        // Unknown option must not approve anything.
        expect(room.resolvePermission(event.request.id, "bogus")).toBe(false);
        expect(room.resolvePermission(event.request.id, "allow-once")).toBe(
          true,
        );
      }
    });
    await room.start();
    expect(permissionEvents).toHaveLength(1);
    const snapshot = room.snapshot();
    const bodies = snapshot.messages.map((message) => message.body).join("\n");
    expect(bodies).toContain("external member synced body only");
    expect(bodies).not.toContain("SECRET");
    expect(snapshot.board.findings).toContain(
      "external member synced body only",
    );
    expect(room.processLogOf("ext")).toContain("SECRET-TOOL");

    // Context ledger: synced context contains bodies, never process logs,
    // so it stays additive in member count rather than multiplicative.
    const ledger = room.contextLedger("next");
    expect(ledger).toHaveLength(2);
    for (const entry of ledger) expect(entry.syncedBytes).toBeGreaterThan(0);
    const context = room.contextFor(snapshot.members[0], "next");
    expect(context).not.toContain("SECRET");
    session.dispose();
  });

  it("failure is explicit on the member and in the room", async () => {
    const room = new MeetingRoom({
      topic: "失败明示",
      members: [{ id: "a", name: "甲", role: "explore" }],
      runner: async () => {
        throw new Error("provider exploded");
      },
    });
    await room.start();
    const snapshot = room.snapshot();
    expect(snapshot.members[0].status).toBe("failed");
    expect(snapshot.members[0].failure).toBe("provider exploded");
    expect(
      snapshot.messages.some((m) => m.body.includes("provider exploded")),
    ).toBe(true);
  });
});
