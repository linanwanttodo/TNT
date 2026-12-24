import { describe, expect, it } from "vitest";

import {
  clampCell,
  compareCells,
  isCollapsed,
  moveCell,
  orderCells,
  spanRows,
} from "./cells.js";

const bounds = { rows: 10, columns: 20 };

describe("selection cells", () => {
  it("orders two cells the way the text reads", () => {
    expect(compareCells({ row: 1, col: 5 }, { row: 2, col: 0 })).toBe(-1);
    expect(compareCells({ row: 2, col: 0 }, { row: 1, col: 5 })).toBe(1);
    expect(compareCells({ row: 3, col: 4 }, { row: 3, col: 4 })).toBe(0);
    expect(orderCells({ row: 4, col: 2 }, { row: 1, col: 9 })).toEqual({
      start: { row: 1, col: 9 },
      end: { row: 4, col: 2 },
    });
  });

  it("tells a click apart from a range", () => {
    expect(isCollapsed({ row: 0, col: 0 }, { row: 0, col: 0 })).toBe(true);
    expect(isCollapsed({ row: 0, col: 0 }, { row: 0, col: 1 })).toBe(false);
    expect(isCollapsed({ row: 0, col: 9 }, { row: 1, col: 0 })).toBe(false);
  });

  it("clamps a cell into the transcript", () => {
    expect(clampCell({ row: -3, col: -1 }, bounds)).toEqual({ row: 0, col: 0 });
    expect(clampCell({ row: 99, col: 99 }, bounds)).toEqual({
      row: 9,
      col: 19,
    });
    expect(clampCell({ row: 2.4, col: 7.6 }, bounds)).toEqual({
      row: 2,
      col: 8,
    });
  });

  it("moves one cell at a time without wrapping rows", () => {
    expect(moveCell({ row: 3, col: 0 }, "left", bounds)).toEqual({
      row: 3,
      col: 0,
    });
    expect(moveCell({ row: 3, col: 19 }, "right", bounds)).toEqual({
      row: 3,
      col: 19,
    });
    expect(moveCell({ row: 0, col: 4 }, "up", bounds)).toEqual({
      row: 0,
      col: 4,
    });
    expect(moveCell({ row: 9, col: 4 }, "down", bounds)).toEqual({
      row: 9,
      col: 4,
    });
    expect(moveCell({ row: 5, col: 7 }, "up", bounds)).toEqual({
      row: 4,
      col: 7,
    });
    expect(moveCell({ row: 5, col: 7 }, "right", bounds)).toEqual({
      row: 5,
      col: 8,
    });
    expect(moveCell({ row: 5, col: 7 }, "lineStart", bounds)).toEqual({
      row: 5,
      col: 0,
    });
    expect(moveCell({ row: 5, col: 7 }, "lineEnd", bounds)).toEqual({
      row: 5,
      col: 19,
    });
  });

  it("reports the rows a range covers", () => {
    expect(spanRows({ row: 2, col: 5 }, { row: 7, col: 1 })).toEqual({
      start: 2,
      end: 7,
    });
    expect(spanRows({ row: 7, col: 1 }, { row: 2, col: 5 })).toEqual({
      start: 2,
      end: 7,
    });
  });
});
