import { fireEvent, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../../util/test/render";
import { setSettingsMirror } from "../../../util/settingsMirror";
import { setLanguage } from "../../../i18n";
import { AdvisorSettingsBlock } from "./AdvisorSettingsBlock";

describe("AdvisorSettingsBlock", () => {
  beforeEach(() => {
    setLanguage("en");
    setSettingsMirror({}, [], {}, [], []);
  });

  it("writes the chosen mode through the unified settings channel", async () => {
    const { ideMessenger } = await renderWithProviders(
      <AdvisorSettingsBlock modelTitles={["chat-a", "strong"]} />,
    );
    const request = vi.spyOn(ideMessenger, "request").mockResolvedValue({
      status: "success",
      content: {
        settings: { advisor: { mode: "session" } },
        sources: {},
        layers: [],
      },
    } as never);

    fireEvent.change(screen.getByLabelText("Advisor mode"), {
      target: { value: "session" },
    });

    await waitFor(() =>
      expect(request).toHaveBeenCalledWith("settings/update", {
        key: "advisor.mode",
        value: "session",
        layer: "user",
      }),
    );
  });

  it("shows the named model selector only in model mode and writes the model", async () => {
    setSettingsMirror(
      { advisor: { mode: "model", model: "strong" } },
      [],
      {},
      [],
      [],
    );
    const { ideMessenger } = await renderWithProviders(
      <AdvisorSettingsBlock modelTitles={["chat-a", "strong"]} />,
    );
    const request = vi.spyOn(ideMessenger, "request").mockResolvedValue({
      status: "success",
      content: {
        settings: { advisor: { mode: "model", model: "chat-a" } },
        sources: {},
        layers: [],
      },
    } as never);

    const select = screen.getByLabelText("Reviewer model") as HTMLSelectElement;
    expect(select.value).toBe("strong");

    fireEvent.change(select, { target: { value: "chat-a" } });
    await waitFor(() =>
      expect(request).toHaveBeenCalledWith("settings/update", {
        key: "advisor.model",
        value: "chat-a",
        layer: "user",
      }),
    );
  });

  it("hides the model selector outside model mode", async () => {
    setSettingsMirror({ advisor: { mode: "agent" } }, [], {}, [], []);
    await renderWithProviders(<AdvisorSettingsBlock modelTitles={[]} />);
    expect(screen.queryByLabelText("Reviewer model")).toBeNull();
  });

  it("explains an empty model list in model mode", async () => {
    setSettingsMirror({ advisor: { mode: "model" } }, [], {}, [], []);
    await renderWithProviders(<AdvisorSettingsBlock modelTitles={[]} />);
    expect(screen.getByText(/No configured models yet/)).toBeTruthy();
  });
});
