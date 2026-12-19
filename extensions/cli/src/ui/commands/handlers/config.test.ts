import { describe, expect, it, vi } from "vitest";

import { handleConfig } from "./config.js";

describe("handleConfig", () => {
  it("opens the panel with no args, text form otherwise", () => {
    const ports = {
      load: () => ({ settings: { language: "en" }, sources: {} }),
      write: vi.fn(),
    };
    expect(handleConfig([], ports)).toEqual({ openConfigSelector: true });
    const listed = handleConfig(["list"], ports);
    expect(listed.localOnly).toBe(true);
    expect(listed.output).toContain("language = en");
  });
});
