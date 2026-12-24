import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const executeMock = vi.hoisted(() => vi.fn());

vi.mock("core/subagent/executor.js", () => ({
  executeSubAgent: executeMock,
}));

import { services } from "../services/index.js";
import { serviceContainer } from "core/services/ServiceContainer.js";
import type { ModelServiceState } from "core/services/types.js";
import { SERVICE_NAMES } from "core/services/types.js";

import { peerTool } from "core/tools/peer.js";
import { getAllAvailableTools } from "core/tools/registry.js";

const sessionModel = {
  name: "work-model",
  provider: "openai",
  model: "model-x",
  roles: ["chat"],
  chatOptions: {},
} as any;

function modelState(): ModelServiceState {
  return {
    llmApi: null,
    model: sessionModel,
    assistant: { models: [] },
  } as unknown as ModelServiceState;
}

beforeEach(() => {
  executeMock.mockReset();
  executeMock.mockImplementation(async (options: any) => ({
    success: true,
    response:
      options.agent.model.name === "peer-lead"
        ? "Lead synthesis text."
        : `${options.agent.model.name} conclusion`,
  }));
  serviceContainer.registerValue(SERVICE_NAMES.MODEL, modelState() as never);
  serviceContainer.registerValue(SERVICE_NAMES.MCP, {
    connections: [],
    tools: [],
  } as never);
  vi.spyOn(services.chatHistory, "getSessionId").mockReturnValue(
    "parent-session-id",
  );
  vi.spyOn(services.chatHistory, "addToolResult").mockReturnValue(undefined);
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe("Peer tool", () => {
  it("is offered with delegation and withheld at the depth limit", async () => {
    const offered = (await getAllAvailableTools(false, true)).map(
      (tool) => tool.name,
    );
    expect(offered).toContain("Peer");
    const withheld = (await getAllAvailableTools(false, false)).map(
      (tool) => tool.name,
    );
    expect(withheld).not.toContain("Peer");
  });

  it("runs same-model replicas through the subagent executor", async () => {
    const tool = await peerTool();
    const result = await tool.run(
      { task: "Which queue design?", replicas: 2, rounds: 1 },
      { toolCallId: "call-1", parallelToolCallCount: 1 },
    );
    expect(typeof result).toBe("string");
    expect(result as string).toContain("Peer exploration completed");
    expect(result as string).toContain("Lead synthesis text.");

    expect(executeMock).toHaveBeenCalledTimes(3);
    const names = executeMock.mock.calls.map(
      (call) => call[0].agent.model.name,
    );
    expect(names).toEqual(
      expect.arrayContaining(["peer-1", "peer-2", "peer-lead"]),
    );
    for (const call of executeMock.mock.calls) {
      const options = call[0];
      // Same model as the session, renamed - not a configured subagent.
      expect(options.agent.model.model).toBe("model-x");
      expect(options.parentSessionId).toBe("parent-session-id");
      expect(options.restriction).toBe("no-writes");
      expect(options.deniedTools).toContain("Peer");
      expect(options.deniedTools).toContain("Subagent");
      expect(options.deniedTools).toContain("Delete");
      expect(options.maxTurns).toBe(40);
    }
  });

  it("refuses an over-budget plan without dispatching anything", async () => {
    const tool = await peerTool();
    const result = await tool.run(
      { task: "q", replicas: 5, rounds: 3, max_total_calls: 4 },
      { toolCallId: "call-2", parallelToolCallCount: 1 },
    );
    expect(result as string).toContain("not run");
    expect(result as string).toContain("No calls were made");
    expect(executeMock).not.toHaveBeenCalled();
  });

  it("reports replica failure in the digest instead of hiding it", async () => {
    executeMock.mockImplementation(async (options: any) => {
      if (options.agent.model.name === "peer-2") {
        return { success: false, response: "", error: "provider down" };
      }
      return {
        success: true,
        response:
          options.agent.model.name === "peer-lead" ? "synthesis" : "conclusion",
      };
    });
    const tool = await peerTool();
    const result = (await tool.run(
      { task: "q", replicas: 2, rounds: 1 },
      { toolCallId: "call-3", parallelToolCallCount: 1 },
    )) as string;
    expect(result).toContain("Peer exploration partial");
    expect(result).toContain("peer-2 [failed");
    expect(result).toContain("provider down");
  });

  it("fans the parent turn's abort out to replicas in flight", async () => {
    const controller = new AbortController();
    const replicaControllers: AbortController[] = [];
    executeMock.mockImplementation(async (options: any) => {
      replicaControllers.push(options.abortController);
      await new Promise((resolve) => {
        options.abortController.signal.addEventListener("abort", resolve, {
          once: true,
        });
      });
      return { success: false, response: "", error: "cancelled" };
    });
    const tool = await peerTool();
    const running = tool.run(
      { task: "q", replicas: 2, rounds: 1 },
      {
        toolCallId: "call-4",
        parallelToolCallCount: 1,
        signal: controller.signal,
      },
    );
    await new Promise((resolve) => setTimeout(resolve, 20));
    controller.abort();
    const result = (await running) as string;
    expect(result).toContain("Peer exploration cancelled");
    expect(replicaControllers.every((entry) => entry.signal.aborted)).toBe(
      true,
    );
  });
});
