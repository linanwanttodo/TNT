import type { ChatHistoryItem } from "core";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { ModelServiceState } from "core/services/types.js";
import { streamChatResponse } from "core/stream/streamChatResponse.js";

import { executeSubAgent } from "core/subagent/executor.js";
import type { AgentRunContext } from "core/subagent/runContext.js";

vi.mock("core/stream/streamChatResponse.js", () => ({
  streamChatResponse: vi.fn(),
}));

vi.mock("core/hooks/fireHook.js", () => ({
  fireSubagentStart: vi.fn(async () => ({ blocked: false, results: [] })),
  fireSubagentStop: vi.fn(async () => ({ blocked: false, results: [] })),
}));

vi.mock("core/session/index.js", () => ({
  getCurrentSession: vi.fn(() => ({ sessionId: "parent", history: [] })),
  saveSubagentSession: vi.fn(() => ({ sessionId: "child-session" })),
  updateSubagentSession: vi.fn((options: { sessionId: string }) => ({
    sessionId: options.sessionId,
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

/**
 * The verdict is read where the report is assembled, so every caller of the
 * executor - the delegation tool and the `agent` hook alike - gets it without
 * re-reading prose.
 */
describe("executeSubAgent verdict", () => {
  const agent = {
    model: {
      name: "verification",
      chatOptions: { baseSystemMessage: "check the work" },
    },
    llmApi: {},
  } as unknown as ModelServiceState;

  beforeEach(() => {
    vi.clearAllMocks();
  });

  function childAnswers(content: string) {
    vi.mocked(streamChatResponse).mockImplementation(
      async (chatHistory: ChatHistoryItem[]) => {
        chatHistory.push({
          message: { role: "assistant", content },
          contextItems: [],
        });
        return content;
      },
    );
  }

  it("reports the verdict the child ended with", async () => {
    childAnswers("tests fail on the boundary input\nVERDICT: FAIL");

    const result = await executeSubAgent({
      agent,
      prompt: "verify the parser change",
      parentSessionId: "parent",
      parentContext: parent,
      abortController: new AbortController(),
    });

    expect(result.success).toBe(true);
    expect(result.verdict).toBe("fail");
  });

  it("leaves the verdict unset when the child wrote no verdict line", async () => {
    childAnswers("the change looks fine to me");

    const result = await executeSubAgent({
      agent,
      prompt: "verify the parser change",
      parentSessionId: "parent",
      parentContext: parent,
      abortController: new AbortController(),
    });

    expect(result.verdict).toBeUndefined();
  });
});
