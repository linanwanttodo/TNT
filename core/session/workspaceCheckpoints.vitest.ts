import { execFileSync } from "child_process";
import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import {
  createWorkspaceCheckpoint,
  findWorkspaceCheckpoint,
  listWorkspaceCheckpoints,
  restoreWorkspaceCheckpoint,
} from "./workspaceCheckpoints.js";
import { getSessionRoot } from "./paths.js";

let tempRoot: string;
let repo: string;
let previousGlobalDir: string | undefined;
const sessionId = "checkpoint-session";

function runGit(args: string[], cwd = repo): string {
  return execFileSync("git", ["-C", cwd, ...args], {
    encoding: "utf-8",
    env: {
      ...process.env,
      GIT_AUTHOR_NAME: "test",
      GIT_AUTHOR_EMAIL: "test@example.com",
      GIT_COMMITTER_NAME: "test",
      GIT_COMMITTER_EMAIL: "test@example.com",
    },
  }).trim();
}

function initRepo(): string {
  const dir = path.join(tempRoot, "repo");
  fs.mkdirSync(dir, { recursive: true });
  runGit(["init", "-q"], dir);
  fs.writeFileSync(path.join(dir, "tracked.txt"), "v1\n");
  fs.writeFileSync(path.join(dir, ".gitignore"), "ignored.txt\n");
  runGit(["add", "tracked.txt", ".gitignore"], dir);
  runGit(["commit", "-qm", "init"], dir);
  return dir;
}

beforeEach(() => {
  tempRoot = fs.mkdtempSync(
    path.join(os.tmpdir(), "tnt-workspace-checkpoints-"),
  );
  previousGlobalDir = process.env.TNT_GLOBAL_DIR;
  process.env.TNT_GLOBAL_DIR = path.join(tempRoot, "tnt");
  repo = initRepo();
});

afterEach(() => {
  fs.rmSync(tempRoot, { recursive: true, force: true });
  if (previousGlobalDir === undefined) delete process.env.TNT_GLOBAL_DIR;
  else process.env.TNT_GLOBAL_DIR = previousGlobalDir;
});

describe("git workspace checkpoints", () => {
  it("captures modified and untracked files and restores them", async () => {
    fs.writeFileSync(
      path.join(repo, "tracked.txt"),
      "modified before checkpoint\n",
    );
    fs.writeFileSync(
      path.join(repo, "untracked.txt"),
      "untracked at checkpoint\n",
    );
    const checkpoint = await createWorkspaceCheckpoint({
      sessionId,
      workspaceDir: repo,
      turnIndex: 1,
    });
    expect(checkpoint?.id).toBe("cp-1");
    expect(checkpoint?.tree).toMatch(/^[0-9a-f]{40}$/);

    fs.writeFileSync(
      path.join(repo, "tracked.txt"),
      "changed after checkpoint\n",
    );
    fs.writeFileSync(path.join(repo, "untracked.txt"), "changed untracked\n");
    fs.writeFileSync(path.join(repo, "created-later.txt"), "new file\n");
    fs.writeFileSync(path.join(repo, "ignored.txt"), "ignored stays mine\n");

    const result = await restoreWorkspaceCheckpoint({
      sessionId,
      workspaceDir: repo,
      checkpointId: checkpoint!.id,
    });

    expect(fs.readFileSync(path.join(repo, "tracked.txt"), "utf-8")).toBe(
      "modified before checkpoint\n",
    );
    expect(fs.readFileSync(path.join(repo, "untracked.txt"), "utf-8")).toBe(
      "untracked at checkpoint\n",
    );
    expect(fs.existsSync(path.join(repo, "created-later.txt"))).toBe(false);
    // Ignored files are never part of a checkpoint and are left alone.
    expect(fs.readFileSync(path.join(repo, "ignored.txt"), "utf-8")).toBe(
      "ignored stays mine\n",
    );
    expect(result.deleted).toContain("created-later.txt");
    expect(result.restored).toContain("tracked.txt");
    expect(result.restored).toContain("untracked.txt");
  });

  it("leaves the user's index, HEAD and stash list untouched", async () => {
    await createWorkspaceCheckpoint({
      sessionId,
      workspaceDir: repo,
      turnIndex: 1,
    });
    fs.writeFileSync(path.join(repo, "tracked.txt"), "staged change\n");
    runGit(["add", "tracked.txt"]);
    const indexBefore = fs.readFileSync(path.join(repo, ".git", "index"));
    const headBefore = runGit(["rev-parse", "HEAD"]);

    await restoreWorkspaceCheckpoint({
      sessionId,
      workspaceDir: repo,
      checkpointId: "cp-1",
    });

    expect(
      fs.readFileSync(path.join(repo, ".git", "index")).equals(indexBefore),
    ).toBe(true);
    expect(runGit(["rev-parse", "HEAD"])).toBe(headBefore);
    expect(runGit(["stash", "list"])).toBe("");
    expect(runGit(["diff", "--cached", "--name-only"])).toBe("tracked.txt");
    // The worktree came back; the user's staged blob is still the staged one.
    expect(fs.readFileSync(path.join(repo, "tracked.txt"), "utf-8")).toBe(
      "v1\n",
    );
    expect(runGit(["show", ":tracked.txt"])).toBe("staged change");
  });

  it("restores an earlier point after a later checkpoint exists", async () => {
    fs.writeFileSync(path.join(repo, "tracked.txt"), "B\n");
    await createWorkspaceCheckpoint({
      sessionId,
      workspaceDir: repo,
      turnIndex: 1,
    });
    fs.writeFileSync(path.join(repo, "tracked.txt"), "C\n");
    const second = await createWorkspaceCheckpoint({
      sessionId,
      workspaceDir: repo,
      turnIndex: 2,
    });
    fs.writeFileSync(path.join(repo, "tracked.txt"), "D\n");

    await restoreWorkspaceCheckpoint({
      sessionId,
      workspaceDir: repo,
      checkpointId: "1",
    });
    expect(fs.readFileSync(path.join(repo, "tracked.txt"), "utf-8")).toBe(
      "B\n",
    );

    await restoreWorkspaceCheckpoint({
      sessionId,
      workspaceDir: repo,
      checkpointId: second!.id,
    });
    expect(fs.readFileSync(path.join(repo, "tracked.txt"), "utf-8")).toBe(
      "C\n",
    );

    const listed = await listWorkspaceCheckpoints(sessionId);
    expect(listed.map((entry) => entry.id)).toEqual(["cp-1", "cp-2"]);
    expect(findWorkspaceCheckpoint(sessionId, "2")?.tree).toBe(second?.tree);
  });

  it("rolls back when a restore fails partway through", async () => {
    await createWorkspaceCheckpoint({
      sessionId,
      workspaceDir: repo,
      turnIndex: 1,
    });
    fs.writeFileSync(path.join(repo, "tracked.txt"), "keep me\n");
    fs.writeFileSync(path.join(repo, "extra.txt"), "also keep me\n");

    await expect(
      restoreWorkspaceCheckpoint({
        sessionId,
        workspaceDir: repo,
        checkpointId: "cp-1",
        onApplied: () => {
          throw new Error("injected failure");
        },
      }),
    ).rejects.toThrow("injected failure");

    expect(fs.readFileSync(path.join(repo, "tracked.txt"), "utf-8")).toBe(
      "keep me\n",
    );
    expect(fs.readFileSync(path.join(repo, "extra.txt"), "utf-8")).toBe(
      "also keep me\n",
    );
    expect(
      runGit(["for-each-ref", "--format=%(refname)", "refs/tnt/checkpoints"]),
    ).not.toContain("tx-");
  });

  it("stores checkpoint metadata under the session directory", async () => {
    await createWorkspaceCheckpoint({
      sessionId,
      workspaceDir: repo,
      turnIndex: 1,
    });
    const dir = path.join(getSessionRoot(sessionId), "checkpoints");
    expect(fs.existsSync(path.join(dir, "workspace-checkpoints.json"))).toBe(
      true,
    );
    expect(fs.readdirSync(dir).some((name) => name.startsWith("index-"))).toBe(
      true,
    );
    // Nothing checkpoint-related was created inside the workspace.
    expect(
      fs.readdirSync(repo).filter((name) => name.startsWith(".tnt")),
    ).toEqual([]);
  });

  it("skips workspaces that are not git repositories", async () => {
    const plain = path.join(tempRoot, "plain");
    fs.mkdirSync(plain);
    fs.writeFileSync(path.join(plain, "file.txt"), "hi\n");
    const checkpoint = await createWorkspaceCheckpoint({
      sessionId,
      workspaceDir: plain,
      turnIndex: 1,
    });
    expect(checkpoint).toBeUndefined();
    await expect(
      restoreWorkspaceCheckpoint({
        sessionId,
        workspaceDir: plain,
        checkpointId: "cp-1",
      }),
    ).rejects.toThrow(/Unknown checkpoint/);
  });
});
