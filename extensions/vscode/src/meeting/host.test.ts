import { execFileSync } from "child_process";
import fs from "fs";
import os from "os";
import path from "path";

import { describe, expect, it, vi } from "vitest";

import { MeetingHostService } from "./host";

function makeRepo(): string {
  const repo = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-meeting-vscode-"));
  const git = (args: string[]) =>
    execFileSync("git", args, { cwd: repo, encoding: "utf8" });
  git(["init", "-q", "-b", "main"]);
  git(["config", "user.email", "test@tnt.local"]);
  git(["config", "user.name", "Test"]);
  fs.writeFileSync(path.join(repo, "base.txt"), "base\n");
  git(["add", "-A"]);
  git(["commit", "-qm", "base"]);
  return repo;
}

const FIXTURE = path.resolve(
  __dirname,
  "../../../../core/meeting/node/fixtures/mockAcpAgent.mjs",
);

describe("MeetingHostService", () => {
  it("runs native + external members isolated, forwards permission, merges on confirm", async () => {
    const repo = makeRepo();
    const events: string[] = [];
    const host = new MeetingHostService({
      workspaceRoot: () => repo,
      kernelSetting: () => [
        {
          id: "mock",
          name: "Mock",
          command: process.execPath,
          args: [FIXTURE],
          env: { MOCK_ACP_MODE: "normal" },
        },
      ],
      nativeRunner: async (member) => ({
        body: `${member.name} native report`,
        processLog: "native process",
        usage: { tokens: 10 },
      }),
      emit: (event) => events.push(event.type),
    });

    const state = await host.create({
      topic: "宿主联调",
      members: [
        { kind: "native", role: "architect" },
        { kind: "acp", role: "external", kernelId: "mock" },
      ],
      isolate: true,
    });
    expect(state.snapshot?.members).toHaveLength(2);
    expect(state.snapshot?.members[1].kernelName).toBe("Mock");
    expect(state.snapshot?.members[1].branch).toContain("tnt-meeting/");
    expect(state.isolationNote).toBeUndefined();
    // Kernel env never reaches the panel state.
    expect(JSON.stringify(state.kernels)).not.toContain("MOCK_ACP_MODE");

    await vi.waitFor(() =>
      expect(host.state().pendingPermissions).toHaveLength(1),
    );
    const request = host.state().pendingPermissions[0];
    expect(() => host.answerPermission(request.id, "bogus")).toThrow(
      /no longer pending/,
    );
    host.answerPermission(request.id, "allow-once");
    await vi.waitFor(() => expect(host.isRunning).toBe(false));

    const snapshot = host.state().snapshot!;
    const bodies = snapshot.messages.map((m) => m.body).join("\n");
    expect(bodies).toContain("native report");
    expect(bodies).toContain("external member synced body only");
    expect(bodies).not.toContain("SECRET");
    expect(events).toContain("permission");
    expect(host.processLog("mock").processLog).toContain("SECRET-TOOL");
    // External member wrote only in its worktree.
    expect(fs.existsSync(path.join(repo, "notes.txt"))).toBe(false);

    const plan = await host.mergePlan("mock");
    expect(plan.changedFiles).toContain("notes.txt");
    expect(plan.conflicts).toEqual([]);
    await expect(host.mergeApply("mock", false)).rejects.toThrow(
      /explicit host confirmation/,
    );
    await host.mergeApply("mock", true);
    expect(fs.existsSync(path.join(repo, "notes.txt"))).toBe(true);

    host.stop();
    fs.rmSync(repo, { recursive: true, force: true });
  });

  it("unknown kernel and empty topic fail explicitly before a room exists", async () => {
    const host = new MeetingHostService({
      workspaceRoot: () => undefined,
      kernelSetting: () => [],
      nativeRunner: async () => ({ body: "x" }),
      emit: () => undefined,
    });
    await expect(
      host.create({
        topic: "t",
        members: [{ kind: "acp", role: "external", kernelId: "ghost" }],
      }),
    ).rejects.toThrow(/Unknown agent kernel "ghost"/);
    await expect(
      host.create({ topic: " ", members: [{ kind: "native", role: "a" }] }),
    ).rejects.toThrow(/needs a topic/);
    expect(host.state().snapshot).toBeNull();
    expect(host.state().kernels).toEqual([]);
  });

  it("non-git workspace degrades with an explicit isolation note", async () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-meeting-nogit-"));
    const host = new MeetingHostService({
      workspaceRoot: () => dir,
      kernelSetting: () => [{ id: "bad id", name: "B", command: "x" }],
      nativeRunner: async () => ({ body: "ok" }),
      emit: () => undefined,
    });
    const state = await host.create({
      topic: "t",
      members: [{ kind: "native", role: "architect" }],
      isolate: true,
    });
    expect(state.isolationNote).toContain("not a git checkout");
    expect(state.kernelErrors.length).toBeGreaterThan(0);
    await vi.waitFor(() => expect(host.isRunning).toBe(false));
    host.stop();
    fs.rmSync(dir, { recursive: true, force: true });
  });
});
