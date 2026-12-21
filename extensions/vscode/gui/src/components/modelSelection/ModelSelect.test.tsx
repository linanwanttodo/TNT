import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { sessionSlice } from "../../redux/slices/sessionSlice";
import { addAndSelectChatModel } from "../../util/test/config";
import { renderWithProviders } from "../../util/test/render";
import ModelSelect from "./ModelSelect";

async function renderWithModel() {
  const rendered = await renderWithProviders(<ModelSelect />);
  addAndSelectChatModel(rendered.store, rendered.ideMessenger, {
    model: "deepseek-flash",
    provider: "deepseek",
    title: "deepseek-flash",
    underlyingProviderName: "deepseek",
    apiBase: "https://api.deepseek.com",
    contextLength: 500_000,
  });
  return rendered;
}

type User = Awaited<ReturnType<typeof renderWithProviders>>["user"];

/** Empty session opens on the kernel level; pick TNT to reach models. */
async function openModelLevel(user: User) {
  await user.click(screen.getByTestId("model-select-button"));
  await user.click(await screen.findByRole("button", { name: /TNT/ }));
}

describe("ModelSelect", () => {
  it("opens on the kernel level for an empty session, uninstalled kernels greyed out", async () => {
    const { user } = await renderWithModel();

    await user.click(screen.getByTestId("model-select-button"));

    expect(await screen.findByText("Kernel")).toBeInTheDocument();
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

  it("shows Auto, MAX Mode (preference-only) and the model endpoint", async () => {
    const { user } = await renderWithModel();
    await openModelLevel(user);

    const auto = await screen.findByLabelText("Auto");
    expect(auto.getAttribute("data-on")).toBe("false");
    const maxMode = screen.getByLabelText("MAX Mode");
    expect(maxMode.getAttribute("data-on")).toBe("false");
    // Native MAX/Fast have no engine consumer yet and must say so.
    expect(screen.getByText("Preference only")).toBeInTheDocument();
    await user.click(maxMode);
    expect(maxMode.getAttribute("data-on")).toBe("true");
    expect(await screen.findByText("API.DEEPSEEK.COM")).toBeInTheDocument();
  });

  it("Edit opens a separate Context/Effort/Options panel, keeping the 128K preset", async () => {
    const { user } = await renderWithModel();
    await openModelLevel(user);

    // No merged side panel before Edit is clicked.
    expect(screen.queryByText("Context")).not.toBeInTheDocument();

    await user.click(
      await screen.findByRole("button", { name: "Edit deepseek-flash" }),
    );

    expect(await screen.findByText("Context")).toBeInTheDocument();
    expect(screen.getByText("Effort")).toBeInTheDocument();
    expect(screen.getByText("Options")).toBeInTheDocument();
    expect(screen.getByLabelText("Fast")).toBeInTheDocument();
    expect(screen.getByText(/Saved as a preference only/)).toBeInTheDocument();

    expect(screen.getByRole("button", { name: "500K" })).toBeInTheDocument();
    const contextItem = screen.getByRole("button", { name: "128K" });
    await user.click(contextItem);
    expect(contextItem.getAttribute("data-active")).toBe("true");
  });

  it("picking an external kernel loads its dynamic models and options", async () => {
    const { user, store } = await renderWithModel();

    await user.click(screen.getByTestId("model-select-button"));
    await user.click(
      await screen.findByRole("button", { name: /Claude Code/ }),
    );

    // Model list comes from the kernel's category=model option, grouped.
    expect(await screen.findByText("Claude")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Sonnet" })).toBeInTheDocument();
    expect(store.getState().session.kernelId).toBe("claude-code");

    await user.click(screen.getByRole("button", { name: "Edit Sonnet" }));
    expect(await screen.findByText("Context")).toBeInTheDocument();
    expect(screen.getByLabelText("Fast")).toBeInTheDocument();
    // External options are real: no preference-only disclaimer.
    expect(screen.queryByText(/Saved as a preference only/)).toBeNull();

    // Switching effort round-trips through acp/setConfigOption.
    await user.click(screen.getByRole("button", { name: "Max" }));
    const effort = store
      .getState()
      .session.acpConfigOptions.find((option) => option.id === "effort");
    expect(effort).toMatchObject({ currentValue: "max" });
  });

  it("has no kernel level once the session has messages", async () => {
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
    expect(screen.queryByText("Kernel")).not.toBeInTheDocument();
    expect(store.getState().session.kernelLocked).toBe(true);
  });
});
