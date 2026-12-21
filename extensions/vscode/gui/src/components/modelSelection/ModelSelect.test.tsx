import { describe, expect, it } from "vitest";
import { screen } from "@testing-library/react";
import { renderWithProviders } from "../../util/test/render";
import { addAndSelectChatModel } from "../../util/test/config";
import ModelSelect from "./ModelSelect";

describe("ModelSelect", () => {
  it("shows Auto and the model endpoint without a MAX Mode toggle", async () => {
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
    expect(auto.getAttribute("data-on")).toBe("false");
    expect(screen.queryByLabelText("MAX Mode")).not.toBeInTheDocument();
    expect(screen.queryByLabelText("Fast")).not.toBeInTheDocument();
    expect(await screen.findByText("API.DEEPSEEK.COM")).toBeInTheDocument();
  });

  it("enables a settings model whose key stays host-side (hasApiKey)", async () => {
    const { user, store, ideMessenger } = await renderWithProviders(
      <ModelSelect />,
    );

    addAndSelectChatModel(store, ideMessenger, {
      model: "deepseek-chat",
      provider: "deepseek",
      title: "added-in-settings",
      underlyingProviderName: "deepseek",
      apiBase: "https://api.deepseek.com",
      // Serialized exactly as the host sends a settings-sourced model:
      // no key in the webview, hasApiKey carries the enabled state.
      apiKey: "",
      hasApiKey: true,
      sourceFile: "settings.json",
    } as never);

    await user.click(screen.getByTestId("model-select-button"));
    const matches = await screen.findAllByText("added-in-settings");
    const option = matches[matches.length - 1];
    const row = option.closest("[role='option']") ?? option.parentElement;
    expect(row?.getAttribute("aria-disabled")).not.toBe("true");
    expect(row?.hasAttribute("disabled")).toBe(false);
  });

  it("keeps the 128K context preset for models with a larger window", async () => {
    const { user, store, ideMessenger } = await renderWithProviders(
      <ModelSelect />,
    );

    addAndSelectChatModel(store, ideMessenger, {
      model: "deepseek-flash",
      provider: "deepseek",
      title: "deepseek-flash",
      underlyingProviderName: "deepseek",
      apiBase: "https://api.deepseek.com",
      contextLength: 500_000,
    });

    await user.click(screen.getByTestId("model-select-button"));

    expect(
      await screen.findByRole("button", { name: "500K" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "128K" })).toBeInTheDocument();
  });

  it("shows Context and Effort next to the model list at the same time", async () => {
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

    expect(await screen.findByText("Context")).toBeInTheDocument();
    expect(screen.getByText("Effort")).toBeInTheDocument();

    const contextItem = await screen.findByRole("button", { name: "100K" });
    await user.click(contextItem);
    expect(contextItem.getAttribute("data-active")).toBe("true");
  });
});
