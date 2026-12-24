import { describe, expect, it } from "vitest";
import { computePopoverPosition } from "./popoverPosition";

const viewport = { width: 1200, height: 800 };
const panel = { width: 620, height: 360 };
const anchor = {
  left: 100,
  top: 700,
  right: 260,
  bottom: 724,
  width: 160,
  height: 24,
};

describe("computePopoverPosition", () => {
  it("opens below the trigger when there is room", () => {
    const topAnchor = { ...anchor, top: 300, bottom: 324 };
    const pos = computePopoverPosition({
      anchor: topAnchor,
      panel,
      viewport,
    });
    expect(pos.placement).toBe("below");
    expect(pos.left).toBe(100);
    expect(pos.top).toBe(330);
    expect(pos.width).toBe(620);
    expect(pos.maxHeight).toBe(800 - 324 - 6 - 8);
  });

  it("flips above when the trigger sits near the bottom edge", () => {
    const pos = computePopoverPosition({ anchor, panel, viewport });
    expect(pos.placement).toBe("above");
    // Hugs the trigger: top + height == anchor.top - gap.
    expect(pos.top + panel.height).toBe(anchor.top - 6);
    expect(pos.maxHeight).toBe(anchor.top - 6 - 8);
  });

  it("clamps horizontally so the panel never crosses the window edge", () => {
    const rightEdge = computePopoverPosition({
      anchor: { ...anchor, left: 1000, right: 1160 },
      panel,
      viewport,
    });
    expect(rightEdge.left).toBe(1200 - 620 - 8);
    const leftEdge = computePopoverPosition({
      anchor: { ...anchor, left: -40, right: 120 },
      panel,
      viewport,
    });
    expect(leftEdge.left).toBe(8);
  });

  it("shrinks to the viewport and caps height so content scrolls inside", () => {
    const narrow = computePopoverPosition({
      anchor: {
        left: 20,
        top: 100,
        right: 160,
        bottom: 124,
        width: 140,
        height: 24,
      },
      panel: { width: 620, height: 900 },
      viewport: { width: 380, height: 600 },
    });
    expect(narrow.width).toBe(380 - 16);
    expect(narrow.left).toBe(8);
    expect(narrow.maxHeight).toBeLessThanOrEqual(900);
    expect(narrow.maxHeight).toBe(600 - 124 - 6 - 8);
  });
});
