import {
  envOrScaledOutputChars,
  parseEnvNumber,
} from "../utils/truncateOutput.js";

// Output truncation defaults. 25k chars ≈ 6k tokens, and it is also the
// session's inline tool-result budget (see toolOutput.ts): a larger cap here
// would not reach the model anyway, because the stream layer replaces an
// oversized result with a head preview - losing the end of the section and
// the note that says how to continue. Aligning the two keeps the cut where
// this tool can name it and offer the next range.
export const DEFAULT_READ_FILE_MAX_CHARS = 25000;
export const DEFAULT_READ_FILE_MAX_LINES = 5000;

export function getReadFileMaxChars(contextWindow?: number): number {
  return envOrScaledOutputChars(
    process.env.TNT_READ_FILE_MAX_OUTPUT_CHARS,
    DEFAULT_READ_FILE_MAX_CHARS,
    contextWindow,
  );
}

export function getReadFileMaxLines(): number {
  return parseEnvNumber(
    process.env.TNT_READ_FILE_MAX_OUTPUT_LINES,
    DEFAULT_READ_FILE_MAX_LINES,
  );
}

/**
 * Every returned line carries its own number, because a citation the user cannot
 * check is not evidence: `path:line` asks the reader to open that line, and an
 * unnumbered dump makes that a guess.
 */
/**
 * Costs `digits(n) + 1` bytes per line: measured on a 2000-line file, +9.57%
 * (92,889 -> 101,782 bytes). The refusal below is still judged on the raw content
 * so no file that used to be readable becomes refused; instead the numbered text
 * is trimmed to the same character cap, which is what sends a saturated read
 * roughly that 9.6% shorter than it would otherwise be.
 */
export function numberLines(lines: string[], firstLine: number): string {
  return lines.map((line, i) => `${firstLine + i}\t${line}`).join("\n");
}

/**
 * The lines whose numbered rendering fits `maxChars` once the header named by
 * `headerFor` is counted too - the cap applied to what is actually sent, not to
 * what was on disk. Lines go from the tail, so the section a caller asked for is
 * answered from its beginning.
 *
 * The last line is never dropped: one numbered line longer than the cap is what
 * the raw-content refusal above is for, and an empty answer would read as an
 * empty file.
 */
export function fitNumberedLines(options: {
  lines: string[];
  firstLine: number;
  maxChars: number;
  headerFor: (lastShown: number) => string;
  suffixFor?: (lastShown: number) => string;
}): string[] {
  const { lines, firstLine, maxChars, headerFor, suffixFor } = options;
  const sizes = lines.map(
    (line, index) =>
      String(firstLine + index).length + 1 /* the tab */ + line.length,
  );

  let kept = lines.length;
  let bodyLength =
    sizes.reduce((total, size) => total + size, 0) + Math.max(0, kept - 1);

  while (
    kept > 1 &&
    headerFor(firstLine + kept - 1).length +
      1 /* the newline between header and body */ +
      bodyLength +
      (suffixFor ? suffixFor(firstLine + kept - 1).length : 0) >
      maxChars
  ) {
    bodyLength -= sizes[kept - 1] + 1;
    kept--;
  }

  return lines.slice(0, kept);
}

/**
 * What a cut section owes the model: how many lines were left out and the
 * exact call that continues. The header already states the bounds shown, but
 * bounds alone do not say the answer was cut by the size cap rather than by
 * the range that was asked for, nor where to resume.
 */
export function truncationNote(options: {
  lastShown: number;
  requestedEnd: number;
  lineCount: number;
  maxChars: number;
}): string {
  const { lastShown, requestedEnd, lineCount, maxChars } = options;
  if (lastShown >= requestedEnd) return "";
  const omitted = requestedEnd - lastShown;
  return (
    `\n\n[Truncated: ${omitted.toLocaleString()} line(s) omitted to stay ` +
    `within the ${maxChars.toLocaleString()}-character limit, showing lines ` +
    `up to ${lastShown} of ${lineCount}. Resume with ` +
    `start_line=${lastShown + 1}, end_line=${requestedEnd}.]`
  );
}
