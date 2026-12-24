import { beforeEach, describe, expect, it } from "vitest";

import {
  currentSelectionColors,
  isTerminalFocused,
  paletteFromTheme,
  selectionStyle,
  setSelectionPalette,
  setTerminalFocused,
} from "./highlight.js";

describe("selection highlight", () => {
  beforeEach(() => {
    setTerminalFocused(true);
    setSelectionPalette({
      focused: { background: "white", foreground: "black" },
      unfocused: { background: "gray", foreground: "black" },
    });
  });

  it("paints selected cells with the focused inverse pair", () => {
    const calls: Array<{ method: string; index: number; color?: string }> = [];
    const line = {
      setBackgroundColor: (index: number, color?: string) =>
        calls.push({ method: "bg", index, color }),
      setForegroundColor: (index: number, color?: string) =>
        calls.push({ method: "fg", index, color }),
    };
    selectionStyle(line as never, 3);
    expect(calls).toEqual([
      { method: "bg", index: 3, color: "white" },
      { method: "fg", index: 3, color: "black" },
    ]);
  });

  it("uses a quieter block while the terminal window is unfocused", () => {
    setTerminalFocused(false);
    expect(isTerminalFocused()).toBe(false);
    expect(currentSelectionColors()).toEqual({
      background: "gray",
      foreground: "black",
    });
  });

  it("derives the palette from the active theme's inverse pair", () => {
    const dark = paletteFromTheme({
      text: { primary: "white", secondary: "gray", inverse: "black" },
      background: { composer: "#444444" },
    } as never);
    expect(dark.focused).toEqual({ background: "white", foreground: "black" });
    expect(dark.unfocused).toEqual({
      background: "#444444",
      foreground: "white",
    });

    const light = paletteFromTheme({
      text: { primary: "#181818", secondary: "gray", inverse: "#ffffff" },
      background: { composer: "#e4e4e4" },
    } as never);
    expect(light.focused).toEqual({
      background: "#181818",
      foreground: "#ffffff",
    });
  });
});
