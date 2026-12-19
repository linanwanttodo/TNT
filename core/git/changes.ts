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
        // A symlinked entry is not followed: its target may live
        // outside the repo, and even its line count is not ours to
        // report. Only regular files are read.
        try {
          const stat = fs.lstatSync(path.join(root, entry.path));
          if (!stat.isFile()) {
            throw new Error("not a regular file");
          }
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
  const segments =
    typeof filePath === "string" ? filePath.split(/[\\/]/) : [];
  if (
    !filePath ||
    typeof filePath !== "string" ||
    filePath.includes("\0") ||
    path.isAbsolute(filePath) ||
    segments.some(
      (segment) =>
        segment === ".." ||
        segment === "." ||
        segment === "" ||
        // .git is never a working-tree file: reverting/staging paths
        // inside it would delete or index repository internals
        // (config, hooks) that git status never lists.
        segment.toLowerCase() === ".git",
    )
  ) {
    throw new Error(`Refusing to operate on path outside the repo: ${filePath}`);
  }
}

/**
 * Verifies that a repo-relative path stays inside the repo on disk, not
 * just lexically. An intermediate symbolic link (repo/link -> /elsewhere)
 * makes `link/victim.txt` lexically relative while the file it names is
 * outside; deleting or restoring through it would touch that outside
 * file. Intermediate links are refused outright - git status does not
 * descend into symlinked directories, so no listed change ever needs
 * one. A leaf link is fine: staging/reverting/deleting it acts on the
 * link itself, which is a real repo entry.
 */
function assertPathStaysInRepo(root: string, filePath: string): void {
  const realRoot = fs.realpathSync(root);
  const segments = filePath.split(/[\\/]/);
  let current = realRoot;
  for (let i = 0; i < segments.length; i++) {
    current = path.join(current, segments[i]);
    let stat: fs.Stats;
    try {
      stat = fs.lstatSync(current);
    } catch (error) {
      const code = (error as NodeJS.ErrnoException).code;
      if (code === "ENOENT") {
        // Deleted tracked file (or its parent): nothing on disk can
        // redirect the remaining segments, and git restore recreates
        // them inside the repo.
        return;
      }
      throw new Error(
        `Refusing to operate on path outside the repo: ${filePath}`,
      );
    }
    const isLeaf = i === segments.length - 1;
    if (!isLeaf && stat.isSymbolicLink()) {
      throw new Error(
        `Refusing to operate on ${filePath}: ` +
          `${segments.slice(0, i + 1).join("/")} is a symbolic link, ` +
          `so the path may resolve outside the repo.`,
      );
    }
    if (!isLeaf && !stat.isDirectory()) {
      throw new Error(
        `Refusing to operate on path outside the repo: ${filePath}`,
      );
    }
  }
  // Belt and braces: the parent directory's real location must be the
  // repo root or inside it. (The leaf itself may be a link to anywhere;
  // acting on it acts on the link, not its target.)
  const parent = path.dirname(path.join(realRoot, filePath));
  try {
    const realParent = fs.realpathSync(parent);
    if (
      realParent !== realRoot &&
      !realParent.startsWith(realRoot + path.sep)
    ) {
      throw new Error(
        `Refusing to operate on path outside the repo: ${filePath}`,
      );
    }
  } catch (error) {
    if (error instanceof Error && error.message.startsWith("Refusing")) {
      throw error;
    }
    // Parent does not exist yet (deleted tracked file); the segment
    // walk above already verified every existing ancestor.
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
  assertPathStaysInRepo(root, filePath);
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
  assertPathStaysInRepo(root, filePath);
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
  assertPathStaysInRepo(root, filePath);
  const tracked = await runGit(root, [
    "ls-files",
    "--error-unmatch",
    "--",
    filePath,
  ]);
  if (tracked.code !== 0) {
    // Untracked: reverting means removing the file. Only a regular
    // file or a leaf symbolic link (removed as a link, never followed)
    // may be deleted this way; a directory is refused rather than
    // recursively removed, since git lists untracked files singly.
    const target = path.join(fs.realpathSync(root), filePath);
    let stat: fs.Stats;
    try {
      stat = fs.lstatSync(target);
    } catch {
      return; // Already gone; reverting is a no-op.
    }
    if (!stat.isFile() && !stat.isSymbolicLink()) {
      throw new Error(
        `Refusing to revert ${filePath}: it is not a regular file.`,
      );
    }
    fs.unlinkSync(target);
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
  if (!branch || typeof branch !== "string" || branch.startsWith("-")) {
    throw new Error(`Invalid branch name: ${branch}`);
  }
  const root = await requireRoot(cwd);
  // Only an existing local branch may be checked out. Anything else
  // (`git checkout .` discards the working tree, a pathspec or a
  // revision detaches HEAD) is not what the branch picker offers and
  // must not be reachable from a webview-supplied string.
  const branches = await runGit(root, [
    "branch",
    "--format=%(refname:short)",
  ]);
  const known = branches.stdout
    .split("\n")
    .map((b) => b.trim())
    .filter(Boolean);
  if (!known.includes(branch)) {
    throw new Error(`Invalid branch name: ${branch}`);
  }
  const result = await runGit(root, ["checkout", branch]);
  if (result.code !== 0) {
    throw new Error(
      result.stderr.trim() || `git checkout ${branch} failed`,
    );
  }
}
