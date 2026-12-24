import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const readSettingsString = vi.fn();
vi.mock("core/settings/settingsFiles.js", () => ({
  readSettingsString: (key: string) => readSettingsString(key),
}));

import {
  isLatexMathEnabled,
  parseLatexMode,
  resetLatexMathForTests,
  setLatexMathEnabled,
} from "./latexMode.js";

describe("latexMode", () => {
  beforeEach(() => {
    resetLatexMathForTests();
    readSettingsString.mockReset();
  });

  afterEach(() => {
    resetLatexMathForTests();
  });

  it("is on when no setting has ever been saved", () => {
    readSettingsString.mockReturnValue(undefined);
    expect(isLatexMathEnabled()).toBe(true);
  });

  it("reads a saved off", () => {
    readSettingsString.mockReturnValue("off");
    expect(isLatexMathEnabled()).toBe(false);
  });

  it("reads a saved on", () => {
    readSettingsString.mockReturnValue("on");
    expect(isLatexMathEnabled()).toBe(true);
  });

  it("asks settings once per process", () => {
    readSettingsString.mockReturnValue("off");
    isLatexMathEnabled();
    isLatexMathEnabled();
    expect(readSettingsString).toHaveBeenCalledTimes(1);
    expect(readSettingsString).toHaveBeenCalledWith("latexMath");
  });

  it("keeps the live value until it is reset", () => {
    readSettingsString.mockReturnValue("on");
    setLatexMathEnabled(false);
    expect(isLatexMathEnabled()).toBe(false);
    resetLatexMathForTests();
    expect(isLatexMathEnabled()).toBe(true);
  });

  it("accepts the words a reader would type", () => {
    for (const value of ["on", "ON", " true ", "enabled"]) {
      expect(parseLatexMode(value), value).toBe(true);
    }
    for (const value of ["off", "Off", "false", "disabled"]) {
      expect(parseLatexMode(value), value).toBe(false);
    }
    expect(parseLatexMode("maybe")).toBeUndefined();
  });
});
