import type { ChatHistoryItem } from "core/index.js";
import { convertToUnifiedHistory } from "core/util/messageConversion.js";
import { beforeEach, describe, expect, it, vi } from "vitest";

const sessionState = vi.hoisted(() => ({
  generation: 0,
  session: { sessionId: "async-compact", history: [] as any[] },
  compactCalls: 0,
  compactDelayMs: 60,
  usage: 0,
  trigger: 1000,
}));

vi.mock("core/stream/summarizeWithEngine.js", () => ({
  summarizeWithEngine: vi.fn(async () => "SUMMARY"),
}));

vi.mock("core/engine/context.js", () => ({
  registerDefaultEngineServices: () => {},
  engineServices: () => ({
    session: undefined,
    systemMessage: { getSystemMessage: async () => "sys" },
    toolPermissions: { getState: () => ({ currentMode: "auto" }) },
  }),
}));

vi.mock("core/cache/promptCacheKey.js", () => ({
  currentPromptCacheKey: () => undefined,
}));

vi.mock("core/compaction/measuredContext.js", () => ({
  measuredRequestFor: () => undefined,
}));

vi.mock("core/hooks/fireHook.js", () => ({
  firePreCompact: async () => ({ blocked: false, results: [] }),
}));

vi.mock("core/compaction/index.js", () => ({
  compactChatHistory: vi.fn(async (history: ChatHistoryItem[]) => {
    sessionState.compactCalls++;
    await new Promise((resolve) =>
      setTimeout(resolve, sessionState.compactDelayMs),
    );
    return {
      compactedHistory: [
        history[0],
        {
          message: { role: "assistant", content: "SUMMARY" },
          contextItems: [],
          conversationSummary: "SUMMARY",
        },
      ],
      compactionIndex: 1,
      compactionContent: "SUMMARY",
    };
  }),
  compactionUsage: vi.fn(() => ({
    inputTokens: sessionState.usage,
    compactAtTokens: sessionState.trigger,
    contextLimit: 200_000,
  })),
  findCompactionIndex: vi.fn((history: ChatHistoryItem[]) =>
    history.findIndex((h) => h.conversationSummary !== undefined) === -1
      ? null
      : history.findIndex((h) => h.conversationSummary !== undefined),
  ),
  shouldAutoCompact: vi.fn(
    ({ chatHistory }: { chatHistory: ChatHistoryItem[] }) =>
      // Over the trigger only while the long raw history is installed.
      chatHistory.length > 4 &&
      chatHistory.every((h) => h.conversationSummary === undefined),
  ),
  getAutoCompactMessage: vi.fn(() => "Compacting..."),
}));

vi.mock("core/session/index.js", () => ({
  getCurrentSession: vi.fn(() => sessionState.session),
  getSessionHistoryGeneration: vi.fn(() => sessionState.generation),
  getSessionPromptProfile: vi.fn(() => undefined),
  replaceSessionHistoryIfGeneration: vi.fn((generation, history) => {
    if (sessionState.generation !== generation) return false;
    sessionState.session.history = history;
    sessionState.generation++;
    return true;
  }),
}));

vi.mock("core/utils/tokenizer.js", () => ({
  countChatHistoryItemTokens: vi.fn(() => 100),
  getModelContextLimit: vi.fn(() => 8192),
}));

vi.mock("core/util/log.js", () => ({
  logger: { info: vi.fn(), debug: vi.fn(), error: vi.fn(), warn: vi.fn() },
}));

import {
  cancelAsyncCompaction,
  getAsyncCompactionStatus,
  handleAutoCompaction,
} from "core/stream/streamChatResponse.autoCompaction.js";

const model = { provider: "openai", name: "m", model: "m" } as any;
const llmApi = {} as any;

function longHistory(): ChatHistoryItem[] {
  return convertToUnifiedHistory([
    { role: "system", content: "sys" },
    { role: "user", content: "u1" },
    { role: "assistant", content: "a1" },
    { role: "user", content: "u2" },
    { role: "assistant", content: "a2" },
    { role: "user", content: "u3" },
  ]);
}

describe("background-prepared compaction", () => {
  beforeEach(() => {
    sessionState.generation = 0;
    sessionState.session = { sessionId: "async-compact", history: [] };
    sessionState.compactCalls = 0;
    sessionState.compactDelayMs = 60;
    sessionState.usage = 0;
    cancelAsyncCompaction(sessionState.session as never);
  });

  it("prepares past 70% without blocking, then swaps in at the trigger with the tail appended", async () => {
    const history = longHistory();
    sessionState.session.history = history;
    // 75% of the trigger, still under it: prepare, do not compact.
    // shouldAutoCompact mock keys off length, so use a short history for
    // the prepare round and grow it before the trigger round.
    const snapshot = history.slice(0, 4);
    sessionState.usage = 750;
    const started = Date.now();
    const prepareRound = await handleAutoCompaction(snapshot, model, llmApi, {
      systemMessage: "sys",
    });
    const prepareMs = Date.now() - started;
    expect(prepareRound.wasCompacted).toBe(false);
    expect(prepareMs).toBeLessThan(50);
    expect(getAsyncCompactionStatus(sessionState.session as never).status).toBe(
      "preparing",
    );

    // Foreground continues; new items arrive while summarizing.
    await new Promise((resolve) => setTimeout(resolve, 90));
    expect(getAsyncCompactionStatus(sessionState.session as never).status).toBe(
      "ready",
    );

    sessionState.usage = 1200;
    const swapStarted = Date.now();
    const swapped = await handleAutoCompaction(history, model, llmApi, {
      systemMessage: "sys",
    });
    const swapMs = Date.now() - swapStarted;
    expect(swapped.wasCompacted).toBe(true);
    expect(swapped.summarized).toBe(true);
    // One summary call total: the swap itself made none.
    expect(sessionState.compactCalls).toBe(1);
    expect(swapMs).toBeLessThan(50);
    // Summary + verbatim tail (u2/a2/u3 arrived after the snapshot).
    const contents = swapped.chatHistory.map((h) => h.message.content);
    expect(contents).toEqual(["sys", "SUMMARY", "a2", "u3"]);
  });

  it("falls back to synchronous compaction when preparation fails", async () => {
    const history = longHistory();
    sessionState.session.history = history;
    const { compactChatHistory } = await import("core/compaction/index.js");
    vi.mocked(compactChatHistory).mockRejectedValueOnce(
      new Error("summarizer down"),
    );
    sessionState.usage = 750;
    await handleAutoCompaction(history.slice(0, 4), model, llmApi, {
      systemMessage: "sys",
    });
    await new Promise((resolve) => setTimeout(resolve, 90));
    expect(getAsyncCompactionStatus(sessionState.session as never).status).toBe(
      "failed",
    );

    sessionState.usage = 1200;
    const result = await handleAutoCompaction(history, model, llmApi, {
      systemMessage: "sys",
    });
    expect(result.wasCompacted).toBe(true);
    expect(sessionState.compactCalls).toBe(1); // the synchronous retry
  });

  it("stop cancels the background summary", async () => {
    const history = longHistory();
    sessionState.session.history = history;
    sessionState.usage = 750;
    await handleAutoCompaction(history.slice(0, 4), model, llmApi, {
      systemMessage: "sys",
    });
    expect(getAsyncCompactionStatus(sessionState.session as never).status).toBe(
      "preparing",
    );
    const controller = new AbortController();
    controller.abort();
    await handleAutoCompaction(history, model, llmApi, {
      systemMessage: "sys",
      abortController: controller,
    });
    expect(getAsyncCompactionStatus(sessionState.session as never).status).toBe(
      "idle",
    );
  });
});
