import type { Finding } from "./findings.js";

/**
 * Which lines of a pull request diff a review comment may attach to.
 *
 * GitHub accepts an inline review comment only on a line that sits inside a
 * hunk of the diff, and rejects the whole request otherwise. The reviewer
 * reports the line it saw in the file, which is the new side for anything it
 * read in the checkout, so the new-side lines are tried first and the old-side
 * lines cover a finding quoted from a deleted line.
 */
export interface DiffLineIndex {
  files: Map<string, { left: Set<number>; right: Set<number> }>;
}

export interface InlineLocation {
  path: string;
  line: number;
  side: "RIGHT" | "LEFT";
}

const HUNK = /^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@/;

export function indexDiffLines(diff: string): DiffLineIndex {
  const files = new Map<string, { left: Set<number>; right: Set<number> }>();
  let current: { left: Set<number>; right: Set<number> } | undefined;
  let left = 0;
  let right = 0;
  let inHunk = false;

  for (const line of diff.split("\n")) {
    if (line.startsWith("diff --git ")) {
      current = undefined;
      inHunk = false;
      continue;
    }
    if (!inHunk && line.startsWith("+++ ")) {
      const path = line.slice("+++ ".length).trim();
      current = undefined;
      if (path !== "/dev/null") {
        const plain = path.startsWith("b/") ? path.slice(2) : path;
        current = { left: new Set<number>(), right: new Set<number>() };
        files.set(plain, current);
      }
      continue;
    }
    if (line.startsWith("@@ ")) {
      const match = HUNK.exec(line);
      if (!match) continue;
      left = Number(match[1]);
      right = Number(match[3]);
      inHunk = true;
      continue;
    }
    if (!inHunk || !current) continue;

    if (line.startsWith("+")) {
      current.right.add(right);
      right++;
    } else if (line.startsWith("-")) {
      current.left.add(left);
      left++;
    } else if (line.startsWith(" ")) {
      current.right.add(right);
      current.left.add(left);
      left++;
      right++;
    }
  }

  return { files };
}

function plainPath(path: string): string {
  return path.startsWith("./") ? path.slice(2) : path;
}

export function locateFinding(
  index: DiffLineIndex,
  finding: Finding,
): InlineLocation | undefined {
  if (!finding.line) return undefined;
  const path = plainPath(finding.file);
  const lines = index.files.get(path);
  if (!lines) return undefined;
  if (lines.right.has(finding.line)) {
    return { path, line: finding.line, side: "RIGHT" };
  }
  if (lines.left.has(finding.line)) {
    return { path, line: finding.line, side: "LEFT" };
  }
  return undefined;
}
