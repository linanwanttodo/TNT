import type { ModelConfig } from "@tnt/config-yaml";
import type { ChatHistoryItem } from "core/index.js";
import { describe, expect, it } from "vitest";

import {
  MIN_VIABLE_OUTPUT_TOKENS,
  pruneHistoryToContextLimit,
} from "core/stream/requestPreparation.js";

const model = {
  name: "test-model",
  model: "test",
  provider: "openai",
  defaultCompletionOptions: { contextLength: 10_000, maxTokens: 4_096 },
} as unknown as ModelConfig;

const item = (role: string, tokens: number): ChatHistoryItem =>
  ({
    message: { role, content: "word ".repeat(tokens) },
    contextItems: [],
  }) as ChatHistoryItem;

/**
 * A request squeezed to a handful of output tokens can only truncate, and
 * presenting that truncation as a finished round is a false completion.
 * Pruning (after compaction had its chance) restores a viable output
 * budget, or the request fails loudly instead of being sent.
 */
describe("pruneHistoryToContextLimit output floor", () => {
  it("prunes old turns to restore a viable output budget", () => {
    const history = [
      item("user", 4_500),
      item("assistant", 100),
      item("user", 4_500),
      item("assistant", 100),
      item("user", 100),
    ];
    const { maxTokens, prunedTurns } = pruneHistoryToContextLimit({
      chatHistory: history,
      model,
      systemMessage: "",
      systemMessageUpdates: [],
    });
    expect(prunedTurns).toBeGreaterThan(0);
    expect(maxTokens).toBeGreaterThanOrEqual(MIN_VIABLE_OUTPUT_TOKENS);
  });

  it("fails loudly when even pruning cannot free the floor", () => {
    // The newest instruction alone fills the window and is never pruned.
    const history = [item("user", 9_500)];
    expect(() =>
      pruneHistoryToContextLimit({
        chatHistory: history,
        model,
        systemMessage: "",
        systemMessageUpdates: [],
      }),
    ).toThrow(/below the 1024-token minimum/);
  });
});
