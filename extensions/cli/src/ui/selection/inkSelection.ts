/**
 * The bridge between a mouse cell and ink's own text selection.
 *
 * Ink lays the transcript out into a cell grid and keeps the mapping from that
 * grid back to the text nodes it drew (`hitTest`). A cell therefore becomes a
 * text position, and a range of text positions becomes a selection that ink
 * paints as inverted cells. The selection lives in the text, not on the screen,
 * so it keeps its place when the view scrolls: the same rows are still the same
 * rows of the conversation.
 */

import {
  type DOMElement,
  type DOMNode,
  type Selection,
  Range,
  comparePoints,
  getBoundingBox,
  hitTest,
} from "ink";

import type { Cell } from "./cells.js";

export interface TranscriptGeometry {
  /** The column that holds the transcript's rows, in ink's layout. */
  content: DOMElement | null;
  /** The clipping window the rows are seen through. */
  viewport: DOMElement | null;
}

export interface TextPoint {
  node: DOMNode;
  offset: number;
}

function contentBox(geometry: TranscriptGeometry): DOMElement | undefined {
  return geometry.content ?? undefined;
}

interface Window {
  /** Screen row of the viewport's first row. */
  top: number;
  /** Screen row just past the viewport. */
  bottom: number;
  /** Screen column left of the content. */
  left: number;
  /** Cells of width the transcript occupies. */
  width: number;
}

export function viewportWindow(
  geometry: TranscriptGeometry,
): Window | undefined {
  const viewport = geometry.viewport ?? undefined;
  if (!viewport) return undefined;
  const box = getBoundingBox(viewport);
  return {
    top: box.y,
    bottom: box.y + box.height,
    left: box.x,
    width: box.width,
  };
}

/**
 * The cell under a terminal position, or undefined when the position is not
 * inside the transcript (the dock below it, or the gap beside a row). Both
 * arguments are 0-based screen coordinates.
 *
 * The content box is translated by the scroll offset, so its own layout box
 * already carries the mapping from a screen row to a conversation row: nothing
 * here reads the scroll position, which cannot go stale.
 */
export function cellAtScreen(
  geometry: TranscriptGeometry,
  screenRow: number,
  screenColumn: number,
): Cell | undefined {
  const content = contentBox(geometry);
  const view = viewportWindow(geometry);
  if (!content || !view) return undefined;
  if (screenRow < view.top || screenRow >= view.bottom) return undefined;
  const col = screenColumn - view.left;
  if (col < 0 || col >= view.width) return undefined;
  return { row: screenRow - getBoundingBox(content).y, col };
}

/**
 * The cell a drag that left the viewport still points at, pulled back onto the
 * first or last visible row. This is what keeps a drag growing while the view
 * scrolls under a pointer that has nowhere left to go on screen.
 */
export function clampedCell(
  geometry: TranscriptGeometry,
  screenRow: number,
  screenColumn: number,
): Cell | undefined {
  const content = contentBox(geometry);
  const view = viewportWindow(geometry);
  if (!content || !view || view.bottom <= view.top || view.width <= 0) {
    return undefined;
  }
  // Clamp on screen first: the row the pointer names is the first or last row
  // of the window, whatever the scroll offset maps that row to.
  const onScreen = Math.min(view.bottom - 1, Math.max(view.top, screenRow));
  const row = onScreen - getBoundingBox(content).y;
  const col = Math.min(view.width - 1, Math.max(0, screenColumn - view.left));
  return { row, col };
}

/** False when the pointer is above the first or below the last visible row. */
export function isInsideViewport(
  geometry: TranscriptGeometry,
  screenRow: number,
): boolean {
  const view = viewportWindow(geometry);
  if (!view) return false;
  return screenRow >= view.top && screenRow < view.bottom;
}

/** Where the text at `cell` is, or undefined when the cell has no text. */
export function textAtCell(
  geometry: TranscriptGeometry,
  cell: Cell,
): TextPoint | undefined {
  const content = contentBox(geometry);
  if (!content) return undefined;
  const hit = hitTest(content, cell.col, cell.row);
  return hit ? { node: hit.node, offset: hit.offset } : undefined;
}

/**
 * Hands the range to ink, ordered by document position so a drag backwards
 * selects the same text as the same drag forwards. Returns false when either
 * end has no text to land on, which leaves the current selection alone.
 */
export function applyCellRange(
  selection: Selection,
  geometry: TranscriptGeometry,
  a: Cell,
  b: Cell,
): boolean {
  const first = textAtCell(geometry, a);
  const second = textAtCell(geometry, b);
  if (!first || !second) return false;

  const range = new Range();
  if (
    comparePoints(first.node, first.offset, second.node, second.offset) <= 0
  ) {
    range.setStart(first.node, first.offset);
    range.setEnd(second.node, second.offset);
  } else {
    range.setStart(second.node, second.offset);
    range.setEnd(first.node, first.offset);
  }

  selection.removeAllRanges();
  selection.addRange(range);
  return true;
}

export function clearInkSelection(selection: Selection): void {
  selection.removeAllRanges();
}

export function hasInkSelection(selection: Selection): boolean {
  return !selection.isCollapsed && selection.toString() !== "";
}

export function selectedText(selection: Selection): string {
  return selection.toString();
}
