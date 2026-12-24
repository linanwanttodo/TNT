import type { ChatHistoryItem } from "core/index.js";
import { convertToUnifiedHistory } from "core/util/messageConversion.js";
import { beforeEach, describe, expect, it, vi } from "vitest";

const mockSessionState = vi.hoisted(() => ({
  generation: 0,
  session: { sessionId: "test-session", history: [] as any[] },
}));

import { handleAutoCompaction } from "core/stream/streamChatResponse.autoCompaction.js";

// Mock dependencies
vi.mock("core/compaction/index.js", () => ({
  compactChatHistory: vi.fn(),
  compactionUsage: vi.fn(() => ({
    inputTokens: 0,
    compactAtTokens: 1000,
    contextLimit: 8192,
  })),
  findCompactionIndex: vi.fn(() => null),
  shouldAutoCompact: vi.fn(),
  getAutoCompactMessage: vi.fn(),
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
  createSession: vi.fn((history) => ({
    sessionId: "test",
    title: "Test",
    workspaceDirectory: "/test",
    history,
  })),
  saveSession: vi.fn(),
  updateSessionHistory: vi.fn(),
  trackSessionUsage: vi.fn(),
}));

vi.mock("core/utils/tokenizer.js", () => ({
  countChatHistoryItemTokens: vi.fn(() => 100), // Mock return value
  getModelContextLimit: vi.fn(() => 8192),
}));

vi.mock("core/utils/formatError.js", () => ({
  formatError: vi.fn((error) => error.message || String(error)),
}));

vi.mock("core/util/log.js", () => ({
  logger: {
    info: vi.fn(),
    debug: vi.fn(),
    error: vi.fn(),
    warn: vi.fn(),
  },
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
  // No prefix in this harness: the measurement the loop looks up has to come
  // out undefined for the expectations below to mean anything.
  currentPromptCacheKey: vi.fn(() => undefined),
}));

vi.mock("os", async (importOriginal) => {
  const actual = (await importOriginal()) as object;
  return {
    ...actual,
    homedir: vi.fn(() => "/home/test"),
  };
});

const mockHooks = vi.hoisted(() => ({
  calls: [] as string[],
  result: { blocked: false, results: [] } as Record<string, unknown>,
}));

vi.mock("core/hooks/fireHook.js", () => ({
  firePreCompact: async (trigger: string) => {
    mockHooks.calls.push(`preCompact:${trigger}`);
    return { blocked: false, results: [], ...mockHooks.result };
  },
}));

describe("handleAutoCompaction", () => {
  const mockModel = {
    provider: "openai",
    name: "gpt-4",
    model: "gpt-4",
    defaultCompletionOptions: {
      contextLength: 8192,
      maxTokens: 2048,
    },
  } as any;

  const mockLlmApi = {} as any;
  const mockChatHistory: ChatHistoryItem[] = convertToUnifiedHistory([
    { role: "system", content: "You are a helpful assistant." },
    { role: "user", content: "Hello" },
    { role: "assistant", content: "Hi there!" },
  ]);

  beforeEach(() => {
    vi.clearAllMocks();
    mockSessionState.generation = 0;
    mockSessionState.session = { sessionId: "test-session", history: [] };
  });

  it("should return original history when auto-compaction is not needed", async () => {
    const { shouldAutoCompact } = await import("core/compaction/index.js");
    const mockedShouldAutoCompact = shouldAutoCompact as any;
    mockedShouldAutoCompact.mockReturnValue(false);

    const result = await handleAutoCompaction(
      mockChatHistory,
      mockModel,
      mockLlmApi,
      {},
    );

    expect(result).toEqual({
      chatHistory: mockChatHistory,
      compactionIndex: null,
      wasCompacted: false,
      summarized: false,
    });

    expect(shouldAutoCompact).toHaveBeenCalledWith({
      chatHistory: mockChatHistory,
      model: mockModel,
      systemMessage: undefined,
      tools: undefined,
      // This harness never measured a request under a cache prefix, so the
      // decision is handed nothing to trust and has to count.
      measured: undefined,
      prefixKey: undefined,
    });
  });

  it("leaves cached history untouched when the window is comfortable", async () => {
    // Rewriting old tool results mid-conversation invalidates the provider's
    // prompt cache, so a conversation with plenty of room must be returned
    // exactly as it arrived.
    const { shouldAutoCompact } = await import("core/compaction/index.js");
    const { replaceSessionHistoryIfGeneration } =
      await import("core/session/index.js");
    vi.mocked(shouldAutoCompact).mockReturnValue(false);

    const body = "0123456789abcdef".repeat(400);
    const history: ChatHistoryItem[] = Array.from({ length: 6 }, (_, index) => {
      const id = `call-${index}`;
      return {
        message: { role: "assistant", content: "" },
        contextItems: [],
        toolCallStates: [
          {
            toolCallId: id,
            toolCall: {
              id,
              type: "function",
              function: { name: "read_file", arguments: "{}" },
            },
            status: "done",
            parsedArgs: {},
            output: [
              {
                content: body,
                name: "Tool Result: read_file",
                description: "Tool execution result",
              },
            ],
          },
        ],
      };
    });

    const result = await handleAutoCompaction(
      history,
      mockModel,
      mockLlmApi,
      {},
    );

    expect(result.chatHistory).toBe(history);
    expect(result.wasCompacted).toBe(false);
    expect(result.chatHistory[0].toolCallStates?.[0].output?.[0].content).toBe(
      body,
    );
    expect(replaceSessionHistoryIfGeneration).not.toHaveBeenCalled();
  });

  it("compacts when the caller forces it, without consulting the threshold", async () => {
    const { compactChatHistory, getAutoCompactMessage, shouldAutoCompact } =
      await import("core/compaction/index.js");

    vi.mocked(shouldAutoCompact).mockReturnValue(false);
    vi.mocked(getAutoCompactMessage).mockReturnValue("Compacting...");
    vi.mocked(compactChatHistory).mockResolvedValue({
      compactedHistory: convertToUnifiedHistory([
        { role: "system", content: "[COMPACTED HISTORY]" },
      ]),
      compactionIndex: 0,
      compactionContent: "[COMPACTED HISTORY]",
    } as any);

    const result = await handleAutoCompaction(
      mockChatHistory,
      mockModel,
      mockLlmApi,
      { force: true },
    );

    // The provider refusing for length is the evidence; the local estimate that
    // said it fit is what is being overridden. The forced decision never
    // asked the threshold: every threshold call this mock saw was the
    // post-compaction progress check, which reads the compacted history.
    expect(result.wasCompacted).toBe(true);
    expect(compactChatHistory).toHaveBeenCalled();
    expect(shouldAutoCompact).not.toHaveBeenCalledWith(
      expect.objectContaining({ chatHistory: mockChatHistory }),
    );
  });

  it("should perform auto-compaction when context limit is approaching", async () => {
    const { compactChatHistory, shouldAutoCompact, getAutoCompactMessage } =
      await import("core/compaction/index.js");
    const { replaceSessionHistoryIfGeneration } =
      await import("core/session/index.js");

    vi.mocked(shouldAutoCompact).mockReturnValue(true);
    vi.mocked(getAutoCompactMessage).mockReturnValue("Auto-compacting...");

    const mockCompactionResult = {
      compactedHistory: convertToUnifiedHistory([
        {
          role: "system",
          content: "You are a helpful assistant.",
        },
        {
          role: "assistant",
          content: "[COMPACTED HISTORY]\nConversation summary...",
        },
      ]),
      compactionIndex: 1,
      compactionContent: "Conversation summary...",
    };

    const mockedCompactChatHistory = compactChatHistory as any;
    mockedCompactChatHistory.mockResolvedValue(mockCompactionResult);

    const mockCallbacks = {
      onSystemMessage: vi.fn(),
    };

    const result = await handleAutoCompaction(
      mockChatHistory,
      mockModel,
      mockLlmApi,
      {
        isHeadless: false,
        callbacks: mockCallbacks,
      },
    );

    expect(shouldAutoCompact).toHaveBeenCalledWith({
      chatHistory: mockChatHistory,
      model: mockModel,
      systemMessage: undefined,
      tools: undefined,
      // This harness never measured a request under a cache prefix, so the
      // decision is handed nothing to trust and has to count.
      measured: undefined,
      prefixKey: undefined,
    });
    expect(getAutoCompactMessage).toHaveBeenCalledWith(mockModel);
    expect(compactChatHistory).toHaveBeenCalledWith(
      mockChatHistory,
      mockModel,
      mockLlmApi,
      expect.objectContaining({
        systemMessageTokens: expect.any(Number),
        toolResultsCompacted: true,
        summarize: expect.any(Function),
        abortController: undefined,
      }),
    );
    expect(replaceSessionHistoryIfGeneration).toHaveBeenCalledWith(
      0,
      mockCompactionResult.compactedHistory,
    );

    expect(mockCallbacks.onSystemMessage).toHaveBeenCalledWith(
      "Auto-compacting...",
    );
    expect(mockCallbacks.onSystemMessage).toHaveBeenCalledWith(
      "Chat history auto-compacted successfully.",
    );

    expect(result).toEqual({
      chatHistory: mockCompactionResult.compactedHistory,
      compactionIndex: mockCompactionResult.compactionIndex,
      wasCompacted: true,
      summarized: true,
    });
  });

  it("persists tool-result pruning without summarizing when it clears the threshold", async () => {
    const { compactChatHistory, shouldAutoCompact } =
      await import("core/compaction/index.js");
    const { replaceSessionHistoryIfGeneration } =
      await import("core/session/index.js");
    const body = "0123456789abcdef".repeat(400);
    const history: ChatHistoryItem[] = Array.from({ length: 6 }, (_, index) => {
      const id = `call-${index}`;
      return {
        message: { role: "assistant", content: "" },
        contextItems: [],
        toolCallStates: [
          {
            toolCallId: id,
            toolCall: {
              id,
              type: "function",
              function: { name: "read_file", arguments: "{}" },
            },
            status: "done",
            parsedArgs: {},
            output: [
              {
                content: index === 0 ? body : `recent-${index}`,
                name: "Tool Result: read_file",
                description: "Tool execution result",
              },
            ],
          },
        ],
      };
    });
    vi.mocked(shouldAutoCompact).mockImplementation(
      ({ chatHistory }) =>
        !/omitted \d+ chars/.test(
          chatHistory[0].toolCallStates?.[0].output?.[0].content ?? "",
        ),
    );
    const callbacks = {
      setChatHistory: vi.fn(),
      setCompactionIndex: vi.fn(),
    };

    const result = await handleAutoCompaction(history, mockModel, mockLlmApi, {
      callbacks,
    });

    expect(compactChatHistory).not.toHaveBeenCalled();
    expect(result.wasCompacted).toBe(true);
    expect(
      result.chatHistory[0].toolCallStates?.[0].output?.[0].content,
    ).toMatch(/omitted \d+ chars \/ \d+ lines/);
    expect(replaceSessionHistoryIfGeneration).toHaveBeenCalledWith(
      0,
      result.chatHistory,
    );
    expect(callbacks.setChatHistory).toHaveBeenCalledWith(result.chatHistory);
    expect(callbacks.setCompactionIndex).toHaveBeenCalledWith(null);
  });

  it("opens the failure breaker after three summary failures", async () => {
    const { compactChatHistory, shouldAutoCompact } =
      await import("core/compaction/index.js");
    vi.mocked(shouldAutoCompact).mockReturnValue(true);
    vi.mocked(compactChatHistory).mockRejectedValue(
      new Error("summary failed"),
    );

    for (let attempt = 0; attempt < 3; attempt++) {
      await handleAutoCompaction(mockChatHistory, mockModel, mockLlmApi);
    }
    await handleAutoCompaction(mockChatHistory, mockModel, mockLlmApi);

    expect(compactChatHistory).toHaveBeenCalledTimes(3);
  });

  it("treats a no-reduction summary as abandoned, not failed", async () => {
    const { compactChatHistory, shouldAutoCompact } =
      await import("core/compaction/index.js");
    const { replaceSessionHistoryIfGeneration } =
      await import("core/session/index.js");
    const { logger } = await import("core/util/log.js");
    vi.mocked(shouldAutoCompact).mockReturnValue(true);
    vi.mocked(compactChatHistory).mockResolvedValue({
      compactedHistory: mockChatHistory,
      compactionIndex: 0,
      compactionContent: "A summary that did not shrink anything",
      abandoned: true,
    } as any);

    const callbacks = { onSystemMessage: vi.fn() };
    const result = await handleAutoCompaction(
      mockChatHistory,
      mockModel,
      mockLlmApi,
      { callbacks },
    );

    // The original transcript is kept and the round reads as no compaction.
    expect(result.wasCompacted).toBe(false);
    expect(result.summarized).toBe(false);
    expect(result.abandoned).toBe(true);
    expect(result.chatHistory).toEqual(mockChatHistory);
    expect(replaceSessionHistoryIfGeneration).not.toHaveBeenCalled();

    // Not a failure: no error line, no warning to the user.
    expect(logger.error).not.toHaveBeenCalled();
    expect(callbacks.onSystemMessage).not.toHaveBeenCalledWith(
      expect.stringContaining("Warning"),
    );
  });

  it("stops after three no-progress summaries, without erroring", async () => {
    const { compactChatHistory, shouldAutoCompact } =
      await import("core/compaction/index.js");
    const { logger } = await import("core/util/log.js");
    vi.mocked(shouldAutoCompact).mockReturnValue(true);
    vi.mocked(compactChatHistory).mockResolvedValue({
      compactedHistory: mockChatHistory,
      compactionIndex: 0,
      compactionContent: "A summary that did not shrink anything",
      abandoned: true,
    } as any);

    // Each attempt is an ordinary outcome: the original transcript is kept and
    // nothing is reported. But a trigger the history cannot get under would
    // otherwise summarize on every round forever - the loop the user rode
    // through a whole session - so the repeat count trips the breaker too.
    for (let attempt = 0; attempt < 3; attempt++) {
      const result = await handleAutoCompaction(
        mockChatHistory,
        mockModel,
        mockLlmApi,
      );
      expect(result.abandoned).toBe(true);
      expect(logger.error).not.toHaveBeenCalled();
    }

    await handleAutoCompaction(mockChatHistory, mockModel, mockLlmApi);

    expect(compactChatHistory).toHaveBeenCalledTimes(3);
  });

  it("does not summarize when the caller already interrupted", async () => {
    const { compactChatHistory, shouldAutoCompact } =
      await import("core/compaction/index.js");
    vi.mocked(shouldAutoCompact).mockReturnValue(true);

    const controller = new AbortController();
    controller.abort();
    const result = await handleAutoCompaction(
      mockChatHistory,
      mockModel,
      mockLlmApi,
      {
        abortController: controller,
      },
    );

    expect(compactChatHistory).not.toHaveBeenCalled();
    expect(result.wasCompacted).toBe(false);
    expect(result.chatHistory).toBe(mockChatHistory);
  });

  it("counts a compaction that still lands over the trigger as no progress", async () => {
    // A trigger below the fixed prefix (system message + tool schemas) is one
    // no compaction can get under: the result comes back already past it, so
    // treating that as success would reset the breaker and loop forever.
    const { compactChatHistory, shouldAutoCompact } =
      await import("core/compaction/index.js");
    vi.mocked(shouldAutoCompact).mockReturnValue(true);
    vi.mocked(compactChatHistory).mockResolvedValue({
      compactedHistory: convertToUnifiedHistory([
        { role: "system", content: "You are a helpful assistant." },
        { role: "assistant", content: "[COMPACTED HISTORY]" },
      ]),
      compactionIndex: 1,
      compactionContent: "[COMPACTED HISTORY]",
    } as any);

    for (let attempt = 0; attempt < 3; attempt++) {
      const result = await handleAutoCompaction(
        mockChatHistory,
        mockModel,
        mockLlmApi,
      );
      expect(result.wasCompacted).toBe(true);
    }

    await handleAutoCompaction(mockChatHistory, mockModel, mockLlmApi);

    expect(compactChatHistory).toHaveBeenCalledTimes(3);
  });

  it("does not count a persisted tool-result prune as a summary failure", async () => {
    const { compactChatHistory, shouldAutoCompact } =
      await import("core/compaction/index.js");
    vi.mocked(shouldAutoCompact).mockReturnValue(true);
    vi.mocked(compactChatHistory).mockRejectedValue(
      new Error("summary failed"),
    );

    await handleAutoCompaction(mockChatHistory, mockModel, mockLlmApi);
    await handleAutoCompaction(mockChatHistory, mockModel, mockLlmApi);

    const largeOutput = "0123456789abcdef".repeat(400);
    const history: ChatHistoryItem[] = Array.from({ length: 6 }, (_, index) => {
      const id = `call-${index}`;
      return {
        message: { role: "assistant", content: "" },
        contextItems: [],
        toolCallStates: [
          {
            toolCallId: id,
            toolCall: {
              id,
              type: "function",
              function: { name: "read_file", arguments: "{}" },
            },
            status: "done",
            parsedArgs: {},
            output: [
              {
                content: index === 0 ? largeOutput : `recent-${index}`,
                name: "Tool Result: read_file",
                description: "Tool execution result",
              },
            ],
          },
        ],
      };
    });

    const pruningAttempt = await handleAutoCompaction(
      history,
      mockModel,
      mockLlmApi,
    );
    await handleAutoCompaction(mockChatHistory, mockModel, mockLlmApi);
    await handleAutoCompaction(mockChatHistory, mockModel, mockLlmApi);

    expect(pruningAttempt.wasCompacted).toBe(true);
    expect(compactChatHistory).toHaveBeenCalledTimes(4);
  });

  it("does not overwrite a newer history when the summary returns late", async () => {
    const { compactChatHistory, shouldAutoCompact } =
      await import("core/compaction/index.js");
    const { replaceSessionHistoryIfGeneration } =
      await import("core/session/index.js");
    const latestHistory: ChatHistoryItem[] = [
      {
        message: { role: "user", content: "Message added during summary" },
        contextItems: [],
      },
    ];
    mockSessionState.session.history = latestHistory;
    vi.mocked(shouldAutoCompact).mockReturnValue(true);
    vi.mocked(replaceSessionHistoryIfGeneration).mockReturnValueOnce(false);
    vi.mocked(compactChatHistory).mockResolvedValue({
      compactedHistory: [
        {
          message: { role: "assistant", content: "Stale summary" },
          contextItems: [],
        },
      ],
      compactionIndex: 0,
      compactionContent: "Stale summary",
    });

    const result = await handleAutoCompaction(
      mockChatHistory,
      mockModel,
      mockLlmApi,
    );

    expect(result.chatHistory).toBe(latestHistory);
    expect(result.wasCompacted).toBe(false);
  });

  it("should handle compaction errors gracefully", async () => {
    const { compactChatHistory, shouldAutoCompact, getAutoCompactMessage } =
      await import("core/compaction/index.js");
    const { logger } = await import("core/util/log.js");

    vi.mocked(shouldAutoCompact).mockReturnValue(true);
    vi.mocked(getAutoCompactMessage).mockReturnValue("Auto-compacting...");
    vi.mocked(compactChatHistory).mockRejectedValue(
      new Error("Compaction failed"),
    );

    const mockCallbacks = {
      onSystemMessage: vi.fn(),
    };

    const result = await handleAutoCompaction(
      mockChatHistory,
      mockModel,
      mockLlmApi,
      {
        isHeadless: false,
        callbacks: mockCallbacks,
      },
    );

    expect(logger.error).toHaveBeenCalledWith(
      expect.stringContaining("Auto-compaction error"),
    );
    expect(mockCallbacks.onSystemMessage).toHaveBeenCalledWith(
      expect.stringContaining("Warning: Auto-compaction error"),
    );

    // Should return original history on error
    expect(result.wasCompacted).toBe(false);
    expect(result).toEqual({
      chatHistory: mockChatHistory,
      compactionIndex: null,
      wasCompacted: false,
      summarized: false,
    });
  });

  it("should not call system message callback in headless mode", async () => {
    const { compactChatHistory, shouldAutoCompact, getAutoCompactMessage } =
      await import("core/compaction/index.js");

    vi.mocked(shouldAutoCompact).mockReturnValue(true);
    vi.mocked(getAutoCompactMessage).mockReturnValue("Auto-compacting...");

    const mockCompactionResult = {
      compactedHistory: convertToUnifiedHistory([
        { role: "system", content: "System" },
      ]),
      compactionIndex: 0,
      compactionContent: "Summary",
    };

    const mockedCompactChatHistory = compactChatHistory as any;
    mockedCompactChatHistory.mockResolvedValue(mockCompactionResult);

    const mockCallbacks = {
      onSystemMessage: vi.fn(),
    };

    await handleAutoCompaction(mockChatHistory, mockModel, mockLlmApi, {
      isHeadless: true,
      callbacks: mockCallbacks,
    });

    expect(mockCallbacks.onSystemMessage).not.toHaveBeenCalled();
  });

  it("should handle missing model gracefully", async () => {
    const result = await handleAutoCompaction(
      mockChatHistory,
      null as any,
      mockLlmApi,
      {},
    );

    expect(result).toEqual({
      chatHistory: mockChatHistory,
      compactionIndex: null,
      wasCompacted: false,
      summarized: false,
    });
  });
});
