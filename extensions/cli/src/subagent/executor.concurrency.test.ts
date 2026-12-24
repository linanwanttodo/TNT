import type { ChatHistoryItem } from "core";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { ModelServiceState } from "core/services/types.js";
import { streamChatResponse } from "core/stream/streamChatResponse.js";

import {
  getSessionSubagentBudget,
  resetSessionSubagentBudgets,
} from "core/subagent/budget.js";
import {
  configurePowerPolicyRuntime,
  resetPowerPolicyRuntime,
} from "core/subagent/dispatchScope.js";
import { executeSubAgent } from "core/subagent/executor.js";
import {
  acquireSubagentSlot,
  getActiveSubagentCount,
  getSubagentConcurrencyLimit,
  getTeamMemberConcurrencyLimit,
  releaseSubagentSlot,
  resetSubagentLimiter,
} from "core/subagent/memberLimiter.js";
import type { AgentRunContext } from "core/subagent/runContext.js";

vi.mock("core/stream/streamChatResponse.js", () => ({
  streamChatResponse: vi.fn(),
}));

vi.mock("core/hooks/fireHook.js", () => ({
  fireSubagentStart: vi.fn(async () => ({ blocked: false, results: [] })),
  fireSubagentStop: vi.fn(async () => ({ blocked: false, results: [] })),
  fireTeammateIdle: vi.fn(async () => undefined),
}));

let childSequence = 0;
vi.mock("core/session/index.js", () => ({
  getCurrentSession: vi.fn(() => ({ sessionId: "parent", history: [] })),
  saveSubagentSession: vi.fn(() => {
    childSequence += 1;
    return { sessionId: `child-${childSequence}` };
  }),
  updateSubagentSession: vi.fn((options: { sessionId: string }) => ({
    sessionId: options.sessionId,
    usage: {
      totalCost: 0.5,
      promptTokens: 100,
      completionTokens: 10,
      promptTokensDetails: { cachedTokens: 0, cacheWriteTokens: 0 },
    },
  })),
  getSessionActiveTeam: vi.fn(() => undefined),
  getCurrentTeamRunMember: vi.fn(() => undefined),
  startTeamMemberRun: vi.fn(),
  finishTeamMemberRun: vi.fn(),
}));

vi.mock("core/utils/cli.js", () => ({
  escapeEvents: { on: vi.fn(), removeListener: vi.fn() },
}));

vi.mock("core/util/log.js", () => ({
  logger: { debug: vi.fn(), info: vi.fn(), warn: vi.fn(), error: vi.fn() },
}));

vi.mock("../services/index.js", () => ({
  services: {
    systemMessage: { getSystemMessage: vi.fn(async () => "base prompt") },
    toolPermissions: {
      getState: vi.fn(() => ({
        currentMode: "default",
        permissions: { policies: [{ tool: "*", permission: "allow" }] },
      })),
    },
  },
}));

const parent: AgentRunContext = {
  id: "parent",
  parentContext: undefined,
  delegationDepth: 0,
  systemMessage: "base prompt",
  permissions: { policies: [{ tool: "*", permission: "allow" }] },
  mode: "default",
  abortSignal: new AbortController().signal,
  advertise: {
    permissions: { policies: [{ tool: "*", permission: "allow" }] },
    isHeadless: false,
    mode: "default",
  },
};

const agent = {
  model: {
    name: "worker",
    model: "claude-sonnet-4-6",
    chatOptions: { baseSystemMessage: "do the work" },
  },
  llmApi: {},
} as unknown as ModelServiceState;

function answer(content: string) {
  return async (chatHistory: ChatHistoryItem[]) => {
    chatHistory.push({
      message: { role: "assistant", content },
      contextItems: [],
    });
    return content;
  };
}

describe("executeSubAgent global concurrency and usage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    childSequence = 0;
    resetSessionSubagentBudgets();
  });

  afterEach(() => {
    resetSubagentLimiter(8);
    resetSessionSubagentBudgets();
    resetPowerPolicyRuntime();
  });

  it("holds one global slot for the outermost run and reports usage", async () => {
    resetSubagentLimiter(1);
    let activeDuringRun = -1;
    vi.mocked(streamChatResponse).mockImplementation(async (chatHistory) => {
      activeDuringRun = getActiveSubagentCount();
      return answer("done")(chatHistory as ChatHistoryItem[]);
    });

    const result = await executeSubAgent({
      agent,
      prompt: "outer task",
      parentSessionId: "parent",
      parentContext: parent,
      abortController: new AbortController(),
    });

    expect(result.success).toBe(true);
    expect(activeDuringRun).toBe(1);
    expect(getActiveSubagentCount()).toBe(0);
    expect(result.usage).toEqual({
      promptTokens: 100,
      completionTokens: 10,
      costUsd: 0.5,
      sessionId: "child-1",
    });
    expect(getSessionSubagentBudget("parent")?.costUsd).toBeCloseTo(0.5);
    expect(getSessionSubagentBudget("parent")?.tokens).toBe(110);
  });

  it("lets a nested dispatch run while the lead holds the only slot", async () => {
    resetSubagentLimiter(1);
    vi.mocked(streamChatResponse).mockImplementation(
      async (chatHistory: ChatHistoryItem[]) => {
        const prompt = String(chatHistory[0]?.message.content ?? "");
        if (prompt.includes("outer task")) {
          // Dispatched from inside the lead's run: no explicit parent
          // context, so the ambient dispatch scope marks it nested. With a
          // global ceiling of 1 this deadlocks if the member also queues
          // for a global slot.
          const inner = await executeSubAgent({
            agent,
            prompt: "inner task",
            parentSessionId: "parent",
            abortController: new AbortController(),
          });
          expect(inner.success).toBe(true);
          expect(getActiveSubagentCount()).toBe(1);
          return answer("outer done")(chatHistory);
        }
        return answer("inner done")(chatHistory);
      },
    );

    const result = await executeSubAgent({
      agent,
      prompt: "outer task",
      parentSessionId: "parent",
      parentContext: parent,
      maxDelegationDepth: 2,
      abortController: new AbortController(),
    });

    expect(result.success).toBe(true);
    expect(result.response).toBe("outer done");
    expect(getActiveSubagentCount()).toBe(0);
    // Both the lead and the member booked their spend to the session.
    expect(getSessionSubagentBudget("parent")?.costUsd).toBeCloseTo(1);
    expect(getSessionSubagentBudget("parent")?.tokens).toBe(220);
  });

  it("applies the low-battery cap to dispatches at executor entry", async () => {
    resetPowerPolicyRuntime();
    configurePowerPolicyRuntime({
      getPowerState: async () => ({
        percent: 20,
        charging: false,
        plugged: false,
        source: "battery",
      }),
      now: () => 0,
      warn: vi.fn(),
    });
    let subagentLimitDuringRun = -1;
    let memberLimitDuringRun = -1;
    vi.mocked(streamChatResponse).mockImplementation(
      async (chatHistory: ChatHistoryItem[]) => {
        subagentLimitDuringRun = getSubagentConcurrencyLimit();
        memberLimitDuringRun = getTeamMemberConcurrencyLimit();
        return answer("done")(chatHistory);
      },
    );

    const result = await executeSubAgent({
      agent,
      prompt: "low battery task",
      parentSessionId: "parent",
      parentContext: parent,
      abortController: new AbortController(),
    });

    expect(result.success).toBe(true);
    expect(subagentLimitDuringRun).toBe(2);
    expect(memberLimitDuringRun).toBe(2);
  });

  it("settles as cancelled when aborted while queued for a slot", async () => {
    resetSubagentLimiter(1);
    await acquireSubagentSlot();
    vi.mocked(streamChatResponse).mockImplementation(answer("never runs"));

    const abortController = new AbortController();
    const pending = executeSubAgent({
      agent,
      prompt: "queued task",
      parentSessionId: "parent",
      parentContext: parent,
      abortController,
    });
    // Let the dispatch reach the queue, then cancel it there.
    await new Promise((resolve) => setTimeout(resolve, 10));
    abortController.abort();

    const result = await pending;
    expect(result.success).toBe(false);
    expect(result.error).toMatch(/cancelled by the user/i);
    expect(streamChatResponse).not.toHaveBeenCalled();

    releaseSubagentSlot();
    expect(getActiveSubagentCount()).toBe(0);
  });
});
