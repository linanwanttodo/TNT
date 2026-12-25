import { describe, expect, it } from "vitest";

import {
  clampVisualPoint,
  movedBeyondClickThreshold,
  selectedVisualText,
  selectionOnVisualLine,
  visualColFromX,
  wordRangeInLine,
} from "./composerSelection.js";

describe("composer selection helpers", () => {
  it("maps a pointer column onto a code point, wide cells included", () => {
    expect(visualColFromX("hello", 0)).toBe(0);
    expect(visualColFromX("hello", 3)).toBe(3);
    expect(visualColFromX("hello", 99)).toBe(5);
    expect(visualColFromX("你好a", 0)).toBe(0);
    expect(visualColFromX("你好a", 2)).toBe(1);
    expect(visualColFromX("你好a", 4)).toBe(2);
  });

  it("clamps points to the existing visual lines", () => {
    const lines = ["abc", "de"];
    expect(clampVisualPoint({ row: -2, col: -1 }, lines)).toEqual({
      row: 0,
      col: 0,
    });
    expect(clampVisualPoint({ row: 9, col: 99 }, lines)).toEqual({
      row: 1,
      col: 2,
    });
  });

  it("highlights the selected part of each line", () => {
    const range = {
      anchor: { row: 0, col: 1 },
      focus: { row: 1, col: 2 },
    };
    expect(selectionOnVisualLine(range, 0, "abcd")).toEqual({
      start: 1,
      end: 4,
    });
    expect(selectionOnVisualLine(range, 1, "efgh")).toEqual({
      start: 0,
      end: 2,
    });
    expect(selectionOnVisualLine(range, 2, "ijkl")).toBeNull();
  });

  it("copies wrapped rows without inventing newlines", () => {
    const lines = ["abcdef", "gh", "ij"];
    const map: Array<[number, number]> = [
      [0, 0],
      [0, 6],
      [1, 0],
    ];
    const range = {
      anchor: { row: 0, col: 3 },
      focus: { row: 2, col: 2 },
    };
    expect(selectedVisualText(range, lines, map)).toBe("defgh\nij");
  });

  it("selects a word on double click, punctuation as its own run", () => {
    expect(wordRangeInLine("hello world", 7)).toEqual({ start: 6, end: 11 });
    expect(wordRangeInLine("foo_bar + baz", 2)).toEqual({ start: 0, end: 7 });
    expect(wordRangeInLine("foo_bar + baz", 10)).toEqual({
      start: 10,
      end: 13,
    });
    expect(wordRangeInLine("foo_bar + baz", 8)).toEqual({ start: 8, end: 9 });
  });

  it("treats travel off the press cell as a drag, not a click", () => {
    expect(
      movedBeyondClickThreshold({ row: 1, col: 2 }, { row: 1, col: 2 }),
    ).toBe(false);
    expect(
      movedBeyondClickThreshold({ row: 1, col: 2 }, { row: 1, col: 3 }),
    ).toBe(true);
    expect(
      movedBeyondClickThreshold({ row: 1, col: 2 }, { row: 2, col: 2 }),
    ).toBe(true);
  });
});

describe("selectedVisualText boundary rows", () => {
  it("does not copy the whole line when a selection starts at its end", () => {
    const range = {
      anchor: { row: 0, col: 3 },
      focus: { row: 1, col: 2 },
    };
    const text = selectedVisualText(
      range,
      ["abc", "defg"],
      [
        [0, 0],
        [0, 1],
      ],
    );
    expect(text).toBe("de");
  });
});
