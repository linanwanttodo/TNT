import { render } from "ink-testing-library";
import { Text } from "ink";
import React, { useEffect } from "react";
import { describe, expect, it, vi } from "vitest";

import {
  SubagentBarProvider,
  useSubagentBarOptional,
  type SubagentBarController,
} from "./SubagentBarContext.js";

/** Renders nothing; hands the controller to the test once the bar mounts. */
function Probe({ onReady }: { onReady: (bar: SubagentBarController) => void }) {
  const bar = useSubagentBarOptional();
  useEffect(() => {
    if (bar) onReady(bar);
  }, [bar, onReady]);
  return <Text>{bar ? "ready" : "none"}</Text>;
}

describe("SubagentBarContext", () => {
  it("is null outside the provider so the composer keeps its own keys", () => {
    const { lastFrame } = render(<Probe onReady={() => {}} />);
    expect(lastFrame()).toBe("none");
  });

  it("moves through the rows, opens the highlighted one and clears", async () => {
    let bar: SubagentBarController | undefined;
    const open = vi.fn();
    const { lastFrame } = render(
      <SubagentBarProvider>
        <Probe
          onReady={(controller) => {
            bar = controller;
          }}
        />
      </SubagentBarProvider>,
    );
    expect(lastFrame()).toBe("ready");
    bar!.setRows(["a", "b"]);
    bar!.setOpenHandler(open);
    expect(bar!.selectedId).toBeNull();
    expect(bar!.confirm()).toBe(false);

    expect(bar!.move(1)).toBe(true);
    expect(bar!.confirm()).toBe(true);
    expect(open).toHaveBeenCalledWith("a");

    expect(bar!.move(-1)).toBe(true);
    expect(bar!.confirm()).toBe(true);
    expect(open).toHaveBeenLastCalledWith("b");

    bar!.clear();
    expect(bar!.confirm()).toBe(false);
  });

  it("drops a highlight whose row disappeared", async () => {
    let bar: SubagentBarController | undefined;
    const { lastFrame } = render(
      <SubagentBarProvider>
        <Probe
          onReady={(controller) => {
            bar = controller;
          }}
        />
      </SubagentBarProvider>,
    );
    expect(lastFrame()).toBe("ready");
    bar!.setRows(["a", "b"]);
    bar!.move(1);
    expect(bar!.selectedId).toBe("a");
    bar!.setRows(["b"]);
    expect(bar!.selectedId).toBeNull();
    expect(bar!.move(1)).toBe(true);
    bar!.setRows([]);
    expect(bar!.move(1)).toBe(false);
  });
});
