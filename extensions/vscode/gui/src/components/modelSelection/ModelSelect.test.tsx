import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import { sessionSlice } from "../../redux/slices/sessionSlice";
import { addAndSelectChatModel } from "../../util/test/config";
import { renderWithProviders } from "../../util/test/render";
import ModelSelect from "./ModelSelect";

async function renderWithModel(
  model: Record<string, unknown> = {
    model: "deepseek-flash",
    provider: "deepseek",
    title: "deepseek-flash",
    underlyingProviderName: "deepseek",
    apiBase: "https://api.deepseek.com",
    contextLength: 500_000,
  },
) {
  const rendered = await renderWithProviders(<ModelSelect />);
  addAndSelectChatModel(rendered.store, rendered.ideMessenger, model as never);
  return rendered;
}

type User = Awaited<ReturnType<typeof renderWithProviders>>["user"];

/** Empty session opens on the backend level; pick TNT to reach models. */
async function openModelLevel(user: User) {
  await user.click(screen.getByTestId("model-select-button"));
  await user.click(await screen.findByRole("button", { name: /TNT/ }));
}

async function openDetails(user: User, modelName: string | RegExp) {
  await openModelLevel(user);
  const dialog = screen.getByRole("dialog");
  await user.click(within(dialog).getByRole("button", { name: modelName }));
}

describe("ModelSelect", () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it("opens on the ACP backend level: TNT first with its logo, unavailable backends greyed out", async () => {
    const { user } = await renderWithModel();

    await user.click(screen.getByTestId("model-select-button"));

    expect(await screen.findByText("ACP backend")).toBeInTheDocument();
    const kernels = screen.getAllByRole("button", {
      name: /TNT|Claude Code|Codex/,
    });
    expect(kernels[0].textContent).toContain("TNT");
    expect(
      kernels[0].querySelector('[data-kernel-mark="tnt"] path'),
    ).not.toBeNull();
    expect(
      await screen.findByRole("button", { name: /Claude Code/ }),
    ).toBeEnabled();
    const codex = await screen.findByRole("button", { name: /Codex/ });
    expect(codex).toBeDisabled();
    expect(codex.textContent).toContain("Install the Codex ACP adapter");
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
    await user.click(await screen.findByRole("button", { name: /TNT/ }));

    const matches = await screen.findAllByText("added-in-settings");
    const button = matches
      .map((node) => node.closest("button"))
      .find((node): node is HTMLButtonElement => node !== null);
    expect(button).toBeDefined();
    expect(button?.disabled).toBe(false);
  });

  it("shows Auto, MAX Mode (preference-only) and the endpoint without prices", async () => {
    const { user } = await renderWithModel({
      model: "claude-3-5-sonnet-20241022",
      provider: "anthropic",
      title: "claude-sonnet",
      underlyingProviderName: "anthropic",
      apiBase: "https://api.anthropic.com",
      contextLength: 200_000,
    });
    await openModelLevel(user);

    const auto = await screen.findByLabelText("Auto");
    expect(auto.getAttribute("data-on")).toBe("false");
    const maxMode = screen.getByLabelText("MAX Mode");
    expect(maxMode.getAttribute("data-on")).toBe("false");
    // Native MAX/Fast have no engine consumer yet and must say so.
    expect(screen.getByText("Preference only")).toBeInTheDocument();
    await user.click(maxMode);
    expect(maxMode.getAttribute("data-on")).toBe("true");
    expect(await screen.findByText("API.ANTHROPIC.COM")).toBeInTheDocument();
    expect(screen.queryByText(/\$/)).toBeNull();
  });

  it("filters the model list with the search box", async () => {
    const { user } = await renderWithModel();
    await openModelLevel(user);

    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByText("deepseek-flash")).toBeInTheDocument();
    await user.type(screen.getByLabelText("Search models"), "missing");
    expect(within(dialog).queryByText("deepseek-flash")).toBeNull();
    await user.clear(screen.getByLabelText("Search models"));
    await user.type(screen.getByLabelText("Search models"), "flash");
    expect(within(dialog).getByText("deepseek-flash")).toBeInTheDocument();
  });

  it("selecting a model opens the details panel: reasoning, context, Fast mode and favorite", async () => {
    const { user, store } = await renderWithModel({
      model: "claude-3-5-sonnet-20241022",
      provider: "anthropic",
      title: "claude-sonnet",
      underlyingProviderName: "anthropic",
      contextLength: 200_000,
    });
    await openDetails(user, /claude-sonnet/);

    expect(await screen.findByText("Context window")).toBeInTheDocument();
    expect(
      screen.getByRole("slider", { name: "Reasoning" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Fast mode")).toBeInTheDocument();
    expect(screen.queryByText("Price")).toBeNull();
    expect(screen.queryByText(/\$/)).toBeNull();
    expect(screen.getByText(/Saved as a preference only/)).toBeInTheDocument();

    expect(screen.getByRole("button", { name: "200K" })).toBeInTheDocument();
    const contextItem = screen.getByRole("button", { name: "128K" });
    await user.click(contextItem);
    expect(contextItem.getAttribute("data-active")).toBe("true");

    const slider = screen.getByRole("slider", { name: "Reasoning" });
    fireEvent.change(slider, { target: { value: "4" } });
    fireEvent.mouseUp(slider);
    expect(slider.getAttribute("aria-valuetext")).toBe("Max");
    const stored = JSON.parse(
      localStorage.getItem("agentModelConfigs") ?? "{}",
    );
    expect(stored["claude-sonnet"].effort).toBe("Max");

    const fast = screen.getByLabelText("Fast mode");
    expect(fast.getAttribute("data-on")).toBe("false");
    await user.click(fast);
    expect(fast.getAttribute("data-on")).toBe("true");

    const favorite = screen.getByRole("button", { name: "Add to favorites" });
    expect(favorite.getAttribute("aria-pressed")).toBe("false");
    await user.click(favorite);
    expect(
      screen.getByRole("button", { name: "Remove from favorites" }),
    ).toHaveAttribute("aria-pressed", "true");
    expect(
      JSON.parse(localStorage.getItem("favoriteModels") ?? "[]"),
    ).toContain("tnt::claude-sonnet");
    expect(store.getState().session.kernelId).toBe("tnt");
  });

  it("Esc walks back one level at a time and then closes", async () => {
    const { user } = await renderWithModel();
    await openDetails(user, /deepseek-flash/);

    expect(
      await screen.findByRole("slider", { name: "Reasoning" }),
    ).toBeInTheDocument();
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("slider", { name: "Reasoning" })).toBeNull();
    expect(screen.getByRole("dialog")).toBeInTheDocument();

    expect(screen.getByLabelText("Search models")).toBeInTheDocument();
    await user.keyboard("{Escape}");
    expect(screen.getByText("ACP backend")).toBeInTheDocument();
    expect(screen.queryByLabelText("Search models")).toBeNull();

    await user.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("favorites sort first in the model list", async () => {
    localStorage.setItem("favoriteModels", JSON.stringify(["tnt::beta-model"]));
    const { user, store, ideMessenger } = await renderWithProviders(
      <ModelSelect />,
    );
    addAndSelectChatModel(store, ideMessenger, {
      model: "model-b",
      provider: "openai",
      title: "beta-model",
      underlyingProviderName: "openai",
    } as never);
    addAndSelectChatModel(store, ideMessenger, {
      model: "model-a",
      provider: "openai",
      title: "alpha-model",
      underlyingProviderName: "openai",
    } as never);

    await openModelLevel(user);

    const dialog = screen.getByRole("dialog");
    const labels = within(dialog)
      .getAllByRole("button", { name: /model$/ })
      .map((button) => button.textContent);
    expect(labels[0]).toContain("beta-model");
  });

  it("picking an external backend really switches, loads its models and applies details", async () => {
    const { user, store } = await renderWithModel();

    await user.click(screen.getByTestId("model-select-button"));
    await user.click(
      await screen.findByRole("button", { name: /Claude Code/ }),
    );

    // Model list comes from the kernel's category=model option, grouped.
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText("Claude")).toBeInTheDocument();
    expect(
      within(dialog).getByRole("button", { name: "Sonnet" }),
    ).toBeInTheDocument();
    expect(store.getState().session.kernelId).toBe("claude-code");

    await user.click(within(dialog).getByRole("button", { name: "Sonnet" }));
    expect(await screen.findByText("Context window")).toBeInTheDocument();
    expect(screen.getByLabelText("Fast")).toBeInTheDocument();
    // External options are real: no preference-only disclaimer.
    expect(screen.queryByText(/Saved as a preference only/)).toBeNull();

    // Switching effort round-trips through acp/setConfigOption.
    const slider = screen.getByRole("slider", { name: "Reasoning" });
    fireEvent.change(slider, { target: { value: "2" } });
    fireEvent.mouseUp(slider);
    await waitFor(() =>
      expect(
        store
          .getState()
          .session.acpConfigOptions.find((option) => option.id === "effort"),
      ).toMatchObject({ currentValue: "max" }),
    );

    await user.click(screen.getByLabelText("Fast"));
    await waitFor(() =>
      expect(
        store
          .getState()
          .session.acpConfigOptions.find((option) => option.id === "fast"),
      ).toMatchObject({ currentValue: true }),
    );
  });

  it("is keyboard reachable: ArrowDown moves into the list and Enter opens details", async () => {
    const { user } = await renderWithModel();
    await openModelLevel(user);

    expect(screen.getByLabelText("Search models")).toHaveFocus();
    await user.keyboard("{ArrowDown}");
    const row = within(screen.getByRole("dialog")).getByRole("button", {
      name: /deepseek-flash/,
    });
    expect(row).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(
      await screen.findByRole("slider", { name: "Reasoning" }),
    ).toBeInTheDocument();
  });

  it("hides the backend layer and explains the lock once the session has messages", async () => {
    const { user, store } = await renderWithModel();
    store.dispatch(
      sessionSlice.actions.newSession({
        sessionId: "s1",
        title: "t",
        history: [
          {
            message: { role: "user", content: "hi", id: "m1" },
            contextItems: [],
          },
        ],
        mode: "agent",
      } as any),
    );

    await user.click(screen.getByTestId("model-select-button"));

    expect(await screen.findByLabelText("Auto")).toBeInTheDocument();
    expect(screen.queryByText("ACP backend")).not.toBeInTheDocument();
    expect(
      screen.getByText(
        "The ACP backend is locked once the session has messages. Start a new session to switch.",
      ),
    ).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Claude Code/ })).toBeNull();
    expect(store.getState().session.kernelLocked).toBe(true);
    expect(store.getState().session.kernelId).toBe("tnt");
  });

  it("keeps models and reasoning depth switchable after the backend is locked", async () => {
    const { user, store, ideMessenger } = await renderWithProviders(
      <ModelSelect />,
    );
    addAndSelectChatModel(store, ideMessenger, {
      model: "model-a",
      provider: "openai",
      title: "alpha-model",
      underlyingProviderName: "openai",
    } as never);
    addAndSelectChatModel(store, ideMessenger, {
      model: "model-b",
      provider: "openai",
      title: "beta-model",
      underlyingProviderName: "openai",
    } as never);
    store.dispatch(
      sessionSlice.actions.newSession({
        sessionId: "s2",
        title: "t",
        history: [
          {
            message: { role: "user", content: "hi", id: "m1" },
            contextItems: [],
          },
        ],
        mode: "agent",
      } as any),
    );

    await user.click(screen.getByTestId("model-select-button"));
    const dialog = screen.getByRole("dialog");
    await user.click(
      within(dialog).getByRole("button", { name: /alpha-model/ }),
    );

    expect(store.getState().config.config.selectedModelByRole.chat?.title).toBe(
      "alpha-model",
    );

    const slider = await screen.findByRole("slider", { name: "Reasoning" });
    fireEvent.change(slider, { target: { value: "4" } });
    fireEvent.mouseUp(slider);
    expect(slider.getAttribute("aria-valuetext")).toBe("Max");
    expect(
      JSON.parse(localStorage.getItem("agentModelConfigs") ?? "{}"),
    ).toMatchObject({ "alpha-model": { effort: "Max" } });
    expect(store.getState().session.kernelId).toBe("tnt");
  });
});
