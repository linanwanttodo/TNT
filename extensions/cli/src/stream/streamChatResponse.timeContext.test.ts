import fs from "fs";
import os from "os";
import path from "path";

import { ModelConfig } from "@tnt/config-yaml";
import { BaseLlmApi } from "@tnt/openai-adapters";
import type { ChatHistoryItem } from "core/index.js";
import { formatTailReminder } from "core/stream/requestMessages.js";
import { streamChatResponse } from "core/stream/streamChatResponse.js";
import { convertToUnifiedHistory } from "core/util/messageConversion.js";
import {
  TIME_REMINDER_INTERVAL_MS,
  TurnTimeInjector,
  buildTurnTimeReminderText,
} from "core/util/timeContext.js";
import { runInWorkspaceScope } from "core/util/workspaceScope.js";
import type { ChatCompletionChunk } from "openai/resources/chat/completions.mjs";
import { beforeEach, describe, expect, it, vi } from "vitest";

const clock = vi.hoisted(() => ({
  monotonic: 0,
  wall: Date.parse("2026-12-20T10:00:00Z"),
  toolRounds: 0,
}));

const session = vi.hoisted(() => ({
  history: [] as ChatHistoryItem[],
}));

vi.mock("core/compaction/index.js", () => ({
  compactChatHistory: vi.fn(),
  pruneLastMessage: vi.fn((history: ChatHistoryItem[]) => history.slice(0, -1)),
  shouldAutoCompact: vi.fn(),
  getAutoCompactMessage: vi.fn(() => "Auto-compacting..."),
}));

vi.mock("core/session/index.js", () => ({
  getCurrentSession: vi.fn(() => ({ sessionId: "time-wiring" })),
  updateSessionHistory: vi.fn(),
  trackSessionUsage: vi.fn(),
  trackCompactionReduction: vi.fn(),
  noteUnreportedRequest: vi.fn(),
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
    warn: vi.fn(),
    error: vi.fn(),
  },
}));

vi.mock("../services/index.js", () => ({
  services: {
    systemMessage: {
      getSystemMessage: vi.fn(() => Promise.resolve("System message")),
      getSystemMessageSections: vi.fn(() => Promise.resolve([])),
    },
    toolPermissions: {
      getState: vi.fn(() => ({ currentMode: "default" })),
      isHeadless: vi.fn(() => false),
    },
    chatHistory: {
      isReady: vi.fn(() => true),
      getHistory: vi.fn(() => session.history),
      setHistory: vi.fn((history: ChatHistoryItem[]) => {
        session.history = history;
      }),
      addHistoryItem: vi.fn((item: ChatHistoryItem) => {
        session.history.push(item);
        return item;
      }),
      addUserMessage: vi.fn(),
    },
  },
}));

vi.mock("core/stream/handleToolCalls.js", () => ({
  handleToolCalls: vi.fn(
    async ({
      chatHistory,
      toolCalls,
    }: {
      chatHistory: ChatHistoryItem[];
      toolCalls: unknown[];
    }): Promise<boolean> => {
      if (toolCalls.length === 0) return false;
      clock.toolRounds += 1;
      // Persist the round's grown history in place, just as the real tool
      // dispatcher commits assistant/tool-result entries to the session.
      chatHistory.push({
        message: { role: "assistant", content: "" },
        contextItems: [],
      });
      chatHistory.push({
        message: {
          role: "user",
          content: `tool result ${clock.toolRounds}`,
        },
        contextItems: [],
      });
      if (clock.toolRounds === 1) {
        clock.monotonic = 30 * 60_000;
        clock.wall = Date.parse("2026-12-20T10:30:00Z");
      } else {
        clock.monotonic = TIME_REMINDER_INTERVAL_MS;
        clock.wall = Date.parse("2026-12-20T11:00:00Z");
      }
      return false;
    },
  ),
  getRequestTools: vi.fn(() => Promise.resolve([])),
}));

vi.mock("core/stream/streamChatResponse.compactionHelpers.js", () => ({
  handlePreApiCompaction: vi.fn((chatHistory: ChatHistoryItem[]) =>
    Promise.resolve({ chatHistory, wasCompacted: false }),
  ),
  handlePostToolValidation: vi.fn(
    (_toolCalls: unknown[], chatHistory: ChatHistoryItem[]) =>
      Promise.resolve({ chatHistory, wasCompacted: false }),
  ),
  handleNormalAutoCompaction: vi.fn((chatHistory: ChatHistoryItem[]) =>
    Promise.resolve({ chatHistory, wasCompacted: false }),
  ),
}));

const model = {
  provider: "openai",
  name: "test-model",
  model: "test-model",
  defaultCompletionOptions: {
    contextLength: 8192,
    maxTokens: 2048,
  },
} as ModelConfig;

function toolCallChunk(): ChatCompletionChunk {
  return {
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
              function: { name: "Read", arguments: "{}" },
            },
          ],
        },
        finish_reason: null,
      },
    ],
  } as unknown as ChatCompletionChunk;
}

function contentChunk(content: string): ChatCompletionChunk {
  return {
    id: "test",
    object: "chat.completion.chunk",
    created: Date.now(),
    model: "test-model",
    choices: [{ index: 0, delta: { content }, finish_reason: null }],
  } as unknown as ChatCompletionChunk;
}

function makeApi(requests: any[]): BaseLlmApi {
  let call = 0;
  return {
    chatCompletionStream: vi.fn().mockImplementation(async function* (
      request: any,
    ) {
      // Snapshot the request so later loop work cannot rewrite what was sent.
      requests.push({
        ...request,
        messages: request.messages.map((message: any) => ({ ...message })),
      });
      call += 1;
      yield call <= 2 ? toolCallChunk() : contentChunk("done");
    }),
  } as unknown as BaseLlmApi;
}

function containsReminder(value: unknown): boolean {
  return JSON.stringify(value).includes("Current time:");
}

describe("turn time reminder wiring", () => {
  beforeEach(() => {
    clock.monotonic = 0;
    clock.wall = Date.parse("2026-12-20T10:00:00Z");
    clock.toolRounds = 0;
    session.history = convertToUnifiedHistory([
      { role: "user", content: "Hello" },
    ]);
  });

  it("emits at turn start, stays quiet before the interval, then appends at the tail after an hour", async () => {
    const requests: any[] = [];
    const injector = new TurnTimeInjector({
      monotonic: () => clock.monotonic,
      now: () => clock.wall,
      timeZone: "UTC",
    });

    await streamChatResponse(
      session.history,
      model,
      makeApi(requests),
      new AbortController(),
      undefined,
      false,
      undefined,
      { turnTimeInjector: injector },
    );

    expect(requests).toHaveLength(3);

    const startExpected = buildTurnTimeReminderText(
      new Date("2026-12-20T10:00:00Z"),
      0,
      "UTC",
    );
    expect(requests[0].messages.at(-1)).toEqual({
      role: "user",
      content: formatTailReminder(startExpected),
    });
    expect(requests[0].messages.filter(containsReminder)).toHaveLength(1);

    // Thirty minutes in, no new reminder is emitted; the turn-start reminder
    // stays in the history so the previous request's bytes remain the prefix.
    expect(requests[1].messages.slice(0, requests[0].messages.length)).toEqual(
      requests[0].messages,
    );
    expect(requests[1].messages.filter(containsReminder)).toHaveLength(1);

    // One full hour in, a second reminder is appended at the tail. Every
    // earlier message, including the first reminder, is unchanged.
    const hourExpected = buildTurnTimeReminderText(
      new Date("2026-12-20T11:00:00Z"),
      TIME_REMINDER_INTERVAL_MS,
      "UTC",
    );
    expect(requests[2].messages.slice(0, requests[1].messages.length)).toEqual(
      requests[1].messages,
    );
    expect(requests[2].messages.at(-1)).toEqual({
      role: "user",
      content: formatTailReminder(hourExpected),
    });
    expect(requests[2].messages.filter(containsReminder)).toHaveLength(2);
    expect(requests[2].messages.at(-1)?.content).toContain(
      "This turn has been running for 1 hour.",
    );

    // Both reminders live in the persisted history as hidden, append-only
    // entries; visible messages never gain reminder text.
    const hidden = session.history.filter((item) => item.hidden);
    expect(hidden.map((item) => item.message.content)).toEqual([
      formatTailReminder(startExpected),
      formatTailReminder(hourExpected),
    ]);
    expect(
      session.history
        .filter((item) => !item.hidden)
        .some((item) => containsReminder(item)),
    ).toBe(false);
    // The turn was closed, so no stale turn runtime survives it.
    expect(injector.elapsedMs()).toBeNull();
  });

  it("wires the default injector into an ordinary turn", async () => {
    vi.useFakeTimers();
    try {
      vi.setSystemTime(new Date("2026-12-20T10:00:00Z"));
      const requests: any[] = [];
      const api = {
        chatCompletionStream: vi.fn().mockImplementation(async function* (
          request: any,
        ) {
          requests.push({
            ...request,
            messages: request.messages.map((message: any) => ({
              ...message,
            })),
          });
          yield contentChunk("done");
        }),
      } as unknown as BaseLlmApi;

      await streamChatResponse(
        session.history,
        model,
        api,
        new AbortController(),
      );

      expect(requests).toHaveLength(1);
      const content = String(requests[0].messages.at(-1)?.content ?? "");
      expect(content).toContain("<system-reminder>");
      expect(content).toMatch(/Current time: \d{4}-\d{2}-\d{2} \d{2}:\d{2}/);
      expect(content).toContain(
        "This turn has been running for under 1 minute.",
      );
      expect(session.history.filter((item) => item.hidden)).toHaveLength(1);
    } finally {
      vi.useRealTimers();
    }
  });

  it("keeps the reminder in history across turns and appends the next turn's reminder", async () => {
    const firstRequests: any[] = [];
    const firstInjector = new TurnTimeInjector({
      monotonic: () => clock.monotonic,
      now: () => clock.wall,
      timeZone: "UTC",
    });
    const answerApi = (requests: any[]): BaseLlmApi =>
      ({
        chatCompletionStream: vi.fn().mockImplementation(async function* (
          request: any,
        ) {
          requests.push({
            ...request,
            messages: request.messages.map((message: any) => ({ ...message })),
          });
          yield contentChunk("done");
        }),
      }) as unknown as BaseLlmApi;

    await streamChatResponse(
      session.history,
      model,
      answerApi(firstRequests),
      new AbortController(),
      undefined,
      false,
      undefined,
      { turnTimeInjector: firstInjector },
    );

    const firstReminder = session.history.find((item) => item.hidden);
    expect(firstReminder).toBeDefined();
    session.history.push({
      message: { role: "user", content: "Again" },
      contextItems: [],
    });
    clock.wall = Date.parse("2026-12-20T10:05:00Z");
    const secondRequests: any[] = [];
    const secondInjector = new TurnTimeInjector({
      monotonic: () => clock.monotonic,
      now: () => clock.wall,
      timeZone: "UTC",
    });

    await streamChatResponse(
      session.history,
      model,
      answerApi(secondRequests),
      new AbortController(),
      undefined,
      false,
      undefined,
      { turnTimeInjector: secondInjector },
    );

    const secondReminder = session.history.filter((item) => item.hidden).at(-1);
    expect(session.history.filter((item) => item.hidden)).toHaveLength(2);
    expect(secondReminder).not.toBe(firstReminder);
    expect(
      secondRequests[0].messages.slice(0, firstRequests[0].messages.length),
    ).toEqual(firstRequests[0].messages);
    expect(secondRequests[0].messages.at(-1)).toEqual({
      role: "user",
      content: secondReminder?.message.content,
    });
  });

  it("does not duplicate a reminder when a length refusal retries the round", async () => {
    const requests: any[] = [];
    const injector = new TurnTimeInjector({
      monotonic: () => clock.monotonic,
      now: () => clock.wall,
      timeZone: "UTC",
    });
    let calls = 0;
    const api = {
      chatCompletionStream: vi.fn().mockImplementation(async function* (
        request: any,
      ) {
        requests.push({
          ...request,
          messages: request.messages.map((message: any) => ({ ...message })),
        });
        calls += 1;
        if (calls === 1) {
          throw new Error("400 prompt is too long: 210000 tokens > 200000");
        }
        yield contentChunk("recovered");
      }),
    } as unknown as BaseLlmApi;

    const response = await streamChatResponse(
      session.history,
      model,
      api,
      new AbortController(),
      undefined,
      false,
      undefined,
      { turnTimeInjector: injector },
    );

    expect(response).toContain("recovered");
    expect(requests).toHaveLength(2);
    expect(requests[0].messages.filter(containsReminder)).toHaveLength(1);
    expect(requests[1].messages).toEqual(requests[0].messages);
    expect(session.history.filter((item) => item.hidden)).toHaveLength(1);
  });

  it("does not inject time reminders into a compaction request", async () => {
    const requests: any[] = [];
    const injector = new TurnTimeInjector({
      monotonic: () => clock.monotonic,
      now: () => clock.wall,
      timeZone: "UTC",
    });

    await streamChatResponse(
      session.history,
      model,
      {
        chatCompletionStream: vi.fn().mockImplementation(async function* (
          request: any,
        ) {
          requests.push({
            ...request,
            messages: request.messages.map((message: any) => ({
              ...message,
            })),
          });
          yield contentChunk("summary");
        }),
      } as unknown as BaseLlmApi,
      new AbortController(),
      undefined,
      true,
      undefined,
      { turnTimeInjector: injector },
    );

    expect(requests).toHaveLength(1);
    expect(containsReminder(requests[0].messages)).toBe(false);
    expect(session.history.some((item) => item.hidden)).toBe(false);
    expect(session.history).toHaveLength(1);
    expect(injector.elapsedMs()).toBeNull();
  });

  it("adds only the current plan step to the first request of a turn", async () => {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-plan-reminder-"));
    try {
      const dir = path.join(root, ".tnt", "plans");
      fs.mkdirSync(dir, { recursive: true });
      fs.writeFileSync(
        path.join(dir, "plan.md"),
        "# Plan\n\nLong background prose that must not be re-sent.\n\n- [x] Read the code\n- [ ] Fix the parser\n- [ ] Run the tests\n",
      );
      const requests: any[] = [];
      await runInWorkspaceScope(root, () =>
        streamChatResponse(
          session.history,
          model,
          {
            chatCompletionStream: vi.fn().mockImplementation(async function* (
              request: any,
            ) {
              requests.push({
                ...request,
                messages: request.messages.map((message: any) => ({
                  ...message,
                })),
              });
              yield contentChunk("done");
            }),
          } as unknown as BaseLlmApi,
          new AbortController(),
        ),
      );

      expect(requests).toHaveLength(1);
      const reminder = JSON.stringify(requests[0].messages);
      expect(reminder).toContain("Plan progress: 1/3 steps done.");
      expect(reminder).toContain("Current step #2: Fix the parser");
      expect(reminder).not.toContain("Long background prose");
      expect(reminder).not.toContain("Run the tests");
      const hidden = session.history.filter((item) => item.hidden);
      expect(hidden.map((item) => item.message.content).join("\n")).toContain(
        "Current step #2: Fix the parser",
      );
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });
});
