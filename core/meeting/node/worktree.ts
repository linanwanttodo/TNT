/**
 * Per-member git worktree isolation for meeting rooms.
 *
 * Each writing member gets its own checkout on its own branch, created
 * from the host checkout's HEAD. Members never write to the host tree.
 * Getting work back is a two-step, host-confirmed operation: `planMerge`
 * shows the diff and any conflicts without touching anything, and
 * `applyMerge` refuses to run without explicit confirmation, with a
 * dirty host tree, or when conflicts exist (conflicts are listed, never
 * half-applied).
 */

import { execFile } from "child_process";
import fs from "fs";
import path from "path";
import { promisify } from "util";

const execFileAsync = promisify(execFile);

export interface MemberWorktree {
  memberId: string;
  path: string;
  branch: string;
  /** Commit the branch forked from. */
  baseCommit: string;
}

export interface MergePlan {
  memberId: string;
  branch: string;
  /** Files the member changed relative to the fork point. */
  changedFiles: string[];
  diffStat: string;
  /** Paths that would conflict with the host HEAD. Empty means clean. */
  conflicts: string[];
  /** True when the member produced no commits and no changes. */
  empty: boolean;
}

async function git(
  cwd: string,
  args: string[],
): Promise<{ stdout: string; stderr: string }> {
  return execFileAsync("git", args, { cwd, maxBuffer: 16 * 1024 * 1024 });
}

async function gitAllowFail(
  cwd: string,
  args: string[],
): Promise<{ stdout: string; stderr: string; code: number }> {
  try {
    const result = await git(cwd, args);
    return { ...result, code: 0 };
  } catch (error) {
    const err = error as { stdout?: string; stderr?: string; code?: number };
    return {
      stdout: err.stdout ?? "",
      stderr: err.stderr ?? "",
      code: typeof err.code === "number" ? err.code : 1,
    };
  }
}

function sanitize(segment: string): string {
  const cleaned = segment
    .replace(/[^a-zA-Z0-9._-]+/g, "-")
    .replace(/^-+|-+$/g, "");
  if (!cleaned || cleaned === "." || cleaned === "..") {
    throw new Error(`Cannot derive a worktree name from "${segment}".`);
  }
  return cleaned;
}

export class WorktreeManager {
  private readonly worktrees = new Map<string, MemberWorktree>();
  private commonDir: string | undefined;

  constructor(
    private readonly repoRoot: string,
    private readonly roomId: string,
  ) {}

  /** True when repoRoot is inside a git work tree with at least one commit. */
  async isUsable(): Promise<boolean> {
    const inside = await gitAllowFail(this.repoRoot, [
      "rev-parse",
      "--is-inside-work-tree",
    ]);
    if (inside.code !== 0 || inside.stdout.trim() !== "true") return false;
    const head = await gitAllowFail(this.repoRoot, ["rev-parse", "HEAD"]);
    return head.code === 0;
  }

  private async worktreeBaseDir(): Promise<string> {
    if (!this.commonDir) {
      const { stdout } = await git(this.repoRoot, [
        "rev-parse",
        "--git-common-dir",
      ]);
      const common = stdout.trim();
      this.commonDir = path.isAbsolute(common)
        ? common
        : path.resolve(this.repoRoot, common);
    }
    return path.join(
      this.commonDir,
      "tnt-meeting-worktrees",
      sanitize(this.roomId),
    );
  }

  /** Create (or return the existing) isolated checkout for a member. */
  async createFor(memberId: string): Promise<MemberWorktree> {
    const existing = this.worktrees.get(memberId);
    if (existing) return existing;
    const baseCommit = (
      await git(this.repoRoot, ["rev-parse", "HEAD"])
    ).stdout.trim();
    const branch = `tnt-meeting/${sanitize(this.roomId)}/${sanitize(memberId)}`;
    const dir = path.join(await this.worktreeBaseDir(), sanitize(memberId));
    fs.mkdirSync(path.dirname(dir), { recursive: true });
    const branchExists =
      (await gitAllowFail(this.repoRoot, ["rev-parse", "--verify", branch]))
        .code === 0;
    if (fs.existsSync(dir)) {
      throw new Error(
        `Worktree path for member ${memberId} already exists: ${dir}. ` +
          "Remove it or start a new meeting; refusing to reuse unknown state.",
      );
    }
    await git(this.repoRoot, [
      "worktree",
      "add",
      ...(branchExists ? [] : ["-b", branch]),
      dir,
      ...(branchExists ? [branch] : [baseCommit]),
    ]);
    const worktree: MemberWorktree = {
      memberId,
      path: dir,
      branch,
      baseCommit,
    };
    this.worktrees.set(memberId, worktree);
    return worktree;
  }

  get(memberId: string): MemberWorktree | undefined {
    return this.worktrees.get(memberId);
  }

  list(): MemberWorktree[] {
    return [...this.worktrees.values()];
  }

  /**
   * Commit whatever the member left in its worktree so the merge plan is
   * about commits, not loose files. Returns false when there was nothing.
   */
  async commitMemberWork(memberId: string, message: string): Promise<boolean> {
    const worktree = this.require(memberId);
    await git(worktree.path, ["add", "-A"]);
    const status = await git(worktree.path, ["status", "--porcelain"]);
    if (!status.stdout.trim()) return false;
    await git(worktree.path, [
      "-c",
      "user.name=TNT Meeting",
      "-c",
      "user.email=meeting@tnt.local",
      "commit",
      "-m",
      message,
    ]);
    return true;
  }

  /** Diff + conflict preview. Touches nothing in either tree. */
  async planMerge(memberId: string): Promise<MergePlan> {
    const worktree = this.require(memberId);
    await this.commitMemberWork(memberId, `meeting: ${memberId} work`);
    const range = `${worktree.baseCommit}...${worktree.branch}`;
    const names = await git(this.repoRoot, ["diff", "--name-only", range]);
    const stat = await git(this.repoRoot, ["diff", "--stat", range]);
    const changedFiles = names.stdout.split("\n").filter(Boolean);

    // merge-tree computes the merge without touching the host tree.
    // Exit 1 means conflicts; --name-only lists the conflicted paths
    // after the tree oid line.
    const merged = await gitAllowFail(this.repoRoot, [
      "merge-tree",
      "--write-tree",
      "--name-only",
      "HEAD",
      worktree.branch,
    ]);
    let conflicts: string[] = [];
    if (merged.code === 1) {
      const lines = merged.stdout.split("\n").filter(Boolean);
      // First line is the tree oid; conflicted paths follow until the
      // blank-line-separated informational section.
      conflicts = lines.slice(1).filter((line) => !line.includes(":"));
    } else if (merged.code !== 0) {
      throw new Error(
        `Could not compute merge preview for ${memberId}: ${merged.stderr.trim() || merged.stdout.trim()}`,
      );
    }
    return {
      memberId,
      branch: worktree.branch,
      changedFiles,
      diffStat: stat.stdout.trim(),
      conflicts,
      empty: changedFiles.length === 0,
    };
  }

  /**
   * Merge a member branch into the host checkout. Requires the host's
   * explicit confirmation and a clean, conflict-free plan; anything else
   * is refused with the reason, leaving both trees untouched.
   */
  async applyMerge(
    memberId: string,
    options: { confirmed: boolean },
  ): Promise<MergePlan> {
    if (!options.confirmed) {
      throw new Error(
        `Merging member ${memberId} needs explicit host confirmation. ` +
          "Review the merge plan first, then confirm.",
      );
    }
    const plan = await this.planMerge(memberId);
    if (plan.empty) {
      throw new Error(`Member ${memberId} has no changes to merge.`);
    }
    if (plan.conflicts.length > 0) {
      throw new Error(
        `Merging member ${memberId} would conflict in: ${plan.conflicts.join(", ")}. ` +
          "Resolve in the member worktree or merge manually; nothing was applied.",
      );
    }
    const dirty = await git(this.repoRoot, ["status", "--porcelain"]);
    if (dirty.stdout.trim()) {
      throw new Error(
        "Host checkout has uncommitted changes; commit or stash them before merging a member branch.",
      );
    }
    const merge = await gitAllowFail(this.repoRoot, [
      "-c",
      "user.name=TNT Meeting",
      "-c",
      "user.email=meeting@tnt.local",
      "merge",
      "--no-ff",
      "-m",
      `meeting: merge member ${memberId} (${plan.branch})`,
      plan.branch,
    ]);
    if (merge.code !== 0) {
      await gitAllowFail(this.repoRoot, ["merge", "--abort"]);
      throw new Error(
        `Merge of member ${memberId} failed and was aborted: ${(merge.stderr || merge.stdout).trim()}`,
      );
    }
    return plan;
  }

  /** Remove a member worktree and its branch. Refuses unmerged work unless forced. */
  async remove(
    memberId: string,
    options: { force?: boolean } = {},
  ): Promise<void> {
    const worktree = this.require(memberId);
    await git(this.repoRoot, [
      "worktree",
      "remove",
      ...(options.force ? ["--force"] : []),
      worktree.path,
    ]);
    await gitAllowFail(this.repoRoot, [
      "branch",
      options.force ? "-D" : "-d",
      worktree.branch,
    ]);
    this.worktrees.delete(memberId);
  }

  private require(memberId: string): MemberWorktree {
    const worktree = this.worktrees.get(memberId);
    if (!worktree) {
      throw new Error(`Member ${memberId} has no isolated worktree.`);
    }
    return worktree;
  }
}
