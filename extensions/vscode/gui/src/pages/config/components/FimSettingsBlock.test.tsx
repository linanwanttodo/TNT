import { fireEvent, screen, waitFor } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { MockIdeMessenger } from "../../../context/MockIdeMessenger";
import { renderWithProviders } from "../../../util/test/render";
import { FimSettingsBlock } from "./FimSettingsBlock";

function buildMessenger(initial = {}) {
  const messenger = new MockIdeMessenger();
  let settings = {
    enabled: true,
    modelTitle: "",
    debounceDelayMs: null as number | null,
    maxPromptTokens: null as number | null,
    prefixPercentage: null as number | null,
    ...initial,
  };
  const patches: Record<string, unknown>[] = [];
  messenger.responseHandlers = {
    ...messenger.responseHandlers,
    "fim/getSettings": async () => ({ ...settings }),
    "fim/updateSettings": async (patch) => {
      patches.push(patch as Record<string, unknown>);
      settings = { ...settings, ...patch };
      return { ...settings };
    },
  };
  return { messenger, patches };
}

describe("FimSettingsBlock", () => {
  it("reads host settings and writes toggle, model and delay back", async () => {
    const { messenger, patches } = buildMessenger({
      debounceDelayMs: 200,
      maxPromptTokens: 2048,
    });
    await renderWithProviders(
      <FimSettingsBlock
        modelTitles={["fim-a", "chat-a"]}
        selectedAutocompleteTitle="fim-a"
      />,
      { mockIdeMessenger: messenger },
    );

    const toggle = await screen.findByLabelText("Enable inline completion");
    await waitFor(() => expect(toggle.getAttribute("data-on")).toBe("true"));
    expect(
      (screen.getByLabelText("Trigger delay (ms)") as HTMLInputElement).value,
    ).toBe("200");
    expect(
      (screen.getByLabelText("Context token limit") as HTMLInputElement).value,
    ).toBe("2048");

    fireEvent.click(toggle);
    await waitFor(() => expect(patches).toContainEqual({ enabled: false }));

    fireEvent.change(screen.getByLabelText("Completion model"), {
      target: { value: "chat-a" },
    });
    await waitFor(() =>
      expect(patches).toContainEqual({ modelTitle: "chat-a" }),
    );

    const delay = screen.getByLabelText("Trigger delay (ms)");
    fireEvent.change(delay, { target: { value: "120" } });
    fireEvent.blur(delay);
    await waitFor(() =>
      expect(patches).toContainEqual({ debounceDelayMs: 120 }),
    );
  });

  it("warns explicitly when there is no completion model", async () => {
    const { messenger } = buildMessenger();
    await renderWithProviders(<FimSettingsBlock modelTitles={[]} />, {
      mockIdeMessenger: messenger,
    });
    expect(
      await screen.findByText(/No completion model yet/),
    ).toBeInTheDocument();
  });

  it("shows the configured model title even when it is missing", async () => {
    const { messenger } = buildMessenger({ modelTitle: "gone-model" });
    await renderWithProviders(
      <FimSettingsBlock
        modelTitles={["fim-a"]}
        selectedAutocompleteTitle="fim-a"
      />,
      { mockIdeMessenger: messenger },
    );
    expect(
      (await screen.findAllByText(/gone-model \(not found\)/)).length,
    ).toBeGreaterThan(0);
    expect(
      (screen.getByLabelText("Completion model") as HTMLSelectElement).value,
    ).toBe("gone-model");
  });
});
