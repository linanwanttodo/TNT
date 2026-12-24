import { BaseLlmApi } from "@tnt/openai-adapters";
import type { ChatHistoryItem } from "core/index.js";
import {
  MAX_EMPTY_RESPONSE_RETRIES,
  REASONING_ONLY_NUDGE,
  TOOL_BLOCKED_NUDGE,
} from "core/stream/emptyResponse.js";
import { streamChatResponse } from "core/stream/streamChatResponse.js";
import { convertToUnifiedHistory } from "core/util/messageConversion.js";
import type { ChatCompletionChunk } from "openai/resources/chat/completions.mjs";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("core/compaction/index.js", () => ({
  compactChatHistory: vi.fn(),
  pruneLastMessage: vi.fn((history) => history.slice(0, -1)),
  shouldAutoCompact: vi.fn(() => false),
  getAutoCompactMessage: vi.fn(() => "Auto-compacting..."),
}));

vi.mock("core/session/index.js", () => ({
  updateSessionHistory: vi.fn(),
  trackSessionUsage: vi.fn(),
  noteUnreportedRequest: vi.fn(),
  getSessionFilePath: vi.fn(() => "/nonexistent/session.json"),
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
      isReady: vi.fn(() => false),
      getHistory: vi.fn(() => []),
      setHistory: vi.fn(),
      addUserMessage: vi.fn(),
    },
  },
}));

vi.mock("core/stream/handleToolCalls.js", () => ({
  handleToolCalls: vi.fn(async (options: any) => {
    if (options.toolCalls.length === 0 && options.content) {
      options.chatHistory.push({
        message: { role: "assistant", content: options.content },
        contextItems: [],
      });
    }
    return false;
  }),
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

const mockModel = {
  provider: "openai",
  name: "gpt-4",
  model: "gpt-4",
  defaultCompletionOptions: { contextLength: 200_000, maxTokens: 4096 },
} as any;

function chunk(
  delta: Record<string, unknown>,
  finishReason: string | null = null,
): ChatCompletionChunk {
  return {
    id: "test",
    object: "chat.completion.chunk",
    created: Date.now(),
    model: "test-model",
    choices: [{ index: 0, delta, finish_reason: finishReason }],
  } as unknown as ChatCompletionChunk;
}

/** A provider that plays back one scripted round per call. */
function scriptedApi(rounds: ChatCompletionChunk[][]): BaseLlmApi {
  let call = 0;
  return {
    chatCompletionStream: vi.fn().mockImplementation(async function* () {
      const round = rounds[Math.min(call, rounds.length - 1)];
      call++;
      for (const item of round) {
        yield item;
      }
    }),
  } as unknown as BaseLlmApi;
}

function sentMessageText(llmApi: BaseLlmApi): string[] {
  return vi
    .mocked(llmApi.chatCompletionStream as any)
    .mock.calls.map((call: any[]) => JSON.stringify(call[0].messages));
}

let chatHistory: ChatHistoryItem[];

beforeEach(() => {
  vi.clearAllMocks();
  chatHistory = convertToUnifiedHistory([
    { role: "user", content: "Explain the failure" },
  ]);
});

/**
 * A round with no text and no tool calls used to end the turn as if it had
 * finished. Each cause now gets the handling its recovery calls for.
 */
describe("empty response classification", () => {
  it("retries a transient empty stop and returns the recovered answer", async () => {
    const llmApi = scriptedApi([
      [chunk({}, "stop")],
      [chunk({ content: "recovered answer" }, "stop")],
    ]);
    const notices: string[] = [];

    const response = await streamChatResponse(
      chatHistory,
      mockModel,
      llmApi,
      new AbortController(),
      { onSystemMessage: (message) => notices.push(message) },
      false,
    );

    expect(llmApi.chatCompletionStream).toHaveBeenCalledTimes(2);
    expect(response).toContain("recovered answer");
    expect(notices.some((notice) => notice.includes("empty reply"))).toBe(true);
  });

  it("nudges a reasoning-only reply to write the answer", async () => {
    const llmApi = scriptedApi([
      [chunk({ reasoning_content: "I am still thinking" }, "stop")],
      [chunk({ content: "final answer" }, "stop")],
    ]);

    const response = await streamChatResponse(
      chatHistory,
      mockModel,
      llmApi,
      new AbortController(),
      undefined,
      false,
    );

    expect(response).toContain("final answer");
    expect(sentMessageText(llmApi)[1]).toContain(REASONING_ONLY_NUDGE);
  });

  it("asks for a complete tool call when the provider announced one that never arrived", async () => {
    const llmApi = scriptedApi([
      [chunk({}, "tool_calls")],
      [chunk({ content: "calling properly" }, "stop")],
    ]);

    await streamChatResponse(
      chatHistory,
      mockModel,
      llmApi,
      new AbortController(),
      undefined,
      false,
    );

    expect(llmApi.chatCompletionStream).toHaveBeenCalledTimes(2);
    expect(sentMessageText(llmApi)[1]).toContain(TOOL_BLOCKED_NUDGE);
  });

  it("stops on a content filter without retrying and explains why", async () => {
    const llmApi = scriptedApi([[chunk({}, "content_filter")]]);
    const notices: string[] = [];
    const terminations: string[] = [];

    await streamChatResponse(
      chatHistory,
      mockModel,
      llmApi,
      new AbortController(),
      {
        onSystemMessage: (message) => notices.push(message),
        onTurnTerminated: (reason) => terminations.push(reason),
      },
      false,
    );

    expect(llmApi.chatCompletionStream).toHaveBeenCalledTimes(1);
    expect(terminations).toEqual(["content_filtered"]);
    expect(notices.some((notice) => notice.includes("content filter"))).toBe(
      true,
    );
  });

  it("does not retry an empty reply with an unrecognized finish reason", async () => {
    const llmApi = scriptedApi([[chunk({}, "mystery")]]);
    const terminations: string[] = [];

    await streamChatResponse(
      chatHistory,
      mockModel,
      llmApi,
      new AbortController(),
      { onTurnTerminated: (reason) => terminations.push(reason) },
      false,
    );

    expect(llmApi.chatCompletionStream).toHaveBeenCalledTimes(1);
    expect(terminations).toEqual(["empty_response"]);
  });

  it("gives up after the bounded empty-response retries", async () => {
    const llmApi = scriptedApi([[chunk({}, "stop")]]);
    const notices: string[] = [];
    const terminations: string[] = [];

    await streamChatResponse(
      chatHistory,
      mockModel,
      llmApi,
      new AbortController(),
      {
        onSystemMessage: (message) => notices.push(message),
        onTurnTerminated: (reason) => terminations.push(reason),
      },
      false,
    );

    expect(llmApi.chatCompletionStream).toHaveBeenCalledTimes(
      1 + MAX_EMPTY_RESPONSE_RETRIES,
    );
    // A clean empty stop remains a normal ending so headless JSON consumers
    // still receive a valid document with an empty response.
    expect(terminations).toEqual(["no_tool_calls"]);
    expect(notices.at(-1)).toContain("after retries");
  });
});
