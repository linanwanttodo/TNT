import { screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { addAndSelectChatModel } from "../../util/test/config";
import { renderWithProviders } from "../../util/test/render";
import { ScheduledModelPicker } from "./ScheduledModelPicker";

const model = {
  model: "claude-sonnet-4-20250514",
  provider: "anthropic",
  title: "sonnet",
  underlyingProviderName: "anthropic",
  apiBase: "https://api.anthropic.com",
  contextLength: 200_000,
  apiKey: "sk-test",
};

async function renderPicker() {
  const onChange = vi.fn();
  const rendered = await renderWithProviders(
    <ScheduledModelPicker value={{}} onChange={onChange} />,
  );
  addAndSelectChatModel(rendered.store, rendered.ideMessenger, model as never);
  return { ...rendered, onChange };
}

describe("ScheduledModelPicker", () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it("walks ACP backend -> model -> context without showing prices", async () => {
    const { user, onChange } = await renderPicker();
    await user.click(screen.getByTestId("scheduled-model-button"));

    const dialog = await screen.findByRole("dialog", { name: "Model" });
    const rail = await within(dialog).findByRole("group", {
      name: "ACP backend",
    });
    await user.click(within(rail).getByRole("button", { name: "TNT" }));

    await user.click(
      await within(dialog).findByRole("button", { name: "sonnet" }),
    );
    expect(onChange).toHaveBeenCalledWith({
      model: "sonnet",
      kernelId: "tnt",
    });

    expect(
      await within(dialog).findByText("Context window"),
    ).toBeInTheDocument();
    expect(
      within(dialog).getByRole("button", { name: "200K" }),
    ).toBeInTheDocument();
    await user.click(within(dialog).getByRole("button", { name: "128K" }));
    const stored = JSON.parse(
      localStorage.getItem("agentModelConfigs") ?? "{}",
    );
    expect(stored.sonnet.context).toBe("128K");

    expect(within(dialog).queryByText(/\$/)).toBeNull();
    expect(within(dialog).queryByText(/price/i)).toBeNull();
  });

  it("offers a default model choice that clears the task model", async () => {
    const { user, onChange } = await renderPicker();
    await user.click(screen.getByTestId("scheduled-model-button"));
    const dialog = await screen.findByRole("dialog", { name: "Model" });
    const rail = await within(dialog).findByRole("group", {
      name: "ACP backend",
    });
    await user.click(within(rail).getByRole("button", { name: "TNT" }));
    await user.click(
      await within(dialog).findByRole("button", { name: "Default model" }),
    );
    expect(onChange).toHaveBeenCalledWith({
      model: undefined,
      kernelId: "tnt",
    });
  });
});
