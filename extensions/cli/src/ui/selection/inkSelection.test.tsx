import { AppContext, Box, Text, type DOMElement } from "ink";
import { render } from "ink-testing-library";
import React from "react";
import { describe, expect, it } from "vitest";

import { normalizeCopiedText } from "./copyText.js";
import {
  type TranscriptGeometry,
  applyCellRange,
  cellAtScreen,
  clampedCell,
  clearInkSelection,
  hasInkSelection,
  isInsideViewport,
  selectedText,
} from "./inkSelection.js";

const ROWS = 12;
const VIEWPORT = 4;

type InkSelection = Parameters<typeof applyCellRange>[0];

interface HarnessProps {
  scrollTop: number;
  onGeometry: (geometry: TranscriptGeometry) => void;
  onSelection: (selection: InkSelection) => void;
}

/**
 * A transcript shaped like the real one: a clipped viewport over a column of
 * rows that is translated by the scroll offset.
 */
function Harness({ scrollTop, onGeometry, onSelection }: HarnessProps) {
  const app = React.useContext(AppContext);
  const viewportRef = React.useRef<DOMElement>(null);
  const contentRef = React.useRef<DOMElement>(null);

  React.useLayoutEffect(() => {
    const viewport = viewportRef.current;
    const content = contentRef.current;
    if (!viewport || !content) return;
    onGeometry({ content, viewport });
  });

  React.useEffect(() => {
    if (app.selection) onSelection(app.selection);
  }, [app.selection, onSelection]);

  return (
    <Box flexDirection="column" height={VIEWPORT} width={30}>
      <Box
        ref={viewportRef}
        flexDirection="column"
        height={VIEWPORT}
        overflowY="hidden"
      >
        <Box
          ref={contentRef}
          flexDirection="column"
          flexShrink={0}
          marginTop={-scrollTop}
        >
          {Array.from({ length: ROWS }, (_, index) => (
            <Box key={index} flexShrink={0} paddingX={1}>
              <Text>{`row ${index} alpha beta`}</Text>
            </Box>
          ))}
        </Box>
      </Box>
    </Box>
  );
}

async function mount(scrollTop: number) {
  let geometry: TranscriptGeometry | undefined;
  let selection: InkSelection | undefined;
  const instance = render(
    <Harness
      scrollTop={scrollTop}
      onGeometry={(next) => {
        geometry = next;
      }}
      onSelection={(next) => {
        selection = next;
      }}
    />,
  );
  await new Promise((resolve) => setTimeout(resolve, 40));
  if (!geometry) throw new Error("the transcript published no geometry");
  if (!selection) throw new Error("the app published no selection");
  return { instance, geometry: geometry as TranscriptGeometry, selection };
}

describe("transcript hit testing", () => {
  it("maps a screen row through the scroll offset to a content row", async () => {
    const { instance, geometry } = await mount(3);
    try {
      expect(cellAtScreen(geometry, 0, 0)).toEqual({ row: 3, col: 0 });
      expect(cellAtScreen(geometry, 3, 5)).toEqual({ row: 6, col: 5 });
      // Outside the viewport, or in the column beside the frame.
      expect(cellAtScreen(geometry, 4, 0)).toBeUndefined();
      expect(cellAtScreen(geometry, -1, 0)).toBeUndefined();
      expect(cellAtScreen(geometry, 0, 99)).toBeUndefined();
    } finally {
      instance.unmount();
    }
  });

  it("keeps a dragged end on the first or last visible row", async () => {
    const { instance, geometry } = await mount(3);
    try {
      // At scrollTop 3 the window's first row is conversation row 3 and its
      // last is row 6.
      expect(clampedCell(geometry, -4, 2)).toEqual({ row: 3, col: 2 });
      expect(clampedCell(geometry, 40, 2)).toEqual({ row: 6, col: 2 });
      expect(isInsideViewport(geometry, 1)).toBe(true);
      expect(isInsideViewport(geometry, 9)).toBe(false);
    } finally {
      instance.unmount();
    }
  });

  it("selects text on rows that are clipped out of the viewport", async () => {
    const { instance, geometry, selection } = await mount(3);
    try {
      const applied = applyCellRange(
        selection,
        geometry,
        { row: 1, col: 2 },
        { row: 8, col: 6 },
      );
      expect(applied).toBe(true);
      expect(hasInkSelection(selection)).toBe(true);

      // Rows 1 and 2 are scrolled out of the four-row window and still copy,
      // one row per line, without the gutter each row is drawn with.
      const text = normalizeCopiedText(selectedText(selection));
      expect(text.split("\n")).toEqual([
        "ow 1 alpha beta",
        "row 2 alpha beta",
        "row 3 alpha beta",
        "row 4 alpha beta",
        "row 5 alpha beta",
        "row 6 alpha beta",
        "row 7 alpha beta",
        "row 8",
      ]);
    } finally {
      instance.unmount();
    }
  });

  it("selects the same text whichever way the drag went", async () => {
    const { instance, geometry, selection } = await mount(0);
    try {
      applyCellRange(
        selection,
        geometry,
        { row: 0, col: 3 },
        { row: 2, col: 6 },
      );
      const forwards = selectedText(selection);
      applyCellRange(
        selection,
        geometry,
        { row: 2, col: 6 },
        { row: 0, col: 3 },
      );
      expect(selectedText(selection)).toBe(forwards);
    } finally {
      instance.unmount();
    }
  });

  it("clears the highlight", async () => {
    const { instance, geometry, selection } = await mount(0);
    try {
      applyCellRange(
        selection,
        geometry,
        { row: 0, col: 0 },
        { row: 1, col: 4 },
      );
      expect(hasInkSelection(selection)).toBe(true);
      clearInkSelection(selection);
      expect(hasInkSelection(selection)).toBe(false);
      expect(selectedText(selection)).toBe("");
    } finally {
      instance.unmount();
    }
  });

  it("does nothing without a transcript to hit", async () => {
    const { instance, selection } = await mount(0);
    try {
      const empty: TranscriptGeometry = { content: null, viewport: null };
      expect(cellAtScreen(empty, 0, 0)).toBeUndefined();
      expect(clampedCell(empty, 0, 0)).toBeUndefined();
      expect(
        applyCellRange(
          selection,
          empty,
          { row: 0, col: 0 },
          { row: 1, col: 1 },
        ),
      ).toBe(false);
    } finally {
      instance.unmount();
    }
  });
});
