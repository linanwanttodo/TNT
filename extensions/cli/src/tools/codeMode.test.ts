import { afterEach, describe, expect, it } from "vitest";

import { CODE_MODE_TOOLS, codeTool, isCodeModeEnabled } from "./codeMode.js";

describe("code mode pilot", () => {
  afterEach(() => {
    delete process.env.TNT_CODE_MODE;
  });

  it("is off by default and env can enable it", () => {
    process.env.TNT_CODE_MODE = "0";
    expect(isCodeModeEnabled()).toBe(false);
    process.env.TNT_CODE_MODE = "1";
    expect(isCodeModeEnabled()).toBe(true);
  });

  it("exposes exactly ten read-only tools", () => {
    expect(CODE_MODE_TOOLS).toHaveLength(10);
    expect(CODE_MODE_TOOLS.every((t) => t.readonly)).toBe(true);
    expect(codeTool.readonly).toBe(true);
  });
});
