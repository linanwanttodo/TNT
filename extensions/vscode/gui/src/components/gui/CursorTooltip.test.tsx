import { render, screen } from "@testing-library/react";
import { describe, expect, test } from "vitest";
import {
  CURSOR_TOOLTIP_CLASS,
  CursorTooltipStyles,
  CursorToolTip,
} from "./CursorTooltip";

describe("CursorToolTip", () => {
  test("styles the tooltip as a compact elevated pill, not a host grey box", () => {
    expect(CURSOR_TOOLTIP_CLASS).toBe("agent-cursor-tooltip");
    expect(CursorTooltipStyles.borderRadius).toBe(6);
    expect(CursorTooltipStyles.backgroundColor).toContain("--tnt-bg-elevated");
    expect(CursorTooltipStyles.boxShadow).toContain("--tnt-shadow-popup");
    expect(CursorTooltipStyles.padding).toBe("4px 8px");
    expect(CursorTooltipStyles.fontSize).toBe(11);
  });

  test("wires the tooltip id onto its child", () => {
    const portal = document.createElement("div");
    portal.id = "tooltip-portal-div";
    document.body.appendChild(portal);

    render(
      <CursorToolTip place="top" content="Attach File">
        <button type="button" data-testid="tip-target">
          Attach
        </button>
      </CursorToolTip>,
    );

    const target = screen.getByTestId("tip-target");
    expect(target.getAttribute("data-tooltip-id")).toBeTruthy();
    portal.remove();
  });
});
