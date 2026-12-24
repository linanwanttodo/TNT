import type { StyledLine } from "ink";

import type { Theme } from "../theme/tokens.js";

export interface SelectionColors {
  background: string;
  foreground: string;
}

export interface SelectionPalette {
  focused: SelectionColors;
  unfocused: SelectionColors;
}

/**
 * The highlight is drawn by the app, so it has to look like a terminal's own
 * selection: a solid light block with dark text when the window is focused, and
 * a quieter block while the reader is in another window. The default matches a
 * dark terminal; TUIChat swaps in the active theme's inverse pair.
 */
const DEFAULT_PALETTE: SelectionPalette = {
  focused: { background: "#ffffff", foreground: "#000000" },
  unfocused: { background: "#6e7681", foreground: "#000000" },
};

let palette = DEFAULT_PALETTE;
let terminalFocused = true;

export function setSelectionPalette(next: SelectionPalette): void {
  palette = next;
}

export function paletteFromTheme(theme: Theme): SelectionPalette {
  const inverseText = theme.text.inverse ?? "black";
  return {
    focused: {
      background: theme.text.primary,
      foreground: inverseText,
    },
    unfocused: {
      background: theme.background.composer,
      foreground: theme.text.primary,
    },
  };
}

export function setTerminalFocused(focused: boolean): void {
  terminalFocused = focused;
}

export function isTerminalFocused(): boolean {
  return terminalFocused;
}

export function currentSelectionColors(): SelectionColors {
  return terminalFocused ? palette.focused : palette.unfocused;
}

/**
 * Ink's selection hook: paints one selected cell with the current palette
 * instead of a bare SGR-7 inverse, which many terminals render as a barely
 * visible foreground swap.
 */
export function selectionStyle(line: StyledLine, index: number): void {
  const colors = currentSelectionColors();
  line.setBackgroundColor(index, colors.background);
  line.setForegroundColor(index, colors.foreground);
}
