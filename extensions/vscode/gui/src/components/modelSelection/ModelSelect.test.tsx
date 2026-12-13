import { describe, expect, it } from "vitest";
import { screen } from "@testing-library/react";
import { renderWithProviders } from "../../util/test/render";
import { addAndSelectChatModel } from "../../util/test/config";
import ModelSelect from "./ModelSelect";

describe("ModelSelect", () => {
  it("keeps Auto and MAX Mode independent and shows the model endpoint", async () => {
    const { user, store, ideMessenger } = await renderWithProviders(
      <ModelSelect />,
    );

    addAndSelectChatModel(store, ideMessenger, {
      model: "deepseek-flash",
      provider: "deepseek",
      title: "deepseek-flash",
      underlyingProviderName: "deepseek",
      apiBase: "https://api.deepseek.com",
    });

    await user.click(screen.getByTestId("model-select-button"));

    const auto = await screen.findByLabelText("Auto");
    const max = screen.getByLabelText("MAX Mode");

    expect(auto.getAttribute("data-on")).toBe("false");
    expect(max.getAttribute("data-on")).toBe("false");

    await user.click(auto);

    expect(auto.getAttribute("data-on")).toBe("true");
    expect(max.getAttribute("data-on")).toBe("false");

    expect(await screen.findByText("API.DEEPSEEK.COM")).toBeInTheDocument();
  });
});
