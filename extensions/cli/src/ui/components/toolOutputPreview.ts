import { t } from "core/i18n/index.js";
import { parseEnvNumber } from "core/util/truncateOutput.js";

/** A single expanded output never prints more than this many rows. */
export const DEFAULT_EXPANDED_OUTPUT_LINES = 30;

/** Collapsed failed calls keep this many tail lines so the reason is visible. */
export const COLLAPSED_ERROR_TAIL_LINES = 3;

/**
 * The expanded output ceiling. `TNT_TOOL_OUTPUT_MAX_LINES` lets a terminal
 * owner show more rows without bringing back the unbounded dump.
 */
export function expandedOutputLineLimit(): number {
  return parseEnvNumber(
    process.env.TNT_TOOL_OUTPUT_MAX_LINES,
    DEFAULT_EXPANDED_OUTPUT_LINES,
  );
}

export interface OutputPreview {
  lines: string[];
  hiddenAbove: number;
  hiddenBelow: number;
}

function countLines(text: string): number {
  let count = 1;
  for (
    let at = text.indexOf("\n");
    at !== -1;
    at = text.indexOf("\n", at + 1)
  ) {
    count++;
  }
  return count;
}

/**
 * The rows a tool result contributes to a frame. Collapsed, a successful call
 * prints no rows and a failed call keeps its tail; expanded, the call prints at
 * most `maxLines` rows from the top, so a huge streaming result never turns
 * into a full-screen relayout.
 */
export function planOutput(
  output: string,
  options: { expanded: boolean; keepTail: boolean; maxLines?: number },
): OutputPreview {
  const trimmed = output.replace(/\s+$/, "");
  if (!trimmed) {
    return { lines: [], hiddenAbove: 0, hiddenBelow: 0 };
  }

  const total = countLines(trimmed);

  if (options.expanded) {
    const limit = Math.max(1, options.maxLines ?? expandedOutputLineLimit());
    if (total <= limit) {
      return { lines: trimmed.split("\n"), hiddenAbove: 0, hiddenBelow: 0 };
    }
    let cutAt = -1;
    let seen = 1;
    for (
      let at = trimmed.indexOf("\n");
      at !== -1;
      at = trimmed.indexOf("\n", at + 1)
    ) {
      seen++;
      if (seen === limit + 1) {
        cutAt = at;
        break;
      }
    }
    return {
      lines: trimmed.slice(0, cutAt).split("\n"),
      hiddenAbove: 0,
      hiddenBelow: total - limit,
    };
  }

  if (options.keepTail) {
    if (total > COLLAPSED_ERROR_TAIL_LINES) {
      return {
        lines: trimmed.split("\n").slice(-COLLAPSED_ERROR_TAIL_LINES),
        hiddenAbove: total - COLLAPSED_ERROR_TAIL_LINES,
        hiddenBelow: 0,
      };
    }
    return { lines: trimmed.split("\n"), hiddenAbove: 0, hiddenBelow: 0 };
  }

  return { lines: [], hiddenAbove: total, hiddenBelow: 0 };
}

const SAVED_OUTPUT_MARKER =
  /\[Output truncated:[^\n]*? saved to (.+?) - Read or Search that file/;

/**
 * The path a spilled tool result already names, so the expanded ceiling can
 * point at the file that holds the rest instead of writing a second copy.
 * Only the truncation notice this app writes counts; a command that merely
 * prints "saved to ..." is its own output, not a file we created.
 */
export function savedToolOutputPath(output: string): string | undefined {
  const match = output.match(SAVED_OUTPUT_MARKER);
  const path = match?.[1]?.trim();
  return path || undefined;
}

/**
 * The line that replaces the rows past the ceiling: how many are hidden and
 * where the whole output can be read.
 */
export function omittedOutputHint(
  hiddenBelow: number,
  savedPath: string | null | undefined,
  terminal: boolean,
): string {
  const omitted = t("diff.moreLinesOmitted", {
    count: hiddenBelow,
    line: hiddenBelow === 1 ? t("diff.line") : t("diff.lines"),
  });
  if (savedPath) {
    return t("diff.moreLinesSaved", { omitted, path: savedPath });
  }
  if (!terminal) {
    return t("diff.moreLinesRunning", { omitted });
  }
  return t("diff.moreLinesTerminal", { omitted });
}
