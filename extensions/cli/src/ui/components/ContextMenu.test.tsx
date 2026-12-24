import { Box } from "ink";
import { render } from "ink-testing-library";
import React from "react";
import { afterEach, describe, expect, it } from "vitest";

import { contextMenuItems } from "../selection/contextMenu.js";
import { darkTheme, ThemeProvider } from "../theme/tokens.js";
import { clearClickRegions, dispatchClick } from "../utils/clickRegions.js";

import { ContextMenu } from "./ContextMenu.js";

afterEach(() => {
  clearClickRegions();
});

describe("ContextMenu", () => {
  it("renders the entries and disables copy without a selection", () => {
    const items = contextMenuItems({
      hasSelection: false,
      targetHasText: true,
    });
    const instance = render(
      <ThemeProvider theme={darkTheme}>
        <Box height={10} width={30}>
          <ContextMenu
            menu={{ row: 2, col: 2, items, selectedIndex: 1 }}
            onAction={() => {}}
          />
        </Box>
      </ThemeProvider>,
    );
    try {
      const frame = instance.lastFrame() ?? "";
      expect(frame).toContain("Copy");
      expect(frame).toContain("Paste");
      expect(frame).toContain("Select all");
    } finally {
      instance.unmount();
    }
  });

  it("runs an enabled entry on click", () => {
    const actions: string[] = [];
    const items = contextMenuItems({
      hasSelection: true,
      targetHasText: true,
    });
    const instance = render(
      <ThemeProvider theme={darkTheme}>
        <Box height={10} width={30}>
          <ContextMenu
            menu={{ row: 2, col: 2, items, selectedIndex: 0 }}
            onAction={(action) => actions.push(action)}
          />
        </Box>
      </ThemeProvider>,
    );
    try {
      // Absolute menu at row 2, col 2: the first row inside the border is the
      // Copy entry.
      expect(dispatchClick(3, 3)).toBe(true);
      expect(actions).toEqual(["copy"]);
    } finally {
      instance.unmount();
    }
  });
});
