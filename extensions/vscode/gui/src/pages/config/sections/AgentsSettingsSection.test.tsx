import { fireEvent, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../../util/test/render";
import { getLocalStorage } from "../../../util/localStorage";
import { AgentsSettingsSection } from "./AgentsSettingsSection";

describe("AgentsSettingsSection", () => {
  it("renders the three groups from the reference design", async () => {
    await renderWithProviders(<AgentsSettingsSection />);

    expect(screen.getByText("Conversation")).toBeInTheDocument();
    expect(screen.getByText("Third-Party Imports")).toBeInTheDocument();
    expect(screen.getByText("Context and Tools")).toBeInTheDocument();
  });

  it("persists agent preferences locally", async () => {
    await renderWithProviders(<AgentsSettingsSection />);

    expect(
      screen.getByLabelText("Agent Autocomplete").getAttribute("data-on"),
    ).toBe("true");

    fireEvent.click(screen.getByLabelText("Agent Autocomplete"));

    expect(
      screen.getByLabelText("Agent Autocomplete").getAttribute("data-on"),
    ).toBe("false");
    expect(getLocalStorage("agentSettingsPrefs")?.agentAutocomplete).toBe(
      false,
    );
  });

  it("writes code block word wrap through the shared config", async () => {
    const { ideMessenger } = await renderWithProviders(
      <AgentsSettingsSection />,
    );
    const postSpy = vi.spyOn(ideMessenger, "post");

    fireEvent.click(screen.getByLabelText("Code Block Word Wrap"));

    expect(postSpy).toHaveBeenCalledWith(
      "config/updateSharedConfig",
      expect.objectContaining({ codeWrap: true }),
    );
  });
});
