import { BaseLlmApi } from "@tnt/openai-adapters";
import type { ChatHistoryItem } from "core/index.js";
import { convertToUnifiedHistory } from "core/util/messageConversion.js";
import type { ChatCompletionChunk } from "openai/resources/chat/completions.mjs";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { handleToolCalls } from "core/stream/handleToolCalls.js";
import {
  LENGTH_CONTINUATION_INSTRUCTION,
  LENGTH_TOOL_VOID_RESULT,
  MAX_LENGTH_TEXT_CONTINUATIONS,
} from "core/stream/lengthRecovery.js";
import { streamChatResponse } from "core/stream/streamChatResponse.js";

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
  // Mimics the real handler's history write for a text round; tool
  // execution itself is what the void test asserts never happens.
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
    chatCompletionStream: vi.fn().mockImplementation(async function* (
      _body: any,
    ) {
      const round = rounds[Math.min(call, rounds.length - 1)];
      call++;
      for (const item of round) {
        yield item;
      }
    }),
  } as unknown as BaseLlmApi;
}

/** The messages each round actually sent, flattened to text. */
function sentMessageText(llmApi: BaseLlmApi): string[] {
  return vi
    .mocked(llmApi.chatCompletionStream as any)
    .mock.calls.map((call: any[]) => JSON.stringify(call[0].messages));
}

let chatHistory: ChatHistoryItem[];

beforeEach(() => {
  vi.clearAllMocks();
  chatHistory = convertToUnifiedHistory([
    { role: "user", content: "Write the long answer" },
  ]);
});

/**
 * `finish_reason: "length"` used to be dropped on the floor: a truncated
 * answer was presented as finished and truncated tool arguments executed.
 */
describe("length finish recovery", () => {
  it("continues truncated text and returns the whole answer", async () => {
    const llmApi = scriptedApi([
      [chunk({ content: "first half " }, "length")],
      [chunk({ content: "second half" }, "stop")],
    ]);

    const response = await streamChatResponse(
      chatHistory,
      mockModel,
      llmApi,
      new AbortController(),
      undefined,
      false,
    );

    expect(llmApi.chatCompletionStream).toHaveBeenCalledTimes(2);
    expect(response).toContain("first half second half");
    // The continuing round carries the partial answer and the synthetic
    // instruction, so the model resumes instead of restarting.
    const secondRound = sentMessageText(llmApi)[1];
    expect(secondRound).toContain("first half");
    expect(secondRound).toContain(LENGTH_CONTINUATION_INSTRUCTION);
  });

  it("voids truncated tool calls unexecuted and lets the model re-emit", async () => {
    const llmApi = scriptedApi([
      [
        chunk({
          tool_calls: [
            {
              index: 0,
              id: "call-1",
              type: "function",
              function: { name: "Edit", arguments: '{"file_path": "/tmp' },
            },
          ],
        }),
        chunk({}, "length"),
      ],
      [chunk({ content: "done properly" }, "stop")],
    ]);

    const response = await streamChatResponse(
      chatHistory,
      mockModel,
      llmApi,
      new AbortController(),
      undefined,
      false,
    );

    expect(response).toContain("done properly");
    // handleToolCalls only ever saw the clean final round, never the
    // truncated call: nothing executed with half-written arguments.
    const executedRounds = vi
      .mocked(handleToolCalls)
      .mock.calls.map((call) => (call[0] as any).toolCalls.length);
    expect(executedRounds).toEqual([0]);
    // The next round carries the voided call with its synthetic failure
    // result, which is what tells the model to re-emit it whole.
    const secondRound = sentMessageText(llmApi)[1];
    expect(secondRound).toContain("call-1");
    expect(secondRound).toContain(LENGTH_TOOL_VOID_RESULT);
  });

  it("ends truncated, saying so, when continuations are spent", async () => {
    const llmApi = scriptedApi([[chunk({ content: "more " }, "length")]]);
    const onSystemMessage = vi.fn();
    const onTurnTerminated = vi.fn();

    const response = await streamChatResponse(
      chatHistory,
      mockModel,
      llmApi,
      new AbortController(),
      { onSystemMessage, onTurnTerminated } as any,
      false,
    );

    // The first round plus the bounded continuations, then it stops.
    expect(llmApi.chatCompletionStream).toHaveBeenCalledTimes(
      1 + MAX_LENGTH_TEXT_CONTINUATIONS,
    );
    expect(onSystemMessage).toHaveBeenCalledWith(
      expect.stringContaining("Response truncated"),
    );
    expect(response).toContain("Response truncated");
    // Not a normal ending: the caller can tell it was cut short.
    expect(onTurnTerminated).toHaveBeenCalledWith(
      "stream_stall",
      expect.anything(),
    );
  });
});
