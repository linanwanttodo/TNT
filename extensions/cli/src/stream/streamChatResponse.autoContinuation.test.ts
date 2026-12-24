import { ModelConfig } from "@tnt/config-yaml";
import { BaseLlmApi } from "@tnt/openai-adapters";
import type { ChatHistoryItem } from "core/index.js";
import { convertToUnifiedHistory } from "core/util/messageConversion.js";
import type { ChatCompletionChunk } from "openai/resources/chat/completions.mjs";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { streamChatResponse } from "core/stream/streamChatResponse.js";

function textOf(content: unknown): string {
  if (typeof content === "string") return content;
  if (!Array.isArray(content)) return "";
  return content
    .map((part) =>
      part && typeof part === "object" && "text" in part
        ? String(part.text ?? "")
        : "",
    )
    .join("");
}

// Mock all dependencies
vi.mock("core/compaction/index.js", () => ({
  compactChatHistory: vi.fn(),
  pruneLastMessage: vi.fn((history) => history.slice(0, -1)),
  shouldAutoCompact: vi.fn(),
  getAutoCompactMessage: vi.fn(() => "Auto-compacting..."),
}));

vi.mock("core/session/index.js", () => ({
  updateSessionHistory: vi.fn(),
  trackSessionUsage: vi.fn(),
  trackCompactionReduction: vi.fn(),
}));

vi.mock("core/utils/tokenizer.js", () => ({
  getModelMaxTokens: vi.fn(() => 70_000),

  getModelContextLimit: vi.fn(() => 200_000),

  countToolDefinitionTokens: vi.fn(() => 50),

  countChatHistoryItemTokens: vi.fn(() => 100),
  validateContextLength: vi.fn(() => ({ isValid: true })),
}));

vi.mock("core/telemetry/telemetryService.js", () => ({
  telemetryService: {
    logApiRequest: vi.fn(),
    recordResponseTime: vi.fn(),
    recordTokenUsage: vi.fn(),
    recordCost: vi.fn(),
  },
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
      isHeadless: vi.fn(() => false),
    },
    chatHistory: {
      isReady: vi.fn(() => true),
      getHistory: vi.fn(() => []),
      setHistory: vi.fn(),
      addUserMessage: vi.fn(),
    },
  },
}));

vi.mock("core/stream/handleToolCalls.js", () => ({
  handleToolCalls: vi.fn(() => Promise.resolve(false)),
  getRequestTools: vi.fn(() => Promise.resolve([])),
}));

vi.mock("core/stream/streamChatResponse.compactionHelpers.js", () => ({
  handlePreApiCompaction: vi.fn((chatHistory) =>
    Promise.resolve({ chatHistory, wasCompacted: false }),
  ),
  handlePostToolValidation: vi.fn((_, chatHistory) =>
    Promise.resolve({ chatHistory, wasCompacted: false }),
  ),
  handleNormalAutoCompaction: vi.fn((chatHistory) =>
    Promise.resolve({ chatHistory, wasCompacted: false }),
  ),
}));

describe("streamChatResponse - auto-continuation after compaction", () => {
  const mockModel: ModelConfig = {
    provider: "openai",
    name: "gpt-4",
    model: "gpt-4",
    defaultCompletionOptions: {
      contextLength: 8192,
      maxTokens: 2048,
    },
  } as any;

  let mockLlmApi: BaseLlmApi;
  let mockAbortController: AbortController;
  let chatHistory: ChatHistoryItem[];
  let chunks: ChatCompletionChunk[];
  let responseCount: number;

  function contentChunk(content: string): ChatCompletionChunk {
    return {
      id: "test",
      object: "chat.completion.chunk",
      created: Date.now(),
      model: "test-model",
      choices: [
        {
          index: 0,
          delta: { content },
          finish_reason: null,
        },
      ],
    };
  }

  beforeEach(() => {
    vi.clearAllMocks();
    responseCount = 0;
    chunks = [contentChunk("Initial response")];
    chatHistory = convertToUnifiedHistory([{ role: "user", content: "Hello" }]);

    mockLlmApi = {
      chatCompletionStream: vi.fn().mockImplementation(async function* () {
        responseCount++;
        for (const chunk of chunks) {
          yield chunk;
        }
      }),
    } as unknown as BaseLlmApi;

    mockAbortController = {
      signal: { aborted: false },
      abort: vi.fn(),
    } as unknown as AbortController;
  });

  it("should automatically continue after compaction when no tool calls remain", async () => {
    const { services } = await import("../services/index.js");
    const { handleNormalAutoCompaction } =
      await import("core/stream/streamChatResponse.compactionHelpers.js");
    const { logger } = await import("core/util/log.js");

    // Track history modifications
    const historyUpdates: unknown[] = [];
    vi.mocked(services.chatHistory.addUserMessage).mockImplementation((msg) => {
      historyUpdates.push(textOf(msg));
      return {
        message: { role: "user", content: msg },
        contextItems: [],
      };
    });

    // First call: compaction happens
    // Second call (after continuation): no compaction
    let compactionCallCount = 0;
    vi.mocked(handleNormalAutoCompaction).mockImplementation(() => {
      compactionCallCount++;
      return Promise.resolve({
        chatHistory,
        // Only first call has compaction, and it reports the share of history
        // it removed so the loop can tell a useful compaction from one that
        // barely shrank anything.
        wasCompacted: compactionCallCount === 1,
        // A continuation only follows a real summarization, not a trim.
        summarized: compactionCallCount === 1,
        reductionRatio: compactionCallCount === 1 ? 0.5 : undefined,
      });
    });

    // Simulate: first response completes (no tool calls), triggering auto-continue
    let callCount = 0;
    mockLlmApi.chatCompletionStream = vi
      .fn()
      .mockImplementation(async function* () {
        callCount++;
        if (callCount === 1) {
          // First call: just content, no tool calls (shouldContinue = false)
          yield contentChunk("First response");
        } else if (callCount === 2) {
          // Second call: after auto-continuation
          yield contentChunk("Continued after compaction");
        }
      }) as any;

    await streamChatResponse(
      chatHistory,
      mockModel,
      mockLlmApi,
      mockAbortController,
    );

    // Verify "continue" message was added
    expect(historyUpdates).toContain("continue");

    // Verify logging occurred
    expect(logger.debug).toHaveBeenCalledWith(
      "Auto-compaction occurred during this turn - automatically continuing session",
    );
    expect(logger.debug).toHaveBeenCalledWith(
      "Added continuation message after compaction",
    );

    // Verify the LLM was called multiple times (continuing the conversation)
    expect(callCount).toBeGreaterThan(1);
  });

  it("should not auto-continue if compaction occurs with tool calls pending", async () => {
    const { services } = await import("../services/index.js");
    const { handleNormalAutoCompaction } =
      await import("core/stream/streamChatResponse.compactionHelpers.js");
    const { handleToolCalls } = await import("core/stream/handleToolCalls.js");

    const historyUpdates: unknown[] = [];
    vi.mocked(services.chatHistory.addUserMessage).mockImplementation((msg) => {
      historyUpdates.push(textOf(msg));
      return {
        message: { role: "user", content: msg },
        contextItems: [],
      };
    });

    // Compaction happens
    vi.mocked(handleNormalAutoCompaction).mockResolvedValue({
      chatHistory,
      wasCompacted: true,
      summarized: true,
    });

    // But tool calls are still being processed (shouldContinue = true)
    // This is simulated by having handleToolCalls return true (shouldReturn)
    vi.mocked(handleToolCalls).mockResolvedValue(true);

    // Mock tool calls in response
    mockLlmApi.chatCompletionStream = vi
      .fn()
      .mockImplementation(async function* () {
        yield {
          id: "test",
          object: "chat.completion.chunk",
          created: Date.now(),
          model: "test-model",
          choices: [
            {
              index: 0,
              delta: {
                tool_calls: [
                  {
                    index: 0,
                    id: "call_123",
                    type: "function",
                    function: {
                      name: "ReadFile",
                      arguments: '{"filepath": "/test"}',
                    },
                  },
                ],
              },
              finish_reason: null,
            },
          ],
        };
      }) as any;

    await streamChatResponse(
      chatHistory,
      mockModel,
      mockLlmApi,
      mockAbortController,
    );

    // Should NOT auto-continue because tool calls are pending
    expect(historyUpdates).not.toContain("continue");
  });

  it("should not create infinite loops - flag is reset after continuation", async () => {
    const { services } = await import("../services/index.js");
    const { handleNormalAutoCompaction } =
      await import("core/stream/streamChatResponse.compactionHelpers.js");

    const historyUpdates: unknown[] = [];
    vi.mocked(services.chatHistory.addUserMessage).mockImplementation((msg) => {
      historyUpdates.push(textOf(msg));
      return {
        message: { role: "user", content: msg },
        contextItems: [],
      };
    });

    // Track calls - compaction happens on 1st turn, then again on 2nd turn
    let normalCompactionCallCount = 0;
    vi.mocked(handleNormalAutoCompaction).mockImplementation(() => {
      normalCompactionCallCount++;
      // Compaction happens on first two calls
      return Promise.resolve({
        chatHistory,
        wasCompacted: normalCompactionCallCount <= 1,
        summarized: normalCompactionCallCount <= 1,
      });
    });

    let streamCallCount = 0;
    mockLlmApi.chatCompletionStream = vi
      .fn()
      .mockImplementation(async function* () {
        streamCallCount++;
        yield contentChunk(`Response ${streamCallCount}`);
      }) as any;

    await streamChatResponse(
      chatHistory,
      mockModel,
      mockLlmApi,
      mockAbortController,
    );

    // Should only add "continue" once
    // The flag is reset after the first continuation
    const continueCount = historyUpdates.filter(
      (msg) => msg === "continue",
    ).length;
    expect(continueCount).toBeLessThanOrEqual(1);

    // Should have called the LLM at least once
    expect(streamCallCount).toBeGreaterThanOrEqual(1);
  });

  it("does not continue an answer after trimming-only pre-API compaction", async () => {
    // Pre-request trimming rewrites old tool results on every round. When the
    // model then answers without a tool call, that answer is the end of the
    // turn; a trim is not a compaction checkpoint to continue from.
    const { handlePreApiCompaction } =
      await import("core/stream/streamChatResponse.compactionHelpers.js");
    const { handleToolCalls } = await import("core/stream/handleToolCalls.js");
    const { services } = await import("../services/index.js");
    const onTurnTerminated = vi.fn();

    vi.mocked(handleToolCalls).mockResolvedValue(false);
    const historyUpdates: unknown[] = [];
    vi.mocked(services.chatHistory.addUserMessage).mockImplementation((msg) => {
      historyUpdates.push(textOf(msg));
      return {
        message: { role: "user", content: msg },
        contextItems: [],
      };
    });
    vi.mocked(handlePreApiCompaction).mockImplementation((history) =>
      Promise.resolve({
        chatHistory: history as ChatHistoryItem[],
        wasCompacted: true,
        summarized: false,
        reductionRatio: undefined,
      }),
    );

    await streamChatResponse(
      chatHistory,
      mockModel,
      mockLlmApi,
      mockAbortController,
      { onTurnTerminated },
    );

    expect(historyUpdates).not.toContain("continue");
    expect(onTurnTerminated).toHaveBeenCalledWith(
      "no_tool_calls",
      expect.anything(),
    );
  });

  it("does not end the turn when only tool results were trimmed", async () => {
    // In-place tool-result trimming rewrites history on almost every tool
    // round and often removes very little. It spends no summarization call,
    // so three such rounds must not look like three failed compactions and
    // end a healthy turn.
    const { handleNormalAutoCompaction } =
      await import("core/stream/streamChatResponse.compactionHelpers.js");
    const { handleToolCalls } = await import("core/stream/handleToolCalls.js");
    const onTurnTerminated = vi.fn();

    vi.mocked(handleNormalAutoCompaction).mockImplementation((history) =>
      Promise.resolve({
        chatHistory: history as ChatHistoryItem[],
        wasCompacted: true,
        summarized: false,
        reductionRatio: undefined,
      }),
    );
    vi.mocked(handleToolCalls).mockResolvedValue(false);

    mockLlmApi.chatCompletionStream = vi
      .fn()
      .mockImplementation(async function* () {
        yield {
          id: "test",
          object: "chat.completion.chunk",
          created: Date.now(),
          model: "test-model",
          choices: [
            {
              index: 0,
              delta: {
                tool_calls: [
                  {
                    index: 0,
                    id: "call_1",
                    type: "function",
                    function: { name: "Read", arguments: '{"path":"a"}' },
                  },
                ],
              },
              finish_reason: null,
            },
          ],
        };
      }) as any;

    await streamChatResponse(
      chatHistory,
      mockModel,
      mockLlmApi,
      mockAbortController,
      { onTurnTerminated },
      false,
      { maxSteps: 6 },
    );

    expect(onTurnTerminated).not.toHaveBeenCalledWith(
      "compaction_circuit_open",
      expect.anything(),
    );
    expect(onTurnTerminated).toHaveBeenCalledWith(
      "max_steps",
      expect.anything(),
    );
  });
});
