/**
 * Selection coordinates for the transcript.
 *
 * A cell names a terminal cell inside the conversation *content*: `row` counts
 * rows from the top of the transcript, not from the top of the screen, so the
 * range a drag built stays on the text it was drawn over when the view
 * scrolls, and a drag that starts on one page and ends on another is one
 * continuous range instead of two screenfuls. `col` is a 0-based cell column,
 * with a wide character counting for the two cells it occupies.
 */

export interface Cell {
  readonly row: number;
  readonly col: number;
}

export interface CellBounds {
  /** Rows of content the range may reach. */
  readonly rows: number;
  /** Width of the transcript in cells. */
  readonly columns: number;
}

export type CellMove =
  "left" | "right" | "up" | "down" | "lineStart" | "lineEnd";

/** Reading order: top to bottom, then left to right. */
export function compareCells(a: Cell, b: Cell): number {
  if (a.row !== b.row) return a.row < b.row ? -1 : 1;
  if (a.col !== b.col) return a.col < b.col ? -1 : 1;
  return 0;
}

/** The same two cells, with the earlier one first. */
export function orderCells(a: Cell, b: Cell): { start: Cell; end: Cell } {
  return compareCells(a, b) <= 0 ? { start: a, end: b } : { start: b, end: a };
}

export function isCollapsed(a: Cell, b: Cell): boolean {
  return compareCells(a, b) === 0;
}

/**
 * A press only becomes a drag once the pointer leaves the press cell. The
 * same rule keeps a click a click in the composer and the transcript.
 */
export function movedBeyondClickThreshold(a: Cell, b: Cell): boolean {
  return a.row !== b.row || a.col !== b.col;
}

export function clampCell(cell: Cell, bounds: CellBounds): Cell {
  const maxRow = Math.max(0, bounds.rows - 1);
  const maxCol = Math.max(0, bounds.columns - 1);
  return {
    row: Math.min(maxRow, Math.max(0, Math.round(cell.row))),
    col: Math.min(maxCol, Math.max(0, Math.round(cell.col))),
  };
}

/**
 * One step of a keyboard extension. Vertical moves keep the column so a range
 * grows straight down the text, horizontal moves saturate at the edges of the
 * transcript instead of wrapping onto the next row: a wrapped row is not a
 * line break, and swapping rows under the pointer would select text the reader
 * never crossed.
 */
export function moveCell(cell: Cell, move: CellMove, bounds: CellBounds): Cell {
  const maxRow = Math.max(0, bounds.rows - 1);
  const maxCol = Math.max(0, bounds.columns - 1);
  const row = Math.min(maxRow, Math.max(0, cell.row));
  const col = Math.min(maxCol, Math.max(0, cell.col));

  switch (move) {
    case "up":
      return { row: Math.max(0, row - 1), col };
    case "down":
      return { row: Math.min(maxRow, row + 1), col };
    case "left":
      return { row, col: Math.max(0, col - 1) };
    case "right":
      return { row, col: Math.min(maxCol, col + 1) };
    case "lineStart":
      return { row, col: 0 };
    case "lineEnd":
      return { row, col: maxCol };
  }
}

/** The content rows a range covers, inclusive. */
export function spanRows(a: Cell, b: Cell): { start: number; end: number } {
  const { start, end } = orderCells(a, b);
  return { start: start.row, end: end.row };
}
