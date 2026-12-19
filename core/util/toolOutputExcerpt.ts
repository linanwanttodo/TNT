/**
 * Deterministic excerpting for oversized tool output.
 *
 * A plain head/tail cut loses the one thing a long log usually matters for:
 * the error line in the middle. This keeps the head (what ran), the tail
 * (how it ended) and the key lines from the omitted middle (errors,
 * warnings, failures), and says exactly how much was omitted so the model
 * never mistakes an excerpt for the whole output.
 *
 * The result is a pure function of the input: excerpting the same output
 * twice yields byte-identical text, and excerpting an excerpt is a no-op.
 * That stability matters for prompt caching - a tool result that is
 * re-trimmed differently on every request invalidates the cached prefix
 * from that message onward.
 */

export const TOOL_OUTPUT_EXCERPT_MARKER_PATTERN =
  /\[\.\.\. omitted \d+ chars \/ \d+ lines from the middle of this tool result; showing head, key lines, and tail \.\.\.\]/;

const KEY_LINE_PATTERN =
  /\b(error|errors|failed|failure|fail|exception|traceback|panic|fatal|warn|warning|denied|refused|timeout|timed out|assert|assertion|not found|no such|cannot|unable|invalid|unexpected|segfault|killed|exit code [1-9]|✗|✘|×)\b/i;

const MAX_KEY_LINE_CHARS = 240;

export interface ToolOutputExcerpt {
  text: string;
  /** True when content was actually omitted. */
  excerpted: boolean;
  omittedChars: number;
  omittedLines: number;
  keyLinesKept: number;
}

function codePoints(value: string): string[] {
  return Array.from(value);
}

function takeChars(value: string, budget: number): string {
  if (budget <= 0) {
    return "";
  }
  const points = codePoints(value);
  return points.length <= budget ? value : points.slice(0, budget).join("");
}

function takeTailChars(value: string, budget: number): string {
  if (budget <= 0) {
    return "";
  }
  const points = codePoints(value);
  return points.length <= budget ? value : points.slice(-budget).join("");
}

const LEGACY_EXCERPT_MARKER = "[... middle of tool result omitted ...]";

/** True when the text is already one of our excerpts within budget. */
export function isToolOutputExcerpt(
  content: string,
  budgetChars: number,
): boolean {
  return (
    (TOOL_OUTPUT_EXCERPT_MARKER_PATTERN.test(content) ||
      content.includes(LEGACY_EXCERPT_MARKER)) &&
    codePoints(content).length <= budgetChars + 320
  );
}

/**
 * Excerpts `content` to roughly `budgetChars` characters. Content that
 * already fits, or that is already an excerpt, is returned unchanged.
 */
export function excerptToolOutput(
  content: string,
  budgetChars: number,
): ToolOutputExcerpt {
  const totalChars = codePoints(content).length;
  if (
    totalChars <= budgetChars ||
    isToolOutputExcerpt(content, budgetChars)
  ) {
    return {
      text: content,
      excerpted: false,
      omittedChars: 0,
      omittedLines: 0,
      keyLinesKept: 0,
    };
  }

  const headBudget = Math.floor(budgetChars * 0.45);
  const tailBudget = Math.floor(budgetChars * 0.25);
  const keyBudget = Math.max(
    0,
    budgetChars - headBudget - tailBudget,
  );

  const head = takeChars(content, headBudget);
  const tail = takeTailChars(content, tailBudget);
  const middleStart = codePoints(head).length;
  const middleEnd = totalChars - codePoints(tail).length;
  const middle = codePoints(content).slice(middleStart, middleEnd).join("");

  // Key lines keep their original line numbers so the reader can locate
  // them in the full output when it is spilled to a file.
  const headLineCount = head.split("\n").length - 1;
  const middleLines = middle.split("\n");
  const keyLines: string[] = [];
  let keyCharsUsed = 0;
  let lastKept = "";
  middleLines.forEach((line, index) => {
    if (keyCharsUsed >= keyBudget) {
      return;
    }
    const trimmed = line.trim();
    if (!trimmed || trimmed === lastKept || !KEY_LINE_PATTERN.test(line)) {
      return;
    }
    const rendered = `L${headLineCount + index + 1}: ${takeChars(trimmed, MAX_KEY_LINE_CHARS)}`;
    if (keyCharsUsed + rendered.length + 1 > keyBudget && keyLines.length) {
      return;
    }
    keyLines.push(rendered);
    keyCharsUsed += rendered.length + 1;
    lastKept = trimmed;
  });

  const omittedChars = codePoints(middle).length;
  const omittedLines = Math.max(0, middleLines.length - 1);
  const marker = `[... omitted ${omittedChars} chars / ${omittedLines} lines from the middle of this tool result; showing head, key lines, and tail ...]`;
  const parts = [head, marker];
  if (keyLines.length > 0) {
    parts.push(keyLines.join("\n"));
  }
  parts.push(tail);

  return {
    text: parts.join("\n"),
    excerpted: true,
    omittedChars,
    omittedLines,
    keyLinesKept: keyLines.length,
  };
}
