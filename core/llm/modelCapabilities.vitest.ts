import { describe, expect, it } from "vitest";

import {
  DEFAULT_CONTEXT_LENGTH,
  DEFAULT_OLLAMA_CONTEXT_LENGTH,
  DEFAULT_PRUNING_LENGTH,
  defaultMaxOutputTokens,
  resolveModelCapabilities,
} from "./constants.js";
import { toChatBody } from "./openaiTypeConverters.js";

describe("unknown-model defaults", () => {
  it("uses one shared window for core, pruning and the CLI", () => {
    expect(DEFAULT_CONTEXT_LENGTH).toBe(200_000);
    expect(DEFAULT_PRUNING_LENGTH).toBe(DEFAULT_CONTEXT_LENGTH);
    expect(DEFAULT_OLLAMA_CONTEXT_LENGTH).toBe(8192);
  });

  it("gives an unknown model a usable window and output, not an error", () => {
    expect(
      resolveModelCapabilities({ provider: "acme", model: "acme-ultra-1" }),
    ).toEqual({
      contextLength: 200_000,
      maxOutputTokens: 100_000,
      contextLengthKnown: false,
      maxOutputTokensKnown: false,
    });
  });

  it("scales the unknown output default with the window, capped at 128k", () => {
    expect(defaultMaxOutputTokens(200_000)).toBe(100_000);
    expect(defaultMaxOutputTokens(1_000_000)).toBe(128_000);
    expect(defaultMaxOutputTokens(8192)).toBe(4096);
    expect(defaultMaxOutputTokens(0)).toBe(128_000);
  });

  it("keeps the Ollama floor, configurable in settings", () => {
    expect(
      resolveModelCapabilities({ provider: "ollama", model: "qwen3:8b" })
        .contextLength,
    ).toBe(8192);
    expect(
      resolveModelCapabilities({
        provider: "ollama",
        model: "qwen3:8b",
        ollamaContextLength: 32_768,
      }).contextLength,
    ).toBe(32_768);
  });

  it("honors a settings default window for unknown models", () => {
    expect(
      resolveModelCapabilities({
        provider: "acme",
        model: "acme-ultra-1",
        defaultContextLength: 500_000,
      }).contextLength,
    ).toBe(500_000);
  });
});

describe("catalogue capabilities", () => {
  it("declares DeepSeek at 1M context and 384K output", () => {
    for (const model of ["deepseek-chat", "deepseek-reasoner"]) {
      expect(
        resolveModelCapabilities({ provider: "deepseek", model }),
      ).toMatchObject({
        contextLength: 1_000_000,
        maxOutputTokens: 393_216,
        contextLengthKnown: true,
        maxOutputTokensKnown: true,
      });
    }
  });

  it("does not invent numbers for an unknown Kimi model", () => {
    const known = resolveModelCapabilities({
      provider: "moonshot",
      model: "kimi-k2.5",
    });
    expect(known.contextLength).toBe(200_000);
    expect(known.maxOutputTokensKnown).toBe(false);

    const unknown = resolveModelCapabilities({
      provider: "moonshot",
      model: "kimi-k9-ultra",
    });
    expect(unknown.contextLength).toBe(DEFAULT_CONTEXT_LENGTH);
    expect(unknown.contextLengthKnown).toBe(false);
  });

  it("lets the user's model config win over the catalogue", () => {
    expect(
      resolveModelCapabilities({
        provider: "deepseek",
        model: "deepseek-chat",
        contextLength: 128_000,
        maxTokens: 8192,
      }),
    ).toMatchObject({ contextLength: 128_000, maxOutputTokens: 8192 });
  });

  it("ignores non-positive configured values instead of wedging", () => {
    expect(
      resolveModelCapabilities({
        provider: "acme",
        model: "acme-ultra-1",
        contextLength: 0,
        maxTokens: -1,
      }),
    ).toMatchObject({ contextLength: 200_000, maxOutputTokens: 100_000 });
  });
});

describe("reasoning effort passthrough", () => {
  const body = (effort: string) =>
    toChatBody(
      [{ role: "user", content: "hi" } as never],
      { model: "acme-ultra-1", reasoningEffort: effort as never },
      { includeReasoningEffortField: true },
    ) as unknown as Record<string, unknown>;

  it("passes known and unknown levels verbatim", () => {
    for (const effort of ["minimal", "off", "xhigh", "max", "ultra-deep"]) {
      expect(body(effort).reasoning_effort).toBe(effort);
    }
  });

  it("omits the field when the caller does not opt in", () => {
    const params = toChatBody(
      [{ role: "user", content: "hi" } as never],
      { model: "acme-ultra-1", reasoningEffort: "high" as never },
      {},
    ) as unknown as Record<string, unknown>;
    expect(params.reasoning_effort).toBeUndefined();
  });
});
