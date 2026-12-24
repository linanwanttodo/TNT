/**
 * @license
 * Copyright 2025 Google LLC
 * SPDX-License-Identifier: Apache-2.0
 */

/**
 * Render-only port of gemini-cli's TextInput: draws the buffer's visual
 * viewport and places the terminal cursor on the caret cell through the
 * forked ink's terminalCursor props, which is what keeps IME pre-edit visible
 * in JetBrains terminals. Key dispatch lives in UserInput.
 */

import chalk from "chalk";
import { t } from "core/i18n/index.js";
import { Box, type DOMElement, Text } from "ink";
import React, { useEffect, useRef, useState } from "react";

import { copyText, readClipboardText } from "../../utils/clipboardText.js";
import { setComposerSelectionChannel } from "../selection/composerChannel.js";
import {
  type ComposerSelectionRange,
  type VisualPoint,
  clampVisualPoint,
  isCollapsedSelection,
  movedBeyondClickThreshold,
  selectedVisualText,
  selectionOnVisualLine,
  visualColFromX,
  wordRangeInLine,
} from "../selection/composerSelection.js";
import { countCopiedLines } from "../selection/copyText.js";
import { currentSelectionColors } from "../selection/highlight.js";
import { useTheme } from "../theme/tokens.js";
import { absolutePosition } from "../utils/clickRegions.js";
import type { MouseEvent } from "../utils/mouse.js";
import { cpIndexToOffset, cpLen, cpSlice } from "../utils/textUtils.js";

import type { TextBuffer } from "./text-buffer.js";

export interface TextInputProps {
  buffer: TextBuffer;
  placeholder?: string;
  focus?: boolean;
  /** Vim NORMAL mode leaves the mouse to the transcript instead. */
  allowMouseSelection?: boolean;
  onStatusMessage?: (message: string) => void;
}

const DOUBLE_CLICK_MS = 400;

function pointFromLocal(
  buffer: TextBuffer,
  x: number,
  y: number,
): VisualPoint | null {
  const visualRow = buffer.visualScrollRow + y;
  const line = buffer.allVisualLines[visualRow];
  if (line === undefined) return null;
  const point = {
    row: visualRow,
    col: visualColFromX(line, x),
  };
  return clampVisualPoint(point, buffer.allVisualLines);
}

function LineSegments({
  line,
  isCursorLine,
  cursorCol,
  selection,
  selectionColors,
}: {
  line: string;
  isCursorLine: boolean;
  cursorCol: number;
  selection: { start: number; end: number } | null;
  selectionColors: { background: string; foreground: string };
}): React.JSX.Element {
  if (line.length === 0) {
    return isCursorLine ? <>{chalk.inverse(" ")}</> : <></>;
  }
  const length = cpLen(line);
  const boundaries = new Set<number>([0, length]);
  if (selection) {
    boundaries.add(Math.min(length, Math.max(0, selection.start)));
    boundaries.add(Math.min(length, Math.max(0, selection.end)));
  }
  if (isCursorLine) {
    boundaries.add(Math.min(length, cursorCol));
    boundaries.add(Math.min(length, cursorCol + 1));
  }
  const points = [...boundaries].sort((a, b) => a - b);
  const segments: React.JSX.Element[] = [];
  for (let index = 0; index < points.length - 1; index++) {
    const from = points[index]!;
    const to = points[index + 1]!;
    if (to <= from) continue;
    const text = cpSlice(line, from, to);
    const selected =
      selection !== null && from >= selection.start && to <= selection.end;
    const cursor = isCursorLine && from === cursorCol;
    if (selected) {
      segments.push(
        <Text
          key={from}
          backgroundColor={selectionColors.background}
          color={selectionColors.foreground}
        >
          {text}
        </Text>,
      );
    } else {
      segments.push(
        <Text key={from}>{cursor ? chalk.inverse(text) : text}</Text>,
      );
    }
  }
  if (isCursorLine && cursorCol >= length) {
    segments.push(
      <Text
        key="cursor-tail"
        backgroundColor={
          selection &&
          cursorCol <= selection.end &&
          cursorCol >= selection.start
            ? selectionColors.background
            : undefined
        }
        color={
          selection &&
          cursorCol <= selection.end &&
          cursorCol >= selection.start
            ? selectionColors.foreground
            : undefined
        }
      >
        {" "}
      </Text>,
    );
  }
  return <>{segments}</>;
}

export function TextInput({
  buffer,
  placeholder = "",
  focus = true,
  allowMouseSelection = true,
  onStatusMessage,
}: TextInputProps): React.JSX.Element {
  const theme = useTheme();
  const { text, visualCursor, viewportVisualLines, visualScrollRow } = buffer;
  const [cursorVisualRowAbsolute, cursorVisualColAbsolute] = visualCursor;
  const [selection, setSelection] = useState<ComposerSelectionRange | null>(
    null,
  );

  const containerRef = useRef<DOMElement>(null);
  const bufferRef = useRef(buffer);
  bufferRef.current = buffer;
  const focusRef = useRef(focus);
  focusRef.current = focus;
  const allowSelectionRef = useRef(allowMouseSelection);
  allowSelectionRef.current = allowMouseSelection;
  const statusRef = useRef(onStatusMessage);
  statusRef.current = onStatusMessage;
  const selectionRef = useRef<ComposerSelectionRange | null>(null);
  selectionRef.current = selection;
  const pressRef = useRef<VisualPoint | null>(null);
  const draggingRef = useRef(false);
  const lastClickRef = useRef<{ at: number; point: VisualPoint } | null>(null);
  const previousTextRef = useRef(text);

  const updateSelection = (next: ComposerSelectionRange | null): void => {
    selectionRef.current = next;
    setSelection(next);
  };

  useEffect(() => {
    if (previousTextRef.current === text) return;
    previousTextRef.current = text;
    if (selectionRef.current) updateSelection(null);
  }, [text]);

  useEffect(() => {
    if (!focus && selectionRef.current) updateSelection(null);
  }, [focus]);

  useEffect(() => {
    const moveCaret = (point: VisualPoint): void => {
      bufferRef.current.moveToVisualPosition(point.row, point.col);
    };

    const copySelection = (): void => {
      const live = bufferRef.current;
      const range = selectionRef.current;
      const selected = selectedVisualText(
        range,
        live.allVisualLines,
        live.visualToLogicalMap,
      );
      if (selected === "") {
        statusRef.current?.(t("selection.copyEmpty"));
        updateSelection(null);
        return;
      }
      const lines = countCopiedLines(selected);
      updateSelection(null);
      void copyText(selected)
        .then((outcome) => {
          if (outcome.channels.includes("file") && outcome.file) {
            statusRef.current?.(
              t("selection.copyFile", { path: outcome.file }),
            );
            return;
          }
          statusRef.current?.(
            lines === 1
              ? t("selection.copiedLine", { count: lines })
              : t("selection.copiedLines", { count: lines }),
          );
        })
        .catch(() => statusRef.current?.(t("selection.copyFailed")));
    };

    const pasteClipboard = (): void => {
      void readClipboardText()
        .then((clipboard) => {
          if (!clipboard) {
            statusRef.current?.(t("selection.pasteEmpty"));
            return;
          }
          const live = bufferRef.current;
          const range = selectionRef.current;
          if (range && !isCollapsedSelection(range)) {
            const anchor = live.getLogicalPositionFromVisual(
              range.anchor.row,
              range.anchor.col,
            );
            const focusPos = live.getLogicalPositionFromVisual(
              range.focus.row,
              range.focus.col,
            );
            updateSelection(null);
            if (anchor && focusPos) {
              const anchorFirst =
                anchor.row < focusPos.row ||
                (anchor.row === focusPos.row && anchor.col <= focusPos.col);
              const start = anchorFirst ? anchor : focusPos;
              const end = anchorFirst ? focusPos : anchor;
              live.replaceRange(
                start.row,
                start.col,
                end.row,
                end.col,
                clipboard,
              );
              return;
            }
          }
          const [row, col] = live.cursor;
          live.replaceRange(row, col, row, col, clipboard);
        })
        .catch(() => statusRef.current?.(t("selection.pasteFailed")));
    };

    const selectAll = (): void => {
      if (!allowSelectionRef.current) return;
      const live = bufferRef.current;
      const lines = live.allVisualLines;
      if (lines.length === 0) return;
      const lastRow = lines.length - 1;
      updateSelection({
        anchor: { row: 0, col: 0 },
        focus: { row: lastRow, col: cpLen(lines[lastRow] ?? "") },
      });
    };

    const localPoint = (event: MouseEvent): VisualPoint | null => {
      const node = containerRef.current;
      if (!node) return null;
      const { top, left } = absolutePosition(node);
      const y = event.row - 1 - top;
      const x = event.col - 1 - left;
      if (y < 0 || x < 0) return null;
      return pointFromLocal(bufferRef.current, x, y);
    };

    const register = () => {
      const inBox = (row: number, col: number): boolean => {
        const node = containerRef.current;
        if (!node?.yogaNode) return false;
        const { top, left } = absolutePosition(node);
        const height = node.yogaNode.getComputedHeight();
        const width = node.yogaNode.getComputedWidth();
        const y = row - 1;
        const x = col - 1;
        return y >= top && y < top + height && x >= left && x < left + width;
      };

      const handleMouse = (event: MouseEvent): boolean => {
        if (!focusRef.current) return false;
        const point = localPoint(event);
        if (!point) return false;

        if (event.name === "left-press") {
          if (selectionRef.current) updateSelection(null);
          pressRef.current = point;
          draggingRef.current = false;
          const previous = lastClickRef.current;
          const now = Date.now();
          const isDouble =
            previous !== null &&
            now - previous.at <= DOUBLE_CLICK_MS &&
            previous.point.row === point.row &&
            previous.point.col === point.col;
          lastClickRef.current = { at: now, point };
          if (isDouble && allowSelectionRef.current) {
            const live = bufferRef.current;
            const line = live.allVisualLines[point.row] ?? "";
            const word = wordRangeInLine(line, point.col);
            if (word.end > word.start) {
              updateSelection({
                anchor: { row: point.row, col: word.start },
                focus: { row: point.row, col: word.end },
              });
              return true;
            }
          }
          moveCaret(point);
          return true;
        }

        if (event.name === "left-drag") {
          const press = pressRef.current;
          if (!press) return false;
          if (!allowSelectionRef.current) return true;
          if (
            !draggingRef.current &&
            !movedBeyondClickThreshold(press, point)
          ) {
            return true;
          }
          draggingRef.current = true;
          updateSelection({ anchor: press, focus: point });
          return true;
        }

        if (event.name === "left-release") {
          if (!pressRef.current) return false;
          const dragged = draggingRef.current;
          pressRef.current = null;
          draggingRef.current = false;
          if (dragged) {
            if (process.env.TNT_COPY_ON_SELECT !== "0") copySelection();
            return true;
          }
          return true;
        }

        return false;
      };

      return {
        hitTest: inBox,
        handleMouse,
        hasSelection: () => {
          const range = selectionRef.current;
          return !!range && !isCollapsedSelection(range);
        },
        hasText: () => bufferRef.current.text.length > 0,
        copySelection,
        selectAll,
        pasteClipboard,
        clearSelection: () => updateSelection(null),
      };
    };

    return setComposerSelectionChannel(register());
  }, []);

  const showPlaceholder = text.length === 0 && placeholder;

  if (showPlaceholder) {
    return (
      <Box ref={containerRef}>
        {focus ? (
          <Text terminalCursorFocus={focus} terminalCursorPosition={0}>
            {chalk.inverse(" ")}
            <Text color={theme.text.secondary}>{` ${placeholder}`}</Text>
          </Text>
        ) : (
          <Text color={theme.text.secondary}>{placeholder}</Text>
        )}
      </Box>
    );
  }

  const selectionColors = currentSelectionColors();

  return (
    <Box ref={containerRef} flexDirection="column">
      {viewportVisualLines.map((lineText, idx) => {
        const currentVisualRow = visualScrollRow + idx;
        const isCursorLine =
          focus && currentVisualRow === cursorVisualRowAbsolute;
        const lineSelection = selectionOnVisualLine(
          selection,
          currentVisualRow,
          lineText,
        );

        return (
          <Box key={idx} height={1}>
            <Text
              terminalCursorFocus={isCursorLine}
              terminalCursorPosition={cpIndexToOffset(
                lineText,
                cursorVisualColAbsolute,
              )}
            >
              <LineSegments
                line={lineText}
                isCursorLine={isCursorLine}
                cursorCol={cursorVisualColAbsolute}
                selection={lineSelection}
                selectionColors={selectionColors}
              />
            </Text>
          </Box>
        );
      })}
    </Box>
  );
}
