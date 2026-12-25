import { describe, expect, it, vi } from "vitest";

import {
  buildAgentPanelMachines,
  checkoutAgentPanelBranch,
  createAgentPanelBranch,
  isValidBranchName,
  normalizeCurrentBranch,
  parseBranchList,
  readAgentPanelBranches,
  readAgentPanelContext,
  type GitRunner,
} from "./agentPanelGit";

describe("agentPanelGit", () => {
  it("parses branch list output and drops blank lines", () => {
    expect(parseBranchList("main\n  feat/agent-panel \n\nfix\n")).toEqual([
      "main",
      "feat/agent-panel",
      "fix",
    ]);
  });

  it("treats a detached HEAD as no branch", () => {
    expect(normalizeCurrentBranch("HEAD\n")).toBeUndefined();
    expect(normalizeCurrentBranch("release\n")).toBe("release");
  });

  it("rejects unsafe branch names", () => {
    expect(isValidBranchName("feature/agent-panel")).toBe(true);
    expect(isValidBranchName("--track")).toBe(false);
    expect(isValidBranchName("a..b")).toBe(false);
    expect(isValidBranchName("has space")).toBe(false);
    expect(isValidBranchName("trailing/")).toBe(false);
    expect(isValidBranchName("")).toBe(false);
  });

  it("builds the context from the workspace and current branch", async () => {
    const git: GitRunner = vi.fn(async (_cwd, args) => {
      if (args[0] === "rev-parse") {
        return "feat/agent-panel\n";
      }
      return "";
    });
    const context = await readAgentPanelContext(
      ["/home/lin/projects/tnt"],
      git,
      { kind: "local" },
    );
    expect(context).toEqual({
      branch: "feat/agent-panel",
      isGit: true,
      machine: "local",
      machines: [{ id: "local", kind: "local", current: true }],
    });
  });

  it("falls back to a non-git context when git fails", async () => {
    const git: GitRunner = vi.fn(async () => {
      throw new Error("not a repository");
    });
    const context = await readAgentPanelContext(["/tmp/plain"], git);
    expect(context.branch).toBeUndefined();
    expect(context.isGit).toBe(false);
  });

  it("lists the local machine and the remote host when connected", () => {
    expect(buildAgentPanelMachines({ kind: "local" })).toEqual([
      { id: "local", kind: "local", current: true },
    ]);
    expect(
      buildAgentPanelMachines({ kind: "remote", remoteName: "ssh-remote" }),
    ).toEqual([
      {
        id: "remote",
        kind: "remote",
        remoteName: "ssh-remote",
        current: true,
      },
      { id: "local", kind: "local", current: false },
    ]);
  });

  it("lists branches with the current one", async () => {
    const git: GitRunner = vi.fn(async (_cwd, args) => {
      if (args[0] === "rev-parse") {
        return "main\n";
      }
      return "main\nfeat/agent-panel\n";
    });
    await expect(readAgentPanelBranches("/repo", git)).resolves.toEqual({
      current: "main",
      branches: ["main", "feat/agent-panel"],
    });
  });

  it("checks out and creates branches then returns the fresh list", async () => {
    let current = "main";
    let branches = ["main", "feat/agent-panel"];
    const git: GitRunner = vi.fn(async (_cwd, args) => {
      if (args[0] === "rev-parse") {
        return `${current}\n`;
      }
      if (args[0] === "for-each-ref") {
        return `${branches.join("\n")}\n`;
      }
      if (args[0] === "checkout" && args[1] === "-b") {
        current = args[2];
        branches = [...branches, current];
      } else if (args[0] === "checkout") {
        current = args[1];
      }
      return "";
    });

    await expect(
      checkoutAgentPanelBranch("/repo", "feat/agent-panel", git),
    ).resolves.toEqual({
      current: "feat/agent-panel",
      branches: ["main", "feat/agent-panel"],
    });

    await expect(
      createAgentPanelBranch("/repo", "feat/next", git),
    ).resolves.toEqual({
      current: "feat/next",
      branches: ["main", "feat/agent-panel", "feat/next"],
    });

    await expect(createAgentPanelBranch("/repo", "--bad", git)).rejects.toThrow(
      "Invalid branch name",
    );
  });

  it("refuses to switch or create branches in a dirty worktree", async () => {
    const git: GitRunner = vi.fn(async (_cwd, args) => {
      if (args[0] === "status") {
        return " M src/a.ts\n";
      }
      if (args[0] === "rev-parse") {
        return "main\n";
      }
      return "";
    });
    await expect(
      checkoutAgentPanelBranch("/repo", "feat/next", git),
    ).rejects.toThrow(/uncommitted changes/);
    await expect(
      createAgentPanelBranch("/repo", "feat/new", git),
    ).rejects.toThrow(/uncommitted changes/);
    expect(git).not.toHaveBeenCalledWith("/repo", ["checkout", "feat/next"]);
  });

  it("returns an empty list for a missing workspace", async () => {
    await expect(readAgentPanelBranches("", vi.fn())).resolves.toEqual({
      branches: [],
    });
  });
});
