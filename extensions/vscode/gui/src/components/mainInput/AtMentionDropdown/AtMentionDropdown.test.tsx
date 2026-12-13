import { fireEvent, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../../util/test/render";
import AtMentionDropdown from "./index";
import { ComboBoxItem } from "../types";

function slashItems(count: number): ComboBoxItem[] {
  return Array.from({ length: count }, (_, index) => ({
    title: `command-${index}`,
    description: `Description for command ${index}`,
    type: "slashCommand" as const,
  }));
}

describe("AtMentionDropdown", () => {
  it("renders slash commands as two-line rows and collapses long lists", async () => {
    await renderWithProviders(
      <AtMentionDropdown
        items={slashItems(12)}
        command={vi.fn()}
        editor={{} as any}
        onClose={vi.fn()}
      />,
    );

    expect(screen.getByText("Description for command 0")).toBeInTheDocument();
    expect(screen.queryByText("/command-9")).not.toBeInTheDocument();
    expect(screen.getByText("Show 4 more")).toBeInTheDocument();

    fireEvent.click(screen.getByText("Show 4 more"));

    expect(screen.getByText("/command-9")).toBeInTheDocument();
    expect(screen.queryByText(/Show \d+ more/)).not.toBeInTheDocument();
  });
});
