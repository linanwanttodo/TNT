import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  isLatexMathEnabled,
  resetLatexMathForTests,
  setLatexMathEnabled,
} from "../../latexMode.js";

const writeSettingsValue = vi.fn();
vi.mock("../../../config/settingsFiles.js", () => ({
  getUserSettingsPath: () => "/tmp/settings.json",
  readSettingsString: () => undefined,
  writeSettingsValue: (...args: unknown[]) => writeSettingsValue(...args),
}));

import { handleLatex } from "./latex.js";

describe("handleLatex", () => {
  beforeEach(() => {
    resetLatexMathForTests();
    setLatexMathEnabled(true);
    writeSettingsValue.mockClear();
  });

  afterEach(() => {
    resetLatexMathForTests();
  });

  it("turns rendering off with a bare /latex and saves the choice", () => {
    const result = handleLatex([]);
    expect(isLatexMathEnabled()).toBe(false);
    expect(writeSettingsValue).toHaveBeenCalledWith(
      "/tmp/settings.json",
      "latexMath",
      "off",
    );
    expect(result.output).toBeDefined();
    expect(result.localOnly).toBe(true);
  });

  it("toggles back on", () => {
    handleLatex([]);
    handleLatex([]);
    expect(isLatexMathEnabled()).toBe(true);
    expect(writeSettingsValue).toHaveBeenLastCalledWith(
      "/tmp/settings.json",
      "latexMath",
      "on",
    );
  });

  it("takes an explicit on and off", () => {
    handleLatex(["off"]);
    expect(isLatexMathEnabled()).toBe(false);
    handleLatex(["on"]);
    expect(isLatexMathEnabled()).toBe(true);
  });

  it("reports an unknown argument without changing the mode", () => {
    const result = handleLatex(["maybe"]);
    expect(isLatexMathEnabled()).toBe(true);
    expect(writeSettingsValue).not.toHaveBeenCalled();
    expect(result.output).toBeDefined();
    expect(result.localOnly).toBe(true);
  });
});
