import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import { updateConfig } from "../../redux/slices/configSlice";
import { sessionSlice } from "../../redux/slices/sessionSlice";
import { addAndSelectChatModel } from "../../util/test/config";
import { renderWithProviders } from "../../util/test/render";
import ModelSelect from "./ModelSelect";

async function renderWithModel(
  model: Record<string, unknown> = {
    model: "claude-sonnet-4-20250514",
    provider: "anthropic",
    title: "sonnet",
    underlyingProviderName: "anthropic",
    apiBase: "https://api.anthropic.com",
    contextLength: 200_000,
  },
) {
  const rendered = await renderWithProviders(<ModelSelect />);
  addAndSelectChatModel(rendered.store, rendered.ideMessenger, model as never);
  return rendered;
}

type User = Awaited<ReturnType<typeof renderWithProviders>>["user"];

/** Empty session shows the backend rail; pick TNT to focus its models. */
async function openModelLevel(user: User) {
  await user.click(screen.getByTestId("model-select-button"));
  await user.click(await screen.findByRole("button", { name: "TNT" }));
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

  it("opens with the ACP backend rail: TNT signet, real marks, unavailable greyed out", async () => {
    const { user } = await renderWithModel();

    await user.click(screen.getByTestId("model-select-button"));

    const rail = await screen.findByRole("group", { name: "ACP backend" });
    const tnt = within(rail).getByRole("button", { name: "TNT" });
    expect(tnt.querySelector('[data-kernel-mark="tnt"] path')).not.toBeNull();
    const claude = within(rail).getByRole("button", { name: "Claude Code" });
    expect(claude).toBeEnabled();
    const claudeMark = claude.querySelector('[data-kernel-mark="claude"]');
    expect(claudeMark).not.toBeNull();
    // Real glyph, not an initial letter.
    expect(claudeMark?.querySelector("text")).toBeNull();
    expect(claudeMark?.querySelector("path")).not.toBeNull();
    const codex = within(rail).getByRole("button", { name: "Codex" });
    expect(codex).toBeDisabled();
    expect(codex.getAttribute("title")).toContain(
      "Install the Codex ACP adapter",
    );
    expect(codex.querySelector('[data-kernel-mark="codex"] text')).toBeNull();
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
    await user.click(await screen.findByRole("button", { name: "TNT" }));

    const matches = await screen.findAllByText("added-in-settings");
    const button = matches
      .map((node) => node.closest("button"))
      .find((node): node is HTMLButtonElement => node !== null);
    expect(button).toBeDefined();
    expect(button?.disabled).toBe(false);
  });

  it("renders no dead switches or preference-only copy, and shows the endpoint without prices", async () => {
    const { user } = await renderWithModel();
    await openModelLevel(user);

    const dialog = screen.getByRole("dialog");
    expect(within(dialog).queryByLabelText("Auto")).toBeNull();
    expect(within(dialog).queryByText("MAX Mode")).toBeNull();
    expect(within(dialog).queryByText("Fast mode")).toBeNull();
    expect(within(dialog).queryByText(/preference only/i)).toBeNull();
    expect(within(dialog).queryByLabelText("MAX Mode")).toBeNull();
    expect(
      within(dialog).getAllByText("API.ANTHROPIC.COM").length,
    ).toBeGreaterThan(0);
    expect(screen.queryByText(/\$/)).toBeNull();
  });

  it("filters the model list with the search box", async () => {
    const { user } = await renderWithModel();
    await openModelLevel(user);

    const dialog = screen.getByRole("dialog");
    expect(
      within(dialog).getByRole("button", { name: /sonnet/ }),
    ).toBeInTheDocument();
    await user.type(screen.getByLabelText("Search models"), "missing");
    expect(within(dialog).queryByRole("button", { name: /sonnet/ })).toBeNull();
    await user.clear(screen.getByLabelText("Search models"));
    await user.type(screen.getByLabelText("Search models"), "sonn");
    expect(
      within(dialog).getByRole("button", { name: /sonnet/ }),
    ).toBeInTheDocument();
  });

  it("details panel: context, reasoning for a reasoning model, favorite, no Fast mode", async () => {
    const { user, store } = await renderWithModel();
    await openDetails(user, /sonnet/);

    expect(await screen.findByText("Context window")).toBeInTheDocument();
    expect(
      screen.getByRole("slider", { name: "Reasoning" }),
    ).toBeInTheDocument();
    expect(screen.queryByText("Fast mode")).toBeNull();
    expect(screen.queryByText("Price")).toBeNull();
    expect(screen.queryByText(/\$/)).toBeNull();
    expect(screen.queryByText(/preference only/i)).toBeNull();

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
    expect(stored["sonnet"].effort).toBe("Max");

    const favorite = screen.getByRole("button", { name: "Add to favorites" });
    expect(favorite.getAttribute("aria-pressed")).toBe("false");
    await user.click(favorite);
    expect(
      screen.getByRole("button", { name: "Remove from favorites" }),
    ).toHaveAttribute("aria-pressed", "true");
    expect(
      JSON.parse(localStorage.getItem("favoriteModels") ?? "[]"),
    ).toContain("tnt::sonnet");
    expect(store.getState().session.kernelId).toBe("tnt");
  });

  it("shows reasoning depth and context only when the model supports them", async () => {
    const { user } = await renderWithModel({
      model: "gpt-4",
      provider: "openai",
      title: "plain-model",
      underlyingProviderName: "openai",
      apiBase: "https://api.openai.com",
      contextLength: 128_000,
    });
    await openDetails(user, /plain-model/);

    expect(await screen.findByText("Context window")).toBeInTheDocument();
    expect(screen.queryByText("Reasoning")).toBeNull();
    expect(screen.queryByRole("slider", { name: "Reasoning" })).toBeNull();
    expect(screen.getByRole("button", { name: "128K" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "1M" })).toBeNull();
  });

  it("edits details in place; Esc walks back through the selector state then closes", async () => {
    const { user } = await renderWithModel();
    await openDetails(user, /sonnet/);

    expect(
      await screen.findByRole("slider", { name: "Reasoning" }),
    ).toBeInTheDocument();
    await user.keyboard("{Escape}");
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    expect(screen.getByLabelText("Search models")).toBeInTheDocument();

    await user.keyboard("{Escape}");
    expect(screen.getByRole("dialog")).toBeInTheDocument();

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
    expect(screen.queryByText(/preference only/i)).toBeNull();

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
      name: /sonnet/,
    });
    expect(row).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(
      await screen.findByRole("slider", { name: "Reasoning" }),
    ).toBeInTheDocument();
  });

  it("hides the backend rail and explains the lock once the session has messages", async () => {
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

    expect((await screen.findAllByText("sonnet")).length).toBeGreaterThan(0);
    expect(
      screen.queryByRole("group", { name: "ACP backend" }),
    ).not.toBeInTheDocument();
    expect(
      screen.getByText(
        "The ACP backend is locked once the session has messages. Start a new session to switch.",
      ),
    ).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Claude Code" })).toBeNull();
    expect(store.getState().session.kernelLocked).toBe(true);
    expect(store.getState().session.kernelId).toBe("tnt");
  });

  it("keeps models and reasoning depth switchable after the backend is locked", async () => {
    const { user, store, ideMessenger } = await renderWithProviders(
      <ModelSelect />,
    );
    addAndSelectChatModel(store, ideMessenger, {
      model: "claude-sonnet-4-20250514",
      provider: "anthropic",
      title: "alpha-model",
      underlyingProviderName: "anthropic",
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

  it("lists models from the shared core catalog even when their roles are not chat", async () => {
    const { user, store } = await renderWithProviders(<ModelSelect />);
    const current = store.getState().config.config;
    store.dispatch(
      updateConfig({
        ...current,
        modelsByRole: { ...current.modelsByRole, chat: [] },
        modelCatalog: [
          {
            title: "cli-deepseek",
            model: "deepseek-chat",
            provider: "deepseek",
            underlyingProviderName: "deepseek",
            apiBase: "https://api.deepseek.com",
            contextLength: 1_000_000,
            roles: ["apply"],
            apiKey: "",
            hasApiKey: true,
          },
        ],
        modelSources: {
          configFile: "/home/u/.tnt/config.yaml",
          settingsFile: "/home/u/.tnt/settings.json",
        },
      } as never),
    );

    await user.click(screen.getByTestId("model-select-button"));
    await user.click(await screen.findByRole("button", { name: "TNT" }));
    expect(
      await screen.findByRole("button", { name: /cli-deepseek/ }),
    ).toBeInTheDocument();
  });

  it("shows a readable hint with the model sources when nothing is configured", async () => {
    const { user } = await renderWithProviders(<ModelSelect />);
    await user.click(screen.getByTestId("model-select-button"));

    expect(
      await screen.findByText("No models configured."),
    ).toBeInTheDocument();
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByText(/config\.yaml/)).toBeInTheDocument();
  });
});
