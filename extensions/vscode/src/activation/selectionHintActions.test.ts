import { describe, expect, test } from "vitest";
import {
  buildSelectionHintParts,
  isSelectionHintVisible,
} from "./selectionHintActions";

describe("selection hint actions", () => {
  test("orders Add to Chat before Edit with their shortcuts", () => {
    const parts = buildSelectionHintParts("Control");
    expect(parts).toEqual([
      {
        value: "Add to Chat",
        command: "tnt.focusContinueInputWithoutClear",
      },
      { value: " Control+L   " },
      { value: "Edit", command: "tnt.focusEdit" },
      { value: " Control+I" },
    ]);
  });

  test("visibility requires a non-empty selection within the visible range", () => {
    expect(isSelectionHintVisible(10, 10, 0, 100)).toBe(false);
    expect(isSelectionHintVisible(10, 20, 0, 100)).toBe(true);
    expect(isSelectionHintVisible(10, 20, 30, 100)).toBe(false);
    expect(isSelectionHintVisible(50, 60, 0, 100)).toBe(true);
  });
});
