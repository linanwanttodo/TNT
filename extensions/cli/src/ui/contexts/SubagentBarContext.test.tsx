import { render } from "ink-testing-library";
import React from "react";
import { describe, expect, it, vi } from "vitest";

import {
  SubagentBarProvider,
  useSubagentBar,
  useSubagentBarOptional,
  type SubagentBarController,
} from "./SubagentBarContext.js";

let captured: SubagentBarController | undefined;

function Capture() {
  const controller = useSubagentBar();
  const optional = useSubagentBarOptional();
  captured = controller;
  return <>{optional === controller ? "same" : "different"}</>;
}

const settle = () => new Promise((resolve) => setTimeout(resolve, 10));

describe("SubagentBarContext", () => {
  it("tracks rows, moves the highlight and opens the selected row", async () => {
    const tree = render(
      <SubagentBarProvider>
        <Capture />
      </SubagentBarProvider>,
    );
    try {
      await settle();
      expect(tree.lastFrame() ?? "").toContain("same");
      const open = vi.fn();
      captured!.setOpenHandler(open);
      captured!.setRows(["a", "b"]);
      expect(captured!.confirm()).toBe(false);
      expect(captured!.move(1)).toBe(true);
      expect(captured!.confirm()).toBe(true);
      expect(open).toHaveBeenLastCalledWith("a");
      expect(captured!.move(1)).toBe(true);
      expect(captured!.confirm()).toBe(true);
      expect(open).toHaveBeenLastCalledWith("b");
      captured!.clear();
      await settle();
      expect(captured!.confirm()).toBe(false);
      captured!.setRows([]);
      expect(captured!.move(-1)).toBe(false);
      captured!.setOpenHandler(null);
    } finally {
      tree.unmount();
    }
  });
});
