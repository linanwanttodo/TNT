import { Text } from "ink";
import { render } from "ink-testing-library";
import React, { useEffect } from "react";
import { describe, expect, it, vi } from "vitest";

import {
  SubagentBarProvider,
  useSubagentBarOptional,
  type SubagentBarController,
} from "./SubagentBarContext.js";

/** Renders nothing; hands the latest controller to the test on every render. */
function Probe({ onReady }: { onReady: (bar: SubagentBarController) => void }) {
  const bar = useSubagentBarOptional();
  useEffect(() => {
    if (bar) onReady(bar);
  }, [bar, onReady]);
  return <Text>{bar ? "ready" : "none"}</Text>;
}

const settle = () => new Promise((resolve) => setTimeout(resolve, 10));

describe("SubagentBarContext", () => {
  it("is null outside the provider so the composer keeps its own keys", () => {
    const tree = render(<Probe onReady={() => {}} />);
    try {
      expect(tree.lastFrame()).toBe("none");
    } finally {
      tree.unmount();
    }
  });

  it("moves through the rows, opens the highlighted one and clears", async () => {
    const open = vi.fn();
    let bar: SubagentBarController | undefined;
    const tree = render(
      <SubagentBarProvider>
        <Probe
          onReady={(controller) => {
            bar = controller;
          }}
        />
      </SubagentBarProvider>,
    );
    try {
      expect(tree.lastFrame()).toBe("ready");
      const latest = () => bar!;

      latest().setRows(["a", "b"]);
      latest().setOpenHandler(open);
      expect(latest().selectedId).toBeNull();
      expect(latest().confirm()).toBe(false);

      expect(latest().move(1)).toBe(true);
      await settle();
      expect(latest().selectedId).toBe("a");
      expect(latest().confirm()).toBe(true);
      expect(open).toHaveBeenCalledWith("a");

      expect(latest().move(-1)).toBe(true);
      await settle();
      expect(latest().selectedId).toBe("b");
      expect(latest().confirm()).toBe(true);
      expect(open).toHaveBeenLastCalledWith("b");

      latest().clear();
      await settle();
      expect(latest().selectedId).toBeNull();
      expect(latest().confirm()).toBe(false);
    } finally {
      tree.unmount();
    }
  });

  it("drops a highlight whose row disappeared", async () => {
    let bar: SubagentBarController | undefined;
    const tree = render(
      <SubagentBarProvider>
        <Probe
          onReady={(controller) => {
            bar = controller;
          }}
        />
      </SubagentBarProvider>,
    );
    try {
      const latest = () => bar!;
      latest().setRows(["a", "b"]);
      latest().move(1);
      await settle();
      expect(latest().selectedId).toBe("a");
      latest().setRows(["b"]);
      await settle();
      expect(latest().selectedId).toBeNull();
      expect(latest().move(1)).toBe(true);
      await settle();
      expect(latest().selectedId).toBe("b");
      latest().setRows([]);
      await settle();
      expect(latest().move(1)).toBe(false);
    } finally {
      tree.unmount();
    }
  });
});
