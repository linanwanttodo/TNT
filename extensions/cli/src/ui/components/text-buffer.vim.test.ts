import { describe, expect, it } from "vitest";

import {
  calculateTransformations,
  textBufferReducer,
  type TextBufferState,
} from "./text-buffer.js";

/** A reducer state with the layout fields the three vim actions never read. */
function stateOf(
  lines: string[],
  cursorRow = 0,
  cursorCol = 0,
): TextBufferState {
  return {
    lines,
    cursorRow,
    cursorCol,
    transformationsByLine: calculateTransformations(lines),
    preferredCol: null,
    undoStack: [],
    redoStack: [],
    clipboard: null,
    selectionAnchor: null,
    viewportWidth: 80,
    viewportHeight: 10,
    visualLayout: {
      visualLines: [...lines],
      logicalToVisualMap: lines.map((_, index) => [[index, 0]]),
      visualToLogicalMap: lines.map((_, index) => [index, 0]),
      transformedToLogicalMaps: lines.map((line) =>
        Array.from({ length: line.length }, (_, index) => index),
      ),
      visualToTransformedMap: lines.map(() => 0),
    },
    pastedContent: {},
    expandedPaste: null,
    yankRegister: null,
  };
}

describe("the vim line reducers", () => {
  describe("vim_join_lines", () => {
    it("joins onto the line under the caret with one space", () => {
      const next = textBufferReducer(stateOf(["foo", "  bar"], 0, 1), {
        type: "vim_join_lines",
        payload: { count: 1 },
      });
      expect(next.lines).toEqual(["foo bar"]);
      expect(next.cursorRow).toBe(0);
      expect(next.cursorCol).toBe(3);
    });

    it("adds no space when one side is empty", () => {
      expect(
        textBufferReducer(stateOf(["foo", ""]), {
          type: "vim_join_lines",
          payload: { count: 1 },
        }).lines,
      ).toEqual(["foo"]);
      expect(
        textBufferReducer(stateOf(["", "bar"]), {
          type: "vim_join_lines",
          payload: { count: 1 },
        }).lines,
      ).toEqual(["bar"]);
    });

    it("takes a count of following lines", () => {
      const next = textBufferReducer(stateOf(["a", "  b", "c", "d"]), {
        type: "vim_join_lines",
        payload: { count: 2 },
      });
      expect(next.lines).toEqual(["a b c", "d"]);
    });

    it("does nothing on the last line", () => {
      const state = stateOf(["only"], 0, 0);
      const next = textBufferReducer(state, {
        type: "vim_join_lines",
        payload: { count: 1 },
      });
      expect(next.lines).toEqual(["only"]);
      expect(next.undoStack).toHaveLength(0);
    });

    it("is one undo step", () => {
      const joined = textBufferReducer(stateOf(["foo", "bar"]), {
        type: "vim_join_lines",
        payload: { count: 1 },
      });
      expect(joined.lines).toEqual(["foo bar"]);
      const undone = textBufferReducer(joined, { type: "undo" });
      expect(undone.lines).toEqual(["foo", "bar"]);
    });
  });

  describe("vim_indent_lines / vim_dedent_lines", () => {
    it("shifts the line under the caret right by two spaces", () => {
      const next = textBufferReducer(stateOf(["foo", "bar"], 0, 2), {
        type: "vim_indent_lines",
        payload: { count: 1 },
      });
      expect(next.lines).toEqual(["  foo", "bar"]);
      expect(next.cursorCol).toBe(4);
    });

    it("shifts a count of lines and leaves blank lines blank", () => {
      const next = textBufferReducer(stateOf(["foo", "", "bar", "baz"]), {
        type: "vim_indent_lines",
        payload: { count: 3 },
      });
      expect(next.lines).toEqual(["  foo", "", "  bar", "baz"]);
    });

    it("removes up to two leading spaces per line", () => {
      const next = textBufferReducer(stateOf(["    foo", " bar"]), {
        type: "vim_dedent_lines",
        payload: { count: 2 },
      });
      expect(next.lines).toEqual(["  foo", "bar"]);
    });

    it("keeps the caret on the same character", () => {
      const next = textBufferReducer(stateOf(["    foo"], 0, 5), {
        type: "vim_dedent_lines",
        payload: { count: 1 },
      });
      expect(next.cursorCol).toBe(3);
    });

    it("leaves an unindented line as it is", () => {
      const next = textBufferReducer(stateOf(["foo"], 0, 1), {
        type: "vim_dedent_lines",
        payload: { count: 1 },
      });
      expect(next.lines).toEqual(["foo"]);
      expect(next.cursorCol).toBe(1);
    });
  });
});
