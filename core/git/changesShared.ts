/**
 * Pure git-status types and parsing shared by the host (core) and the
 * Agent window GUI. No node imports: this module is bundled into the
 * webview.
 */

export interface GitFileChange {
  /** Repo-relative path (the new path for renames). */
  path: string;
  origPath?: string;
  /** Porcelain XY codes: index (staged) and worktree. "?" = untracked. */
  indexStatus: string;
  worktreeStatus: string;
  stagedAdditions: number;
  stagedDeletions: number;
  unstagedAdditions: number;
  unstagedDeletions: number;
  /** True when git reports binary (numstat "-"). */
  binary: boolean;
}

export interface GitChangesResult {
  /** Absolute repo root, or null when the workspace is not a git repo. */
  root: string | null;
  branch: string | null;
  branches: string[];
  files: GitFileChange[];
  error?: string;
}


/** Parse `git status --porcelain=v1 -z --untracked-files=all`. */
export function parsePorcelainStatus(
  output: string,
): { path: string; origPath?: string; indexStatus: string; worktreeStatus: string }[] {
  const entries: ReturnType<typeof parsePorcelainStatus> = [];
  const records = output.split("\0").filter((r) => r.length > 0);
  for (let i = 0; i < records.length; i++) {
    const record = records[i];
    if (record.length < 4) {
      continue;
    }
    const indexStatus = record[0];
    const worktreeStatus = record[1];
    const filePath = record.slice(3);
    if (indexStatus === "R" || indexStatus === "C") {
      // With -z, rename/copy records are "XY new\0orig\0".
      const origPath = records[i + 1];
      i++;
      entries.push({ path: filePath, origPath, indexStatus, worktreeStatus });
    } else {
      entries.push({ path: filePath, indexStatus, worktreeStatus });
    }
  }
  return entries;
}

/** Parse `git diff --numstat -z` into path -> [additions, deletions, binary]. */
export function parseNumstat(
  output: string,
): Map<string, { additions: number; deletions: number; binary: boolean }> {
  const map = new Map<
    string,
    { additions: number; deletions: number; binary: boolean }
  >();
  const records = output.split("\0").filter((r) => r.length > 0);
  for (let i = 0; i < records.length; i++) {
    const record = records[i];
    const match = record.match(/^(\d+|-)\t(\d+|-)\t(.*)$/s);
    if (!match) {
      continue;
    }
    const [, added, deleted, rest] = match;
    let filePath = rest;
    if (rest === "") {
      // Rename with -z: "add\tdel\t\0orig\0new\0"
      filePath = records[i + 2] ?? "";
      i += 2;
    }
    if (!filePath) {
      continue;
    }
    map.set(filePath, {
      additions: added === "-" ? 0 : parseInt(added, 10),
      deletions: deleted === "-" ? 0 : parseInt(deleted, 10),
      binary: added === "-" || deleted === "-",
    });
  }
  return map;
}

export type GitScope = "uncommitted" | "staged" | "unstaged";

/** Pure scope filter used by the Changes panel (unit-tested). */
export function filterByScope(
  files: GitFileChange[],
  scope: GitScope,
): GitFileChange[] {
  if (scope === "uncommitted") {
    return files;
  }
  if (scope === "staged") {
    return files.filter(
      (f) => f.indexStatus !== " " && f.indexStatus !== "?",
    );
  }
  return files.filter(
    (f) => f.worktreeStatus !== " " || f.indexStatus === "?",
  );
}

export function summarizeChanges(files: GitFileChange[]): {
  fileCount: number;
  additions: number;
  deletions: number;
} {
  return {
    fileCount: files.length,
    additions: files.reduce(
      (sum, f) => sum + f.stagedAdditions + f.unstagedAdditions,
      0,
    ),
    deletions: files.reduce(
      (sum, f) => sum + f.stagedDeletions + f.unstagedDeletions,
      0,
    ),
  };
}

