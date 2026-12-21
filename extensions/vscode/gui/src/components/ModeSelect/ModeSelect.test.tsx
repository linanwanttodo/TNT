import { fireEvent, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { setLanguage } from "../../i18n";
import { setPermissionMode } from "../../redux/slices/sessionSlice";
import { renderWithProviders } from "../../util/test/render";
import { mockAcpConfigOptions } from "../../context/MockIdeMessenger";
import { sessionSlice } from "../../redux/slices/sessionSlice";
import {
  ModeSelect,
  nextShiftTabMode,
  shouldCycleModeOnShiftTab,
} from "./ModeSelect";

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
  it("uses the external kernel's mode config option when one is active", async () => {
    const { user, store } = await renderWithProviders(<ModeSelect />);
    store.dispatch(
      sessionSlice.actions.setKernelSelection({
        kernelId: "claude-code",
        sessionState: {
          kernelId: "claude-code",
          configOptions: mockAcpConfigOptions(),
          modes: null,
        },
      }),
    );

    await user.click(screen.getByTestId("mode-select-button"));

    const options = await screen.findAllByRole("option");
    expect(options.map((option) => option.textContent?.trim())).toEqual([
      "Default",
      "Plan",
      "Accept edits",
    ]);

    await user.click(screen.getByRole("option", { name: /Plan/ }));
    const modeOption = store
      .getState()
      .session.acpConfigOptions.find((option) => option.category === "mode");
    expect(modeOption).toMatchObject({ currentValue: "plan" });
  });
});

describe("ModeSelect Shift+Tab (external audit #16 I10)", () => {
  it("never cycles into bypassPermissions", () => {
    expect(nextShiftTabMode("default")).toBe("acceptEdits");
    expect(nextShiftTabMode("acceptEdits")).toBe("plan");
    expect(nextShiftTabMode("plan")).toBe("auto");
    // The step that used to land on full access wraps to Manual.
    expect(nextShiftTabMode("auto")).toBe("default");
    expect(nextShiftTabMode("bypassPermissions")).toBe("default");
  });

  it("only owns Shift+Tab from the composer or the mode control", () => {
    const composer = document.createElement("div");
    const modeSelect = document.createElement("div");
    const button = document.createElement("button");
    modeSelect.appendChild(button);
    const input = document.createElement("input");
    const event = {
      key: "Tab",
      shiftKey: true,
      ctrlKey: false,
      metaKey: false,
      altKey: false,
      defaultPrevented: false,
      repeat: false,
    };
    const focus = (activeElement: Element | null) => ({
      activeElement,
      composerElement: composer,
      modeSelectElement: modeSelect,
    });

    expect(shouldCycleModeOnShiftTab(event, focus(composer))).toBe(true);
    expect(shouldCycleModeOnShiftTab(event, focus(button))).toBe(true);
    // A settings/find/rename input keeps its Shift+Tab navigation.
    expect(shouldCycleModeOnShiftTab(event, focus(input))).toBe(false);
    expect(shouldCycleModeOnShiftTab(event, focus(document.body))).toBe(false);
    expect(shouldCycleModeOnShiftTab(event, focus(null))).toBe(false);
    // Already handled, modified, or held-down keys are not ours.
    expect(
      shouldCycleModeOnShiftTab(
        { ...event, defaultPrevented: true },
        focus(composer),
      ),
    ).toBe(false);
    expect(
      shouldCycleModeOnShiftTab({ ...event, ctrlKey: true }, focus(composer)),
    ).toBe(false);
    expect(
      shouldCycleModeOnShiftTab({ ...event, repeat: true }, focus(composer)),
    ).toBe(false);
    // An open dropdown keeps Shift+Tab for its own navigation.
    button.setAttribute("aria-expanded", "true");
    expect(shouldCycleModeOnShiftTab(event, focus(button))).toBe(false);
  });

  it("does not cycle while focus is in another input", async () => {
    const { store } = await renderWithProviders(
      <>
        <ModeSelect />
        <input aria-label="settings field" />
      </>,
    );
    store.dispatch(setPermissionMode("auto"));

    const input = screen.getByLabelText("settings field");
    input.focus();
    fireEvent.keyDown(document, { key: "Tab", shiftKey: true });
    expect(store.getState().session.permissionMode).toBe("auto");

    // From the mode control it cycles, and auto wraps to Manual
    // instead of entering bypassPermissions.
    screen.getByTestId("mode-select-button").focus();
    fireEvent.keyDown(document, { key: "Tab", shiftKey: true });
    expect(store.getState().session.permissionMode).toBe("default");
  });
});
