/**
 * Turning a highlighted range into the text a reader expects on the
 * clipboard.
 *
 * Ink flattens a subtree into one string for the selection: a row boundary is
 * a newline, but the layout gaps that align a row (the transcript's gutter, the
 * box padding in front of each message) come out as leading spaces. Copying
 * those verbatim would put a column of indentation in front of every line, so
 * the common indent of the rows after the first is removed: the gutter is
 * layout, while any indent a block adds itself survives as a difference.
 */

const TRAILING_SPACE = /[ \t]+$/;

function leadingSpaces(line: string): number {
  let count = 0;
  while (count < line.length && line[count] === " ") count++;
  return count;
}

/**
 * Trim what the layout added and nothing else: trailing blanks per line,
 * blank rows at the edges, and the shared gutter.
 *
 * The first line is left out of the indent measurement because a selection
 * often starts mid-line, where the gutter was never part of what was read.
 */
export function normalizeCopiedText(text: string): string {
  const lines = text
    .split("\n")
    .map((line) => line.replace(TRAILING_SPACE, ""));

  while (lines.length > 0 && lines[0] === "") lines.shift();
  while (lines.length > 0 && lines[lines.length - 1] === "") lines.pop();
  if (lines.length === 0) return "";

  let gutter = Number.POSITIVE_INFINITY;
  for (const line of lines.slice(1)) {
    if (line === "") continue;
    gutter = Math.min(gutter, leadingSpaces(line));
  }
  if (!Number.isFinite(gutter) || gutter === 0) return lines.join("\n");

  return lines
    .map((line) => {
      const strip = Math.min(gutter, leadingSpaces(line));
      return line.slice(strip);
    })
    .join("\n");
}

/** Rows of text, for the confirmation line ("copied 12 lines"). */
export function countCopiedLines(text: string): number {
  if (text === "") return 0;
  return text.split("\n").length;
}
