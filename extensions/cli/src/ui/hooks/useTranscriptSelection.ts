import { t } from "core/i18n/index.js";
import { AppContext } from "ink";
import { useCallback, useContext, useEffect, useRef, useState } from "react";

import { copyText } from "../../utils/clipboardText.js";
import {
  type Cell,
  type CellBounds,
  type CellMove,
  isCollapsed,
  moveCell,
  movedBeyondClickThreshold,
  spanRows,
} from "../selection/cells.js";
import {
  countCopiedLines,
  normalizeCopiedText,
} from "../selection/copyText.js";
import {
  type TranscriptGeometry,
  applyCellRange,
  clampedCell,
  clearInkSelection,
  hasInkSelection,
  selectedText,
  viewportWindow,
} from "../selection/inkSelection.js";
import type { MouseEvent } from "../utils/mouse.js";

import type { Key } from "./useKeypress.js";

export interface TranscriptSelectionOptions {
  isActive: boolean;
  /** Live layout of the transcript, published by the component that owns it. */
  geometry: () => TranscriptGeometry | null;
  /** Rows of conversation content, the vertical bound of a range. */
  contentHeight: number;
  /** Re-measures the highlight after the view moved under a dragged pointer. */
  scrollTop: number;
  scrollBy: (rows: number) => void;
  /** A press that never became a drag, so the click path still gets it. */
  onClick: (row: number, column: number) => void;
  onStatusMessage?: (message: string) => void;
}

export interface TranscriptSelection {
  /** Conversation rows the highlight covers, for the transcript's mount window. */
  rows: { start: number; end: number } | null;
  /** True while a range is highlighted. */
  hasSelection: boolean;
  /** A left press, drag or release; returns true when it was part of a drag. */
  handleMouse: (event: MouseEvent) => boolean;
  /** Selection keys; returns true when the key belonged to the selection. */
  handleKeypress: (key: Key) => boolean;
  clearSelection: () => void;
  copySelection: (options?: { keepSelection?: boolean }) => void;
  selectAll: () => void;
}

/** Rows scrolled per tick while a drag rests above or below the viewport. */
const AUTO_SCROLL_ROWS = 1;
const AUTO_SCROLL_INTERVAL_MS = 60;

function shiftMoveOf(key: Key): CellMove | undefined {
  if (!key.shift || key.ctrl || key.alt || key.cmd) return undefined;
  switch (key.name) {
    case "left":
      return "left";
    case "right":
      return "right";
    case "up":
      return "up";
    case "down":
      return "down";
    case "home":
      return "lineStart";
    case "end":
      return "lineEnd";
    default:
      return undefined;
  }
}

/**
 * Drag and keyboard selection over the transcript.
 *
 * A drag names two cells; the text between them is ink's own selection, which
 * ink paints and ink keeps anchored to the text (see `inkSelection`). That is
 * what makes the range survive a scroll: nothing here tracks screen rows, so a
 * selection built on one page and finished on the next still covers the rows in
 * between.
 *
 * The mouse reports presses, drags and releases. A press that is released
 * without moving is still a click on whatever the cell belongs to, so folding a
 * thought and expanding a tool panel keep working; only movement turns a press
 * into a selection.
 */
export function useTranscriptSelection({
  isActive,
  geometry,
  contentHeight,
  scrollTop,
  scrollBy,
  onClick,
  onStatusMessage,
}: TranscriptSelectionOptions): TranscriptSelection {
  const { selection } = useContext(AppContext);
  // The range lives in a ref as well as in state: a burst of drag reports from
  // one read of stdin must extend the range the previous report set, and a
  // render lands only after the whole burst.
  const [range, setRange] = useState<{ anchor: Cell; focus: Cell } | null>(
    null,
  );
  const rangeRef = useRef<{ anchor: Cell; focus: Cell } | null>(null);

  const pressRef = useRef<{ row: number; col: number } | null>(null);
  const pointerRef = useRef<{ row: number; col: number } | null>(null);
  const draggingRef = useRef(false);
  const edgeRef = useRef<-1 | 0 | 1>(0);
  const timerRef = useRef<ReturnType<typeof setInterval> | null>(null);

  const statusRef = useRef(onStatusMessage);
  statusRef.current = onStatusMessage;
  const clickRef = useRef(onClick);
  clickRef.current = onClick;
  const geometryRef = useRef(geometry);
  geometryRef.current = geometry;
  const scrollByRef = useRef(scrollBy);
  scrollByRef.current = scrollBy;
  const contentHeightRef = useRef(contentHeight);
  contentHeightRef.current = contentHeight;

  const stopAutoScroll = useCallback(() => {
    edgeRef.current = 0;
    if (timerRef.current) {
      clearInterval(timerRef.current);
      timerRef.current = null;
    }
  }, []);

  useEffect(() => stopAutoScroll, [stopAutoScroll]);

  const geometryNow = useCallback(() => geometryRef.current(), []);

  const bounds = useCallback((): CellBounds => {
    const live = geometryNow();
    const width = live ? (viewportWindow(live)?.width ?? 80) : 80;
    return {
      rows: Math.max(1, contentHeightRef.current),
      columns: Math.max(1, width),
    };
  }, [geometryNow]);

  const apply = useCallback(
    (anchor: Cell, focus: Cell) => {
      const live = geometryNow();
      if (!live || !selection) return;
      if (!applyCellRange(selection, live, anchor, focus)) return;
      rangeRef.current = { anchor, focus };
      setRange(rangeRef.current);
    },
    [geometryNow, selection],
  );

  const clearSelection = useCallback(() => {
    if (selection) clearInkSelection(selection);
    rangeRef.current = null;
    setRange(null);
  }, [selection]);

  const copySelection = useCallback(
    (options: { keepSelection?: boolean } = {}) => {
      if (!selection || !hasInkSelection(selection)) return;
      const text = normalizeCopiedText(selectedText(selection));
      if (text === "") {
        statusRef.current?.(t("selection.copyEmpty"));
        if (!options.keepSelection) clearSelection();
        return;
      }
      const lines = countCopiedLines(text);
      if (!options.keepSelection) clearSelection();
      void copyText(text)
        .then((outcome) => {
          if (outcome.channels.includes("file") && outcome.file) {
            statusRef.current?.(
              t("selection.copyFile", { path: outcome.file }),
            );
            return;
          }
          const copied =
            lines === 1
              ? t("selection.copiedLine", { count: lines })
              : t("selection.copiedLines", { count: lines });
          statusRef.current?.(copied);
        })
        .catch(() => {
          statusRef.current?.(t("selection.copyFailed"));
        });
    },
    [clearSelection, selection],
  );

  const finishDrag = useCallback(() => {
    draggingRef.current = false;
    stopAutoScroll();
    if (process.env.TNT_COPY_ON_SELECT !== "0") {
      copySelection({ keepSelection: true });
    }
  }, [copySelection, stopAutoScroll]);

  const updateFocus = useCallback(() => {
    const pointer = pointerRef.current;
    const current = rangeRef.current;
    if (!pointer || !current || !draggingRef.current) return;
    const live = geometryNow();
    if (!live) return;
    const focus = clampedCell(live, pointer.row, pointer.col);
    if (!focus) return;
    if (current.focus.row === focus.row && current.focus.col === focus.col) {
      return;
    }
    apply(current.anchor, focus);
  }, [apply, geometryNow]);

  const updateEdge = useCallback(() => {
    const pointer = pointerRef.current;
    const live = geometryNow();
    if (!pointer || !live) return;
    const view = viewportWindow(live);
    if (!view) return;
    const edge: -1 | 0 | 1 =
      pointer.row < view.top ? -1 : pointer.row >= view.bottom ? 1 : 0;
    if (edge === edgeRef.current) return;
    edgeRef.current = edge;
    if (edge === 0) {
      stopAutoScroll();
      return;
    }
    if (timerRef.current) return;
    timerRef.current = setInterval(() => {
      if (!draggingRef.current || edgeRef.current === 0) return;
      scrollByRef.current(edgeRef.current * AUTO_SCROLL_ROWS);
    }, AUTO_SCROLL_INTERVAL_MS);
  }, [geometryNow, stopAutoScroll]);

  // A scroll moves the content under a pointer that has not moved, so the
  // dragged end has to be re-read from the same screen cell once the new
  // layout is committed.
  useEffect(() => {
    if (draggingRef.current && edgeRef.current !== 0) updateFocus();
  }, [scrollTop, updateFocus]);

  const startDrag = useCallback(
    (press: { row: number; col: number }) => {
      const live = geometryNow();
      if (!live) return false;
      const anchor = clampedCell(live, press.row, press.col);
      if (!anchor) return false;
      draggingRef.current = true;
      apply(anchor, anchor);
      return true;
    },
    [apply, geometryNow],
  );

  const handleMouse = useCallback(
    (event: MouseEvent): boolean => {
      const position = { row: event.row - 1, col: event.col - 1 };

      if (event.name === "left-press") {
        // A press cancels the previous highlight: a click must leave no
        // selection behind, and a drag starts a fresh range.
        clearSelection();
        pressRef.current = position;
        pointerRef.current = position;
        return true;
      }

      if (event.name === "left-drag") {
        const press = pressRef.current;
        if (!press) return false;
        pointerRef.current = position;
        if (!draggingRef.current) {
          // Moving off the press cell is a drag: a terminal can report a
          // motion at the press cell for a stationary click.
          if (!movedBeyondClickThreshold(press, position)) {
            return true;
          }
          if (!startDrag(press)) return true;
        }
        updateEdge();
        updateFocus();
        return true;
      }

      if (event.name === "left-release") {
        const press = pressRef.current;
        pressRef.current = null;
        pointerRef.current = null;
        if (!press) return false;
        const dragged = draggingRef.current;
        if (dragged) {
          updateFocus();
          finishDrag();
          return true;
        }
        stopAutoScroll();
        // Click coordinates stay 1-based, as the click regions expect.
        clickRef.current(press.row + 1, press.col + 1);
        return true;
      }

      return false;
    },
    [
      clearSelection,
      finishDrag,
      startDrag,
      stopAutoScroll,
      updateEdge,
      updateFocus,
    ],
  );

  const extend = useCallback(
    (move: CellMove) => {
      const current = rangeRef.current;
      if (!current) return;
      apply(current.anchor, moveCell(current.focus, move, bounds()));
    },
    [apply, bounds],
  );

  const selectAll = useCallback(() => {
    const limits = bounds();
    apply(
      { row: 0, col: 0 },
      { row: limits.rows - 1, col: limits.columns - 1 },
    );
  }, [apply, bounds]);

  const handleKeypress = useCallback(
    (key: Key): boolean => {
      if (!selection) return false;
      const selected = hasInkSelection(selection);

      if (key.name === "escape" && selected) {
        clearSelection();
        return true;
      }
      // Typing belongs to the composer: the first character it receives drops
      // the highlight and takes the key itself, so Shift+arrows move the caret
      // again instead of growing a range the reader left behind.
      if (key.insertable) {
        if (selected) clearSelection();
        return false;
      }
      if (key.ctrl && key.shift && !key.alt && key.name === "c") {
        if (selected) copySelection();
        return selected;
      }
      if (key.ctrl && key.shift && !key.alt && key.name === "a") {
        selectAll();
        return true;
      }

      const move = shiftMoveOf(key);
      if (!move) return false;
      // Shift+arrows only reach the transcript once a range exists: with no
      // highlight they are the composer's caret and the viewport's scroll
      // keys, and a keystroke the reader did not ask to select anything with
      // must not start a selection.
      if (!selected) return false;
      extend(move);
      return true;
    },
    [clearSelection, copySelection, extend, selectAll, selection],
  );

  useEffect(() => {
    if (isActive) return;
    draggingRef.current = false;
    pressRef.current = null;
    pointerRef.current = null;
    stopAutoScroll();
  }, [isActive, stopAutoScroll]);

  // The range outlives a screenful: the transcript keeps the rows it covers
  // mounted so the text under the highlight is still there to copy.
  const rows =
    range && !isCollapsed(range.anchor, range.focus)
      ? spanRows(range.anchor, range.focus)
      : null;

  return {
    rows,
    hasSelection: !!(range && !isCollapsed(range.anchor, range.focus)),
    handleMouse,
    handleKeypress,
    clearSelection,
    copySelection,
    selectAll,
  };
}
