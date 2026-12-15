import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { setLanguage } from "../../i18n";
import { renderWithProviders } from "../../util/test/render";
import { ModeSelect } from "./ModeSelect";

describe("ModeSelect", () => {
  it("offers only the modes TNT actually implements", async () => {
    const { user } = await renderWithProviders(<ModeSelect />);

    await user.click(screen.getByTestId("mode-select-button"));

    const options = await screen.findAllByRole("option");
    const labels = options.map((option) => option.textContent?.trim());

    expect(labels).toEqual([
      "Auto",
      "Manual",
      "Accept edits",
      "Plan",
      "Bypass permissions",
    ]);
    expect(screen.queryByText(/Debug/i)).toBeNull();
    expect(screen.queryByText(/Multitask/i)).toBeNull();
  });

  it("keeps mode names in English in a Chinese locale", async () => {
    setLanguage("zh");
    const { user } = await renderWithProviders(<ModeSelect />);

    await user.click(screen.getByTestId("mode-select-button"));

    const options = await screen.findAllByRole("option");
    const labels = options.map((option) => option.textContent?.trim());

    expect(labels).toEqual([
      "Auto",
      "Manual",
      "Accept edits",
      "Plan",
      "Bypass permissions",
    ]);

    setLanguage("en");
  });
});
