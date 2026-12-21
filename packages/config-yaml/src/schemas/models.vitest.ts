import { describe, expect, it } from "vitest";

import { completionOptionsSchema, modelSchema } from "./models.js";

describe("reasoningEffort schema", () => {
  it("accepts any non-empty effort level, known or not", () => {
    for (const effort of [
      "minimal",
      "low",
      "medium",
      "high",
      "xhigh",
      "max",
      "off",
      "ultra-deep",
    ]) {
      expect(
        completionOptionsSchema.parse({ reasoningEffort: effort })
          .reasoningEffort,
      ).toBe(effort);
    }
  });

  it("rejects an empty effort level", () => {
    expect(() =>
      completionOptionsSchema.parse({ reasoningEffort: "  " }),
    ).toThrow();
  });
});

describe("model roles", () => {
  it("accepts the title and classify routing roles", () => {
    const model = modelSchema.parse({
      name: "Cheap model",
      provider: "openai",
      model: "cheap-1",
      roles: ["summarize", "title", "classify"],
    });
    expect(model.roles).toEqual(["summarize", "title", "classify"]);
  });
});

describe("model capability fields", () => {
  it("accepts model-level contextLength and maxTokens for unknown models", () => {
    const model = modelSchema.parse({
      name: "Acme Ultra",
      provider: "openai",
      model: "acme-ultra-1",
      contextLength: 500_000,
      maxTokens: 64_000,
      defaultCompletionOptions: { reasoningEffort: "ultra-deep" },
    });
    expect(model.contextLength).toBe(500_000);
    expect(model.maxTokens).toBe(64_000);
  });
});
