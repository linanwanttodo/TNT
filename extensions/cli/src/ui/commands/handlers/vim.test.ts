import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  getEditorMode,
  resetEditorModeForTests,
  setEditorMode,
} from "../../../session/editorMode.js";

const writeSettingsValue = vi.fn();
vi.mock("../../../config/settingsFiles.js", () => ({
  getUserSettingsPath: () => "/tmp/settings.json",
  writeSettingsValue: (...args: unknown[]) => writeSettingsValue(...args),
}));

import { handleVim } from "./vim.js";

describe("handleVim", () => {
  beforeEach(() => {
    resetEditorModeForTests();
    setEditorMode("default");
    writeSettingsValue.mockClear();
  });

  afterEach(() => {
    resetEditorModeForTests();
  });

  it("turns vim keys on with a bare /vim and saves the choice", () => {
    const result = handleVim([]);
    expect(getEditorMode()).toBe("vim");
    expect(writeSettingsValue).toHaveBeenCalledWith(
      "/tmp/settings.json",
      "editorMode",
      "vim",
    );
    expect(result.output).toBeDefined();
    expect(result.localOnly).toBe(true);
  });

  it("toggles back off", () => {
    handleVim([]);
    handleVim([]);
    expect(getEditorMode()).toBe("default");
    expect(writeSettingsValue).toHaveBeenLastCalledWith(
      "/tmp/settings.json",
      "editorMode",
      "default",
    );
  });

  it("takes an explicit on and off", () => {
    handleVim(["on"]);
    expect(getEditorMode()).toBe("vim");
    handleVim(["off"]);
    expect(getEditorMode()).toBe("default");
  });

  it("reports an unknown argument without changing the mode", () => {
    const result = handleVim(["maybe"]);
    expect(getEditorMode()).toBe("default");
    expect(result.output).toContain("maybe");
    expect(writeSettingsValue).not.toHaveBeenCalled();
  });
});
