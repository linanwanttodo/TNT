import { afterEach, describe, expect, it } from "vitest";

import type { LLMOptions } from "..";
import { BaseLLM } from ".";
import { findLlmInfo } from "@tnt/llm-info";

import {
  getGlobalContextWindow,
  resolveContextWindowLength,
  setGlobalContextWindow,
} from "./contextWindow";

afterEach(() => {
  setGlobalContextWindow(undefined);
});

describe("resolveContextWindowLength", () => {
  const catalogue = 128_000;

  it("uses the model metadata when nothing overrides it", () => {
    expect(
      resolveContextWindowLength({
        catalogueContextLength: catalogue,
        fallbackTokens: 200_000,
      }),
    ).toBe(catalogue);
  });

  it("lets the global setting override the metadata", () => {
    setGlobalContextWindow(500_000);
    expect(
      resolveContextWindowLength({
        catalogueContextLength: catalogue,
        fallbackTokens: 200_000,
      }),
    ).toBe(500_000);
  });

  it("lets the per-model override win over the global setting", () => {
    setGlobalContextWindow(500_000);
    expect(
      resolveContextWindowLength({
        declaredContextLength: 64_000,
        catalogueContextLength: catalogue,
        fallbackTokens: 200_000,
      }),
    ).toBe(64_000);
  });

  it("falls back when no metadata or override exists", () => {
    expect(resolveContextWindowLength({ fallbackTokens: 200_000 })).toBe(
      200_000,
    );
  });
});

class DummyLLM extends BaseLLM {
  static providerName = "openai";
  static defaultOptions: Partial<LLMOptions> = {
    model: "dummy-model",
    apiBase: "https://api.test-api-dummy.com/v1/",
  };
}

describe("BaseLLM context window", () => {
  it("keeps catalogue metadata and the fallback with no override", () => {
    const llm = new DummyLLM({ model: "dummy-model" });
    expect(llm.contextLength).toBe(200_000);
    expect(new DummyLLM({ model: "claude-sonnet-4-5" }).contextLength).toBe(
      findLlmInfo("claude-sonnet-4-5", "openai")?.contextLength ?? 200_000,
    );
  });

  it("uses the global setting unless the model declares its own window", () => {
    setGlobalContextWindow(600_000);
    expect(getGlobalContextWindow()).toBe(600_000);
    expect(new DummyLLM({ model: "dummy-model" }).contextLength).toBe(600_000);
    expect(
      new DummyLLM({ model: "dummy-model", contextLength: 32_000 })
        .contextLength,
    ).toBe(32_000);
  });
});
