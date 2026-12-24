import { ModelConfig } from "@tnt/config-yaml";
import type { BaseLlmApi } from "@tnt/openai-adapters";
import type { ChatHistoryItem } from "core/index.js";
import type { ChatCompletionChunk } from "openai/resources/chat/completions.mjs";
import { beforeEach, describe, expect, it, vi } from "vitest";

const state = vi.hoisted(() => ({
  history: [] as ChatHistoryItem[],
}));

vi.mock("../services/index.js", () => ({
  services: {
    systemMessage: {
      getSystemMessage: vi.fn(async () => "HEADER SYSTEM"),
    },
    toolPermissions: {
      getState: vi.fn(() => ({ currentMode: "default" })),
      isHeadless: vi.fn(() => true),
    },
    chatHistory: {
      isReady: vi.fn(() => true),
      getHistory: vi.fn(() => state.history),
      setHistory: vi.fn((history: ChatHistoryItem[]) => {
        state.history = history;
      }),
      addUserMessage: vi.fn(),
      addAssistantMessage: vi.fn(),
      addToolResult: vi.fn(),
      addHistoryItem: vi.fn(),
    },
  },
}));

vi.mock("core/util/log.js", () => ({
  logger: { debug: vi.fn(), info: vi.fn(), warn: vi.fn(), error: vi.fn() },
}));

vi.mock("core/stream/handleToolCalls.js", () => ({
  getRequestTools: vi.fn(async () => []),
  handleToolCalls: vi.fn(async () => false),
}));

vi.mock("core/stream/streamChatResponse.compactionHelpers.js", () => ({
  handlePreApiCompaction: vi.fn(async (chatHistory: ChatHistoryItem[]) => ({
    chatHistory,
    wasCompacted: false,
  })),
  handlePostToolValidation: vi.fn(
    async (_toolCalls: unknown[], chatHistory: ChatHistoryItem[]) => ({
      chatHistory,
      wasCompacted: false,
    }),
  ),
  handleNormalAutoCompaction: vi.fn(async (chatHistory: ChatHistoryItem[]) => ({
    chatHistory,
    wasCompacted: false,
  })),
}));

import { streamChatResponse } from "core/stream/streamChatResponse.js";

function item(role: "system" | "user", content: string): ChatHistoryItem {
  return {
    message: { role, content },
    contextItems: [],
  } as ChatHistoryItem;
}

describe("seeded system history", () => {
  beforeEach(() => {
    state.history = [];
  });

  it("does not repeat the seeded prompt the service reloads each round", async () => {
    state.history = [item("system", "SEEDED SYSTEM"), item("user", "hello")];
    const requests: any[] = [];
    const llmApi = {
      chatCompletionStream: vi.fn(async function* (request: any) {
        requests.push(request);
        yield {
          choices: [
            { index: 0, delta: { content: "hi" }, finish_reason: "stop" },
          ],
        } as ChatCompletionChunk;
      }),
    } as unknown as BaseLlmApi;
    const model = {
      provider: "openai",
      name: "m",
      model: "m",
      defaultCompletionOptions: { contextLength: 8192, maxTokens: 1024 },
    } as ModelConfig;

    await streamChatResponse(
      state.history.slice(1),
      model,
      llmApi,
      new AbortController(),
      undefined,
      false,
      undefined,
      { isHeadless: true },
    );

    expect(requests).toHaveLength(1);
    expect(
      requests[0].messages.filter(
        (message: { role: string }) => message.role === "system",
      ),
    ).toEqual([{ role: "system", content: "HEADER SYSTEM" }]);
    expect(requests[0].messages.slice(1)).toEqual([
      { role: "user", content: "hello" },
    ]);
  });
});
