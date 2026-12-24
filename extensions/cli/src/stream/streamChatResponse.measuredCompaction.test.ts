import type { ChatHistoryItem } from "core/index.js";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { currentPromptCacheKey } from "core/cache/promptCacheKey.js";
import {
  clearMeasuredRequests,
  recordMeasuredRequest,
} from "core/compaction/measuredContext.js";

import { handleAutoCompaction } from "core/stream/streamChatResponse.autoCompaction.js";

vi.mock("core/cache/promptCacheKey.js", () => ({
  currentPromptCacheKey: vi.fn(() => "prefix-a"),
}));

vi.mock("core/session/index.js", () => ({
  getCurrentSession: vi.fn(() => ({ sessionId: "s-1", history: [] })),
  getCurrentSessionId: vi.fn(() => "s-1"),
  getSessionHistoryGeneration: vi.fn(() => 0),
  replaceSessionHistoryIfGeneration: vi.fn(() => true),
}));

const decide = vi.hoisted(() => vi.fn(() => false));

vi.mock("core/compaction/index.js", () => ({
  compactChatHistory: vi.fn(),
  compactionUsage: vi.fn(() => ({
    inputTokens: 0,
    compactAtTokens: 1000,
    contextLimit: 10_000,
  })),
  findCompactionIndex: vi.fn(() => null),
  getAutoCompactMessage: vi.fn(() => "compacting"),
  shouldAutoCompact: decide,
}));

vi.mock("core/hooks/fireHook.js", () => ({
  firePreCompact: vi.fn(async () => ({ blocked: false, results: [] })),
}));

const model = {
  provider: "openai",
  model: "gpt-4",
  defaultCompletionOptions: { contextLength: 10_000, maxTokens: 1_000 },
} as never;

const chatHistory: ChatHistoryItem[] = [
  { message: { role: "user", content: "hello" }, contextItems: [] },
];

const measured = {
  promptTokens: 200,
  historyLength: 1,
  prefixKey: "prefix-a",
};

describe("the measurement handed to the compaction decision", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    decide.mockReturnValue(false);
    clearMeasuredRequests();
    (currentPromptCacheKey as ReturnType<typeof vi.fn>).mockReturnValue(
      "prefix-a",
    );
  });

  it("carries the measurement taken under the prefix in use", async () => {
    recordMeasuredRequest("prefix-a", measured);

    await handleAutoCompaction(chatHistory, model, {} as never);

    expect(decide).toHaveBeenCalledWith(expect.objectContaining({ measured }));
  });

  it("carries nothing once the prefix has moved", async () => {
    recordMeasuredRequest("prefix-a", measured);
    (currentPromptCacheKey as ReturnType<typeof vi.fn>).mockReturnValue(
      "prefix-b",
    );

    await handleAutoCompaction(chatHistory, model, {} as never);

    expect(decide).toHaveBeenCalledWith(
      expect.objectContaining({
        measured: undefined,
        prefixKey: "prefix-b",
      }),
    );
  });
});
