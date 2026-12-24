import { describe, expect, it } from "vitest";

import {
  contextMenuEnabled,
  contextMenuItems,
  firstEnabledIndex,
  moveMenuIndex,
  performContextMenuAction,
} from "./contextMenu.js";

describe("right-click menu model", () => {
  it("enables copy only with a selection and select all only with text", () => {
    const empty = contextMenuItems({
      hasSelection: false,
      targetHasText: false,
    });
    expect(empty.map((item) => [item.id, item.enabled])).toEqual([
      ["copy", false],
      ["paste", true],
      ["selectAll", false],
    ]);

    const ready = contextMenuItems({
      hasSelection: true,
      targetHasText: true,
    });
    expect(ready.every((item) => item.enabled)).toBe(true);
    expect(ready.map((item) => item.labelKey)).toEqual([
      "selection.menuCopy",
      "selection.menuPaste",
      "selection.menuSelectAll",
    ]);
  });

  it("starts on the first enabled entry", () => {
    const items = contextMenuItems({
      hasSelection: false,
      targetHasText: true,
    });
    expect(firstEnabledIndex(items)).toBe(1);
  });

  it("skips disabled entries while moving and wraps around", () => {
    const items = contextMenuItems({
      hasSelection: false,
      targetHasText: false,
    });
    expect(moveMenuIndex(1, 1, items)).toBe(1);
    const ready = contextMenuItems({ hasSelection: true, targetHasText: true });
    expect(moveMenuIndex(0, -1, ready)).toBe(2);
    expect(moveMenuIndex(2, 1, ready)).toBe(0);
  });

  it("routes each action to the clicked surface", () => {
    const calls: string[] = [];
    const handlers = {
      copy: (target: string) => calls.push(`copy:${target}`),
      paste: () => calls.push("paste"),
      selectAll: (target: string) => calls.push(`selectAll:${target}`),
    };
    performContextMenuAction("copy", "composer", handlers);
    performContextMenuAction("paste", "transcript", handlers);
    performContextMenuAction("selectAll", "transcript", handlers);
    expect(calls).toEqual(["copy:composer", "paste", "selectAll:transcript"]);
  });

  it("can be turned off so right click keeps its paste meaning", () => {
    expect(contextMenuEnabled({})).toBe(true);
    expect(contextMenuEnabled({ TNT_RIGHT_CLICK_MENU: "0" })).toBe(false);
  });
});
