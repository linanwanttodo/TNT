import { Text } from "ink";
import { render } from "ink-testing-library";
import React, { useEffect } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import {
  SubagentBarProvider,
  useSubagentBarOptional,
  type SubagentBarController,
} from "./SubagentBarContext.js";

/** Renders nothing; hands the latest controller to the test on every render. */
function Probe({
  onReady,
}: {
  onReady: (bar: SubagentBarController) => void;
}) {
  const bar = useSubagentBarOptional();
  useEffect(() => {
    if (bar) onReady(bar);
  }, [bar, onReady]);
  return <Text>{bar ? "ready" : "none"}</Text>;
}

const mounted: { unmount: () => void }[] = [];
afterEach(() => {
  for (const tree of mounted.splice(0)) tree.unmount();
});

const settle = () => new Promise((resolve) => setTimeout(resolve, 10));

function mountBar() {
  let latest: SubagentBarController | undefined;
  const tree = render(
    <SubagentBarProvider>
      <Probe
        onReady={(controller) => {
          latest = controller;
        }}
      />
    </SubagentBarProvider>,
  );
  mounted.push(tree);
  return { tree, bar: () => latest! };
}

describe("SubagentBarContext", () => {
  it("is null outside the provider so the composer keeps its own keys", () => {
    const tree = render(<Probe onReady={() => {}} />);
    mounted.push(tree);
    expect(tree.lastFrame()).toBe("none");
  });

  it("moves through the rows, opens the highlighted one and clears", async () => {
    const open = vi.fn();
    const { tree, bar } = mountBar();
    expect(tree.lastFrame()).toBe("ready");

    bar().setRows(["a", "b"]);
    bar().setOpenHandler(open);
    expect(bar().selectedId).toBeNull();
    expect(bar().confirm()).toBe(false);

    expect(bar().move(1)).toBe(true);
    await settle();
    expect(bar().selectedId).toBe("a");
    expect(bar().confirm()).toBe(true);
    expect(open).toHaveBeenCalledWith("a");

    expect(bar().move(-1)).toBe(true);
    await settle();
    expect(bar().selectedId).toBe("b");
    expect(bar().confirm()).toBe(true);
    expect(open).toHaveBeenLastCalledWith("b");

    bar().clear();
    await settle();
    expect(bar().selectedId).toBeNull();
    expect(bar().confirm()).toBe(false);
  });

  it("drops a highlight whose row disappeared", async () => {
    const { bar } = mountBar();
    bar().setRows(["a", "b"]);
    bar().move(1);
    await settle();
    expect(bar().selectedId).toBe("a");
    bar().setRows(["b"]);
    await settle();
    expect(bar().selectedId).toBeNull();
    expect(bar().move(1)).toBe(true);
    await settle();
    expect(bar().selectedId).toBe("b");
    bar().setRows([]);
    await settle();
    expect(bar().move(1)).toBe(false);
  });
});
