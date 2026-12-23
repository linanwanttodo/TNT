/**
 * Recognising a unified diff in text that arrived without saying it is one.
 *
 * A patch is stored as the tool's output, not as a typed field, so the export
 * can only colour it after the fact. The test is deliberately narrow: a hunk
 * header or a git diff header in the first lines, or a run of removed and added
 * lines, because a shell command that prints `-rf` is not a diff.
 */

const HUNK = /^@@ -\d+(?:,\d+)? \+\d+(?:,\d+)? @@/;
const GIT_HEADER = /^diff --git /;
const INDEX_LINE = /^index [0-9a-f]{7,}\.\.[0-9a-f]{7,}/;

/** True when the text carries the shape of a unified diff. */
export function looksLikeDiff(text: string): boolean {
  const lines = text.split(/\r?\n/).slice(0, 40);
  let markers = 0;
  for (const line of lines) {
    if (HUNK.test(line) || GIT_HEADER.test(line) || INDEX_LINE.test(line)) {
      return true;
    }
    if (line.startsWith("+++ ") || line.startsWith("--- ")) {
      markers += 1;
    }
  }
  return markers >= 2;
}

/**
 * The class one diff line gets, or an empty string for context.
 *
 * File headers are separated from content lines because a `+++` header is not
 * an addition and should not be counted or painted as one.
 */
export function diffLineClass(line: string): string {
  if (line.startsWith("+++ ") || line.startsWith("--- ")) {
    return "diff-meta";
  }
  if (line.startsWith("@@")) {
    return "diff-hunk";
  }
  if (line.startsWith("diff ") || line.startsWith("index ")) {
    return "diff-meta";
  }
  if (line.startsWith("+")) {
    return "diff-add";
  }
  if (line.startsWith("-")) {
    return "diff-del";
  }
  return "";
}
