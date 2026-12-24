import { describe, expect, it, vi } from "vitest";

vi.mock("core/config/index.js");
vi.mock("core/services/ModelService.js", () => ({
  ModelService: class {},
}));

import * as config from "core/config/index.js";

describe("probe", () => {
  it("automock keeps the export", () => {
    console.log(
      "AUTOMOCK TYPEOF:",
      typeof (config as any).applyOllamaContextWindow,
    );
    console.log("KEYS:", Object.keys(config).join(","));
    expect(true).toBe(true);
  });
});
