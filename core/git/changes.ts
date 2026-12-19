import { execFile } from "child_process";
import * as fs from "fs";
import * as path from "path";

import {
  GitChangesResult,
  GitFileChange,
  parseNumstat,
  parsePorcelainStatus,
} from "./changesShared.js";

export type {
  GitChangesResult,
  GitFileChange,
  GitScope,
} from "./changesShared.js";
export {
  filterByScope,
  parseNumstat,
  parsePorcelainStatus,
  summarizeChanges,
} from "./changesShared.js";

/**
 * Real git working-tree state for the Agent window Changes panel.
 * Everything shells out to the user's `git` in the workspace root;
 * nothing here invents state. Paths returned are repo-relative.
 */

function runGit(
  cwd: string,
  args: string[],
): Promise<{ stdout: string; stderr: string; code: number }> {
  return new Promise((resolve) => {
    execFile(
      "git",
      args,
      { cwd, maxBuffer: 16 * 1024 * 1024 },
      (error, stdout, stderr) => {
        resolve({
          stdout: stdout ?? "",
          stderr: stderr ?? "",
          code:
            error && typeof (error as { code?: unknown }).code === "number"
              ? ((error as { code: number }).code as number)
              : error
                ? 1
                : 0,
        });
      },
    );
  });
}

async function repoRoot(cwd: string): Promise<string | null> {
  const result = await runGit(cwd, ["rev-parse", "--show-toplevel"]);
  if (result.code !== 0) {
    return null;
  }
  return result.stdout.trim() || null;
}

export async function getGitChanges(cwd: string): Promise<GitChangesResult> {
  if (!cwd || !fs.existsSync(cwd)) {
    return {
      root: null,
      branch: null,
      branches: [],
      files: [],
      error: "No workspace folder is open.",
    };
  }
  const root = await repoRoot(cwd);
  if (!root) {
    return {
      root: null,
      branch: null,
      branches: [],
      files: [],
      error: "Workspace is not a git repository.",
    };
  }

  const [status, stagedNumstat, unstagedNumstat, branchResult, branchList] =
    await Promise.all([
      runGit(root, ["status", "--porcelain=v1", "-z", "--untracked-files=all"]),
      runGit(root, ["diff", "--cached", "--numstat", "-z"]),
      runGit(root, ["diff", "--numstat", "-z"]),
      runGit(root, ["rev-parse", "--abbrev-ref", "HEAD"]),
      runGit(root, ["branch", "--format=%(refname:short)"]),
    ]);

  const staged = parseNumstat(stagedNumstat.stdout);
  const unstaged = parseNumstat(unstagedNumstat.stdout);
  const files: GitFileChange[] = parsePorcelainStatus(status.stdout).map(
    (entry) => {
      const s = staged.get(entry.path);
      const u = unstaged.get(entry.path);
      let unstagedAdditions = u?.additions ?? 0;
      const untracked = entry.indexStatus === "?";
      if (untracked) {
        // Untracked files have no diff; count their lines honestly.
        try {
          const content = fs.readFileSync(path.join(root, entry.path), "utf8");
          unstagedAdditions =
            content.length === 0
              ? 0
              : content.split("\n").length - (content.endsWith("\n") ? 1 : 0);
        } catch {
          unstagedAdditions = 0;
        }
      }
      return {
        ...entry,
        stagedAdditions: s?.additions ?? 0,
        stagedDeletions: s?.deletions ?? 0,
        unstagedAdditions,
        unstagedDeletions: u?.deletions ?? 0,
        binary: Boolean(s?.binary || u?.binary),
      };
    },
  );

  const branch =
    branchResult.code === 0 ? branchResult.stdout.trim() || null : null;
  return {
    root,
    branch: branch === "HEAD" ? null : branch,
    branches: branchList.stdout
      .split("\n")
      .map((b) => b.trim())
      .filter(Boolean),
    files,
  };
}

function assertRepoRelativePath(filePath: string): void {
  if (
    !filePath ||
    path.isAbsolute(filePath) ||
    filePath.split(/[\\/]/).includes("..")
  ) {
    throw new Error(`Refusing to operate on path outside the repo: ${filePath}`);
  }
}

async function requireRoot(cwd: string): Promise<string> {
  const root = await repoRoot(cwd);
  if (!root) {
    throw new Error("Workspace is not a git repository.");
  }
  return root;
}

export async function gitStage(cwd: string, filePath: string): Promise<void> {
  assertRepoRelativePath(filePath);
  const root = await requireRoot(cwd);
  const result = await runGit(root, ["add", "--", filePath]);
  if (result.code !== 0) {
    throw new Error(result.stderr.trim() || `git add failed for ${filePath}`);
  }
}

export async function gitUnstage(
  cwd: string,
  filePath: string,
): Promise<void> {
  assertRepoRelativePath(filePath);
  const root = await requireRoot(cwd);
  const result = await runGit(root, ["restore", "--staged", "--", filePath]);
  if (result.code !== 0) {
    throw new Error(
      result.stderr.trim() || `git restore --staged failed for ${filePath}`,
    );
  }
}

/**
 * Discard all changes to a file: staged and unstaged for tracked files,
 * deletion for untracked files. The caller must confirm with the user.
 */
export async function gitRevert(cwd: string, filePath: string): Promise<void> {
  assertRepoRelativePath(filePath);
  const root = await requireRoot(cwd);
  const tracked = await runGit(root, [
    "ls-files",
    "--error-unmatch",
    "--",
    filePath,
  ]);
  if (tracked.code !== 0) {
    // Untracked: reverting means removing the file.
    fs.rmSync(path.join(root, filePath), { force: true });
    return;
  }
  const result = await runGit(root, [
    "restore",
    "--staged",
    "--worktree",
    "--",
    filePath,
  ]);
  if (result.code !== 0) {
    throw new Error(
      result.stderr.trim() || `git restore failed for ${filePath}`,
    );
  }
}

export async function gitCheckoutBranch(
  cwd: string,
  branch: string,
): Promise<void> {
  if (!branch || branch.startsWith("-")) {
    throw new Error(`Invalid branch name: ${branch}`);
  }
  const root = await requireRoot(cwd);
  const result = await runGit(root, ["checkout", branch]);
  if (result.code !== 0) {
    throw new Error(
      result.stderr.trim() || `git checkout ${branch} failed`,
    );
  }
}
