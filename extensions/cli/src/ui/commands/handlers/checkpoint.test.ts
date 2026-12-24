import { beforeEach, describe, expect, it, vi } from "vitest";

const state = vi.hoisted(() => ({
  session: {
    sessionId: "session-1",
    workspaceDirectory: "/work/tnt",
  },
  checkpoints: [] as Array<{
    id: string;
    turnIndex: number;
    label?: string;
    createdAt: string;
    tree: string;
    commit: string;
    ref: string;
    repoRoot: string;
  }>,
  restoreResult: {
    restored: ["a.txt"],
    deleted: [],
  },
  restoreError: undefined as Error | undefined,
}));

vi.mock("core/session/index.js", () => ({
  getCurrentSession: () => state.session,
}));

vi.mock("core/session/workspaceCheckpoints.js", () => ({
  listWorkspaceCheckpoints: async () => state.checkpoints,
  findWorkspaceCheckpoint: (sessionId: string, query: string) =>
    state.checkpoints.find(
      (entry) => entry.id === query || String(entry.turnIndex) === query,
    ),
  restoreWorkspaceCheckpoint: async () => {
    if (state.restoreError) throw state.restoreError;
    return {
      checkpoint: state.checkpoints[0],
      restored: state.restoreResult.restored,
      deleted: state.restoreResult.deleted,
      tree: "tree",
    };
  },
}));

import { handleCheckpoint } from "./checkpoint.js";

beforeEach(() => {
  state.checkpoints = [
    {
      id: "cp-1",
      turnIndex: 1,
      label: "before turn 1",
      createdAt: "2026-12-24T00:00:00.000Z",
      tree: "t1",
      commit: "c1",
      ref: "refs/tnt/checkpoints/x/cp-1",
      repoRoot: "/work/tnt",
    },
    {
      id: "cp-2",
      turnIndex: 2,
      label: "before turn 2",
      createdAt: "2026-12-24T01:00:00.000Z",
      tree: "t2",
      commit: "c2",
      ref: "refs/tnt/checkpoints/x/cp-2",
      repoRoot: "/work/tnt",
    },
  ];
  state.restoreResult = { restored: ["a.txt"], deleted: [] };
  state.restoreError = undefined;
});

describe("handleCheckpoint", () => {
  it("lists checkpoints with no arguments", async () => {
    const result = await handleCheckpoint([]);
    expect(result.output).toContain("cp-1");
    expect(result.output).toContain("cp-2");
    expect(result.output).toContain("turn 1");
  });

  it("says so when a session has no checkpoints", async () => {
    state.checkpoints = [];
    const result = await handleCheckpoint(["list"]);
    expect(result.output).toContain("No checkpoints");
  });

  it("restores by id or turn and reports the counts", async () => {
    const result = await handleCheckpoint(["restore", "1"]);
    expect(result.output).toContain("cp-1");
    expect(result.output).toContain("1 files written");
  });

  it("reports a missing restore argument", async () => {
    const result = await handleCheckpoint(["restore"]);
    expect(result.output).toContain("/checkpoint restore");
  });

  it("reports an unknown checkpoint", async () => {
    const result = await handleCheckpoint(["restore", "99"]);
    expect(result.output).toContain("No checkpoint matches 99");
  });

  it("reports a failed restore", async () => {
    state.restoreError = new Error("disk full");
    const result = await handleCheckpoint(["restore", "cp-1"]);
    expect(result.output).toContain("disk full");
  });

  it("rejects an unknown subcommand", async () => {
    const result = await handleCheckpoint(["frobnicate"]);
    expect(result.output).toContain("frobnicate");
  });
});
