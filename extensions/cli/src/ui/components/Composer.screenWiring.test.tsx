import { render } from "ink-testing-library";
import React from "react";
import { describe, expect, it, vi } from "vitest";

import { pressUntil, pressUntilMet } from "../../../test-utils/renderPress.js";

import { Composer } from "./Composer.js";

/**
 * The composer owns the screen mount, so a screen's callback has to survive the
 * prop list between it and the registry. A picker that draws correctly but
 * reaches a handler nobody forwarded looks like a key that does nothing, and
 * the screen's own test cannot see it.
 */
vi.mock("../../session/store.js", () => ({
  sessionStore: {
    readTree: () => ({
      nodes: [
        {
          id: "m1",
          parentId: null,
          role: "user",
          preview: "the only turn",
          timestamp: "",
          compaction: false,
          branchSummary: false,
          hidden: false,
        },
      ],
      leafId: "m1",
    }),
  },
}));
vi.mock("../../session/index.js", () => ({
  getCurrentSessionId: () => "wiring-test",
}));
vi.mock("./BottomStatusBar.js", () => ({ BottomStatusBar: () => null }));
vi.mock("./ResourceDebugBar.js", () => ({ ResourceDebugBar: () => null }));

describe("Composer screen wiring", () => {
  it("hands the session tree's choice to the tree handler", async () => {
    const handleTreeEntry = vi.fn();
    const tree = render(
      <Composer
        {...({
          following: true,
          statusMessage: "",
          onJumpToLatest: vi.fn(),
          isVerboseMode: false,
          services: {},
          closeCurrentScreen: vi.fn(),
          isScreenActive: (screen: string) => screen === "tree",
          navState: { currentScreen: "tree" },
          handleTreeEntry,
        } as any)}
      />,
    );

    try {
      await pressUntil(tree, "", (frame) => frame.includes("Session tree"));
      await pressUntilMet(
        tree,
        "\r",
        () => handleTreeEntry.mock.calls.length > 0,
      );
      expect(handleTreeEntry).toHaveBeenCalledWith("m1", "switch");
    } finally {
      tree.unmount();
    }
  });
});
