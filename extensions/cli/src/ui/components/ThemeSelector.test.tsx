import { setLocale } from "core/i18n/index.js";
import { writeSettingsValue } from "core/settings/settingsFiles.js";
import { render } from "ink-testing-library";
import React from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { pressUntilMet, until } from "../../../test-utils/renderPress.js";
import { symbols } from "../symbols.js";
import { getTheme } from "../theme/tokens.js";

import {
  persistThemeChoice,
  readPersistedTheme,
  ThemeSelector,
  themeOfChoice,
} from "./ThemeSelector.js";

vi.mock("core/settings/settingsFiles.js", () => ({
  getUserSettingsPath: () => "/tmp/tnt-theme-test/settings.json",
  readSettingsString: vi.fn(() => undefined),
  writeSettingsValue: vi.fn(),
}));

const mockedWrite = vi.mocked(writeSettingsValue);

beforeEach(() => {
  mockedWrite.mockClear();
  setLocale("en");
});

function selectorFrame(
  callbacks: {
    onPreview?: (name: any) => void;
    onSelect?: (name: any) => void;
    onCancel?: () => void;
  } = {},
): string {
  const tree = render(
    <ThemeSelector
      onPreview={callbacks.onPreview ?? (() => {})}
      onSelect={callbacks.onSelect ?? (() => {})}
      onCancel={callbacks.onCancel ?? (() => {})}
    />,
  );
  const frame = tree.lastFrame() ?? "";
  tree.unmount();
  return frame;
}

describe("ThemeSelector", () => {
  it("lists Claude Code's theme options with the picker hint", () => {
    const frame = selectorFrame();

    expect(frame).toContain("Theme");
    expect(frame).toContain("Auto (match terminal)");
    expect(frame).toContain("Dark mode");
    expect(frame).toContain("Dark mode (colorblind-friendly)");
    expect(frame).toContain("Dark mode (ANSI colors only)");
    expect(frame).toContain("New custom theme");
    expect(frame).toContain("Enter to select");
  });

  it("previews on navigation and commits on Enter", async () => {
    const previews: string[] = [];
    const selections: string[] = [];

    const tree = render(
      <ThemeSelector
        onPreview={(name) => previews.push(name)}
        onSelect={(name) => selections.push(name)}
        onCancel={() => {}}
      />,
    );

    // Down twice: dark -> light preview, then Enter commits. Each key is
    // waited for by its effect: a fixed sleep lost a keystroke on the Windows
    // lane and read as a selector that does not navigate.
    await pressUntilMet(tree, "\u001b[B", () => previews.includes("dark"));
    await pressUntilMet(tree, "\u001b[B", () => previews.includes("light"));
    // The preview fires from the navigation callback, before React commits the
    // index the Enter handler reads. Wait for the frame to mark Light, not for
    // a fixed sleep: under load the commit can outlast any pause chosen here.
    const lightSelected = (): boolean =>
      (tree.lastFrame() ?? "")
        .split("\n")
        .some(
          (line) =>
            line.includes(symbols().selected) && line.includes("Light mode"),
        );
    await until(lightSelected);
    expect(lightSelected()).toBe(true);
    await pressUntilMet(tree, "\r", () => selections.length > 0);
    tree.unmount();

    expect(previews).toContain("dark");
    expect(previews).toContain("light");
    expect(selections).toEqual(["light"]);
  });
});

describe("persistThemeChoice / readPersistedTheme", () => {
  it("writes the choice to the user settings file under ui.theme", () => {
    persistThemeChoice("dark-colorblind");
    expect(mockedWrite).toHaveBeenCalledWith(
      "/tmp/tnt-theme-test/settings.json",
      "ui.theme",
      "dark-colorblind",
    );
  });

  it("readPersistedTheme reports nothing to persist yet", () => {
    expect(readPersistedTheme()).toBeUndefined();
  });
});

describe("themeOfChoice", () => {
  it("resolves named choices directly", () => {
    expect(themeOfChoice("dark-colorblind", true)).toBe(
      getTheme("dark-colorblind"),
    );
    expect(themeOfChoice("light-ansi", true)).toBe(getTheme("light-ansi"));
    expect(themeOfChoice("dark", false)).toBe(getTheme("dark"));
  });

  it("resolves auto through the detected appearance", () => {
    expect(themeOfChoice("auto", false)).toBe(getTheme("light"));
    expect(themeOfChoice("auto", true)).toBe(getTheme("dark"));
    expect(themeOfChoice("auto", undefined)).toBe(getTheme("dark"));
  });
});
