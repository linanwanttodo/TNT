import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("../services/index.js", () => ({
  services: { chatHistory: { name: "cli" } },
}));

import { engineServices, runWithEngineServices } from "./context.js";

describe("engine service context", () => {
  beforeEach(() => vi.clearAllMocks());

  it("exposes the host-provided services inside the run", () => {
    const host = { chatHistory: { name: "host" } } as never;
    const seen = runWithEngineServices(host, () => engineServices());
    expect(seen).toBe(host);
  });

  it("falls back to the CLI services outside a run", () => {
    expect(engineServices().chatHistory).toEqual({ name: "cli" });
  });
});
