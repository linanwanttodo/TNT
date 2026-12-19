import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import {
  Listbox,
  ListboxButton,
  ListboxOption,
  ListboxOptions,
} from "./Listbox";

globalThis.ResizeObserver ??= class {
  observe() {}
  unobserve() {}
  disconnect() {}
} as never;

function renderListbox(variant?: "agent") {
  return render(
    <Listbox value="a" onChange={() => {}}>
      <ListboxButton variant={variant} className="agent-pill">
        pick
      </ListboxButton>
      <ListboxOptions variant={variant} className="agent-popover" static>
        <ListboxOption variant={variant} value="a" className="agent-menu-item">
          A
        </ListboxOption>
      </ListboxOptions>
    </Listbox>,
  );
}

describe("Listbox variant", () => {
  it("agent variant skips generic surface/hover styling", () => {
    renderListbox("agent");
    const button = screen.getByRole("button");
    expect(button.dataset.variant).toBe("agent");
    expect(button.className).not.toContain("bg-vsc-input-background");
    const option = screen.getByRole("option");
    expect(option.className).not.toContain("hover:bg-");
    expect(option.className).toContain("agent-menu-item");
  });

  it("agent-* class names alone no longer flip styling (explicit prop only)", () => {
    renderListbox(undefined);
    const button = screen.getByRole("button");
    expect(button.dataset.variant).toBe("default");
    expect(button.className).toContain("bg-vsc-input-background");
    const option = screen.getByRole("option");
    // Generic hover regression: text colour on hover is back.
    expect(option.className).toContain("hover:text-foreground");
    expect(option.className).toContain("hover:bg-");
  });
});
