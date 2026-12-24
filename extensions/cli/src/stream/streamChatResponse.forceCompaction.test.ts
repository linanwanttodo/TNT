import type { ChatHistoryItem } from "core/index.js";
import { convertToUnifiedHistory } from "core/util/messageConversion.js";
import { beforeEach, describe, expect, it, vi } from "vitest";

const mockSessionState = vi.hoisted(() => ({
  generation: 0,
  session: { sessionId: "force-session", history: [] as any[] },
}));

import { handleAutoCompaction } from "core/stream/streamChatResponse.autoCompaction.js";

vi.mock("core/compaction/index.js", () => ({
  compactChatHistory: vi.fn(),
  findCompactionIndex: vi.fn(() => null),
  shouldAutoCompact: vi.fn(() => true),
  getAutoCompactMessage: vi.fn(() => "Auto-compacting..."),
}));

vi.mock("core/session/index.js", () => ({
  getCurrentSession: vi.fn(() => mockSessionState.session),
  getSessionHistoryGeneration: vi.fn(() => mockSessionState.generation),
  replaceSessionHistoryIfGeneration: vi.fn((expectedGeneration, history) => {
    if (mockSessionState.generation !== expectedGeneration) {
      return false;
    }
    mockSessionState.session.history = history;
    mockSessionState.generation++;
    return true;
  }),
}));

vi.mock("core/utils/tokenizer.js", () => ({
  countChatHistoryItemTokens: vi.fn(() => 100),
  countToolDefinitionTokens: vi.fn(() => 50),
  getModelContextLimit: vi.fn(() => 8192),
}));

vi.mock("core/utils/formatError.js", () => ({
  formatError: vi.fn((error) => error.message || String(error)),
}));

vi.mock("core/util/log.js", () => ({
  logger: { info: vi.fn(), debug: vi.fn(), error: vi.fn(), warn: vi.fn() },
}));

vi.mock("../services/index.js", () => ({
  services: {
    systemMessage: {
      getSystemMessage: vi.fn(() => Promise.resolve("System message")),
    },
    toolPermissions: {
      getState: vi.fn(() => ({ currentMode: "enabled" })),
    },
  },
}));

vi.mock("core/cache/promptCacheKey.js", () => ({
  currentPromptCacheKey: vi.fn(() => undefined),
}));

vi.mock("core/hooks/fireHook.js", () => ({
  firePreCompact: async () => ({ blocked: false, results: [] }),
}));

const mockModel = {
  provider: "openai",
  name: "gpt-4",
  model: "gpt-4",
  defaultCompletionOptions: { contextLength: 200_000, maxTokens: 4096 },
} as any;

const history: ChatHistoryItem[] = convertToUnifiedHistory([
  { role: "user", content: "Hello" },
  { role: "assistant", content: "Hi there!" },
]);

/**
 * The breaker stops auto-compaction after repeated failures, but a force -
 * the provider refused the request for length - is evidence the estimate
 * cannot see. It earns exactly one attempt past the breaker; a second
 * force would just pay for the same failure every round.
 */
describe("forced compaction past the breaker", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockSessionState.generation = 0;
    // A fresh session object: breaker state is keyed by session identity.
    mockSessionState.session = { sessionId: "force-session", history: [] };
  });

  it("allows one forced attempt after the breaker trips, then refuses", async () => {
    const { compactChatHistory } = await import("core/compaction/index.js");
    vi.mocked(compactChatHistory).mockRejectedValue(
      new Error("summary refused"),
    );

    // Three failures trip the breaker.
    for (let i = 0; i < 3; i++) {
      await handleAutoCompaction(history, mockModel, {} as any, {
        force: true,
        systemMessage: "System message",
      });
    }
    expect(compactChatHistory).toHaveBeenCalledTimes(3);

    // Ordinary auto-compaction is now refused even over threshold.
    await handleAutoCompaction(history, mockModel, {} as any, {
      systemMessage: "System message",
    });
    expect(compactChatHistory).toHaveBeenCalledTimes(3);

    // One force bypasses the breaker.
    await handleAutoCompaction(history, mockModel, {} as any, {
      force: true,
      systemMessage: "System message",
    });
    expect(compactChatHistory).toHaveBeenCalledTimes(4);

    // The bypass is spent: a second force does not summarize again.
    await handleAutoCompaction(history, mockModel, {} as any, {
      force: true,
      systemMessage: "System message",
    });
    expect(compactChatHistory).toHaveBeenCalledTimes(4);
  });
});
