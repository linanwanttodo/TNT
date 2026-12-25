import {
  cpLen,
  cpSlice,
  getCachedStringWidth,
  toCodePoints,
} from "../utils/textUtils.js";

import { movedBeyondClickThreshold as cellMoved } from "./cells.js";

/**
 * Selection over the composer buffer, expressed in the buffer's visual grid:
 * `row` is an absolute visual line and `col` a code-point index in that line.
 */
export interface VisualPoint {
  readonly row: number;
  readonly col: number;
}

export interface ComposerSelectionRange {
  readonly anchor: VisualPoint;
  readonly focus: VisualPoint;
}

export function compareVisualPoints(a: VisualPoint, b: VisualPoint): number {
  if (a.row !== b.row) return a.row < b.row ? -1 : 1;
  if (a.col !== b.col) return a.col < b.col ? -1 : 1;
  return 0;
}

export function orderVisualPoints(
  a: VisualPoint,
  b: VisualPoint,
): {
  start: VisualPoint;
  end: VisualPoint;
} {
  return compareVisualPoints(a, b) <= 0
    ? { start: a, end: b }
    : { start: b, end: a };
}

export function isCollapsedSelection(range: ComposerSelectionRange): boolean {
  return compareVisualPoints(range.anchor, range.focus) === 0;
}

/** Clamp a visual cell onto the text that actually exists. */
export function clampVisualPoint(
  point: VisualPoint,
  visualLines: readonly string[],
): VisualPoint {
  if (visualLines.length === 0) return { row: 0, col: 0 };
  const row = Math.min(visualLines.length - 1, Math.max(0, point.row));
  const line = visualLines[row] ?? "";
  const col = Math.min(cpLen(line), Math.max(0, point.col));
  return { row, col };
}

/** Convert a cell column inside a visual line into a code-point index. */
export function visualColFromX(line: string, x: number): number {
  if (x <= 0) return 0;
  const chars = toCodePoints(line);
  let cell = 0;
  for (let index = 0; index < chars.length; index++) {
    const width = Math.max(1, getCachedStringWidth(chars[index]!));
    if (x < cell + width) {
      return x >= cell + width / 2 && width > 1 ? index + 1 : index;
    }
    cell += width;
  }
  return chars.length;
}

/** The selected slice of one visual line, or null when the line is untouched. */
export function selectionOnVisualLine(
  range: ComposerSelectionRange | null,
  row: number,
  line: string,
): { start: number; end: number } | null {
  if (!range || isCollapsedSelection(range)) return null;
  const { start, end } = orderVisualPoints(range.anchor, range.focus);
  if (row < start.row || row > end.row) return null;
  const length = cpLen(line);
  const from = row === start.row ? Math.min(start.col, length) : 0;
  const to = row === end.row ? Math.min(end.col, length) : length;
  if (to <= from) return null;
  return { start: from, end: to };
}

/**
 * The text between two visual points. Wrapped rows belong to one line and join
 * without a newline; separate logical lines keep theirs.
 */
export function selectedVisualText(
  range: ComposerSelectionRange | null,
  visualLines: readonly string[],
  visualToLogicalMap: ReadonlyArray<readonly [number, number]>,
): string {
  if (!range || isCollapsedSelection(range)) return "";
  const { start, end } = orderVisualPoints(range.anchor, range.focus);
  let text = "";
  for (let row = start.row; row <= end.row; row++) {
    const line = visualLines[row] ?? "";
    const length = cpLen(line);
    // Rows strictly between the ends are taken whole; the boundary rows only
    // contribute from the anchor column to the line end (or the start to the
    // focus column), even when that span is empty.
    const from = row === start.row ? Math.min(start.col, length) : 0;
    const to = row === end.row ? Math.min(end.col, length) : length;
    if (row > start.row) {
      const sameLogical =
        visualToLogicalMap[row]?.[0] !== undefined &&
        visualToLogicalMap[row]?.[0] === visualToLogicalMap[row - 1]?.[0];
      if (!sameLogical) text += "\n";
    }
    if (to > from) text += cpSlice(line, from, to);
  }
  return text;
}

/** Word bounds for a double click: a run of word characters or of non-space. */
export function wordRangeInLine(
  line: string,
  col: number,
): { start: number; end: number } {
  const chars = toCodePoints(line);
  if (chars.length === 0) return { start: 0, end: 0 };
  const at = Math.min(chars.length - 1, Math.max(0, col));
  const kind = (ch: string): "space" | "word" | "punct" => {
    if (/\s/.test(ch)) return "space";
    if (/[\p{L}\p{N}_]/u.test(ch)) return "word";
    return "punct";
  };
  const target = kind(chars[at]!);
  let start = at;
  let end = at + 1;
  while (start > 0 && kind(chars[start - 1]!) === target) start--;
  while (end < chars.length && kind(chars[end]!) === target) end++;
  return { start, end };
}

/** Any pointer travel past the press cell enters a drag, not a click. */
export function movedBeyondClickThreshold(
  press: VisualPoint,
  pointer: VisualPoint,
): boolean {
  return cellMoved(press, pointer);
}
