import type { ModelConfig } from "@tnt/config-yaml";
import {
  compactionBudgetForWindow,
  splitHistoryAtRetainBudget,
} from "core/compaction/index.js";
import type { ChatHistoryItem } from "core/index.js";
import { getModelContextLimit } from "core/utils/tokenizer.js";
import { describe, expect, it } from "vitest";

const model = {
  provider: "test",
  model: "test-model",
  defaultCompletionOptions: { contextLength: 200_000, maxTokens: 64_000 },
} as unknown as ModelConfig;

const item = (role: string, content: string): ChatHistoryItem =>
  ({ message: { role, content }, contextItems: [] }) as ChatHistoryItem;

/** Roughly `tokens` tokens of filler text. */
const filler = (tokens: number) => "word ".repeat(tokens);

describe("compactionBudgetForWindow", () => {
  it("scales reserve and keep-recent with the real window", () => {
    expect(compactionBudgetForWindow(200_000, {})).toMatchObject({
      reserveTokens: 20_000,
      compactAtTokens: 180_000,
      keepRecentTokens: 20_000,
      retainTokens: 20_000,
    });
    // A 1M window is not compacted at a tenth of itself.
    expect(compactionBudgetForWindow(1_000_000, {}).compactAtTokens).toBe(
      936_000,
    );
    // A 32k window keeps half in reserve and still retains a usable tail.
    expect(compactionBudgetForWindow(32_000, {})).toMatchObject({
      compactAtTokens: 16_000,
      retainTokens: 8_000,
    });
  });

  it("moves the trigger when the configured context window changes", () => {
    const configured = {
      provider: "test",
      model: "test-model",
    } as unknown as ModelConfig;
    const defaultWindow = getModelContextLimit(configured);
    const overrideWindow = getModelContextLimit(configured, {
      contextWindow: 1_000_000,
    });
    expect(compactionBudgetForWindow(defaultWindow, {}).compactAtTokens).toBe(
      180_000,
    );
    expect(compactionBudgetForWindow(overrideWindow, {}).compactAtTokens).toBe(
      936_000,
    );
  });

  it("reads the existing TNT_COMPACT_* ceilings from the environment", () => {
    const budget = compactionBudgetForWindow(200_000, {
      TNT_COMPACT_CEILING: "100000",
      TNT_COMPACT_RETAIN: "5000",
    } as NodeJS.ProcessEnv);
    expect(budget.compactAtTokens).toBe(100_000);
    expect(budget.retainTokens).toBe(5_000);
  });
});

describe("splitHistoryAtRetainBudget", () => {
  it("keeps the newest user instruction verbatim when the last turn alone exceeds retain", () => {
    const instruction = `Do the thing. ${filler(2_000)}`;
    const history = [
      item("system", "system"),
      item("user", filler(2_000)),
      item("assistant", filler(500)),
      item("user", instruction),
      item("assistant", filler(2_000)),
      item("tool", filler(2_000)),
    ];

    const { summaryHistory, retainedHistory } = splitHistoryAtRetainBudget(
      history,
      1_000,
      model,
    );

    // The instruction survives beside the summary, not paraphrased into it.
    expect(retainedHistory).toHaveLength(1);
    expect(retainedHistory[0].message.content).toBe(instruction);
    expect(
      summaryHistory.some((entry) => entry.message.content === instruction),
    ).toBe(false);
    // The cut never lands on a tool result.
    expect(retainedHistory[0].message.role).toBe("user");
  });

  it("does not mistake a hidden reminder for the newest user turn", () => {
    const reminder = {
      ...item("user", "runtime reminder"),
      hidden: true,
    } as ChatHistoryItem;
    const history = [
      item("system", "system"),
      item("user", "old"),
      item("assistant", filler(2_000)),
      item("user", "latest question"),
      item("assistant", filler(2_000)),
      reminder,
    ];

    const { retainedHistory } = splitHistoryAtRetainBudget(history, 1, model);

    expect(retainedHistory).toHaveLength(1);
    expect(retainedHistory[0].message.content).toBe("latest question");
    expect(retainedHistory[0].hidden).not.toBe(true);
  });

  it("retains whole recent turns within the budget", () => {
    const history = [
      item("user", filler(2_000)),
      item("assistant", filler(500)),
      item("user", "latest question"),
      item("assistant", "latest answer"),
    ];

    const { summaryHistory, retainedHistory } = splitHistoryAtRetainBudget(
      history,
      1_000,
      model,
    );

    expect(retainedHistory.map((entry) => entry.message.content)).toEqual([
      "latest question",
      "latest answer",
    ]);
    expect(summaryHistory).toHaveLength(2);
  });
});
