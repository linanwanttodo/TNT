import { describe, expect, it, vi } from "vitest";

import type { ModelServiceState } from "core/services/types.js";
import type { TeamDefinition } from "core/team/loader.js";
import { resolveAgentState } from "core/tools/subagent.js";

import { createWorkflowDispatch } from "core/workflow/host.js";

const sessionModel = {
  name: "main-model",
  provider: "openai",
  model: "gpt-main",
  roles: ["chat"],
};
const cheapModel = {
  name: "cheap-model",
  provider: "openai",
  model: "gpt-cheap",
  roles: ["chat"],
};
const state = {
  model: sessionModel,
  llmApi: null,
  assistant: { models: [sessionModel, cheapModel] },
} as unknown as ModelServiceState;

const roster: TeamDefinition[] = [
  {
    name: "dev",
    lead: {
      name: "lead",
      description: "lead",
      team: "dev",
      lead: true,
      systemMessage: "lead persona",
      source: "default",
    },
    members: [
      {
        name: "reviewer",
        description: "reviews",
        team: "dev",
        lead: false,
        restriction: "readonly",
        deniedTools: ["Browser"],
        systemMessage: "reviewer persona",
        source: "default",
      },
    ],
  },
];

function harness() {
  const execute = vi.fn(async (_options: never) => ({
    success: true,
    response: "done",
    usage: {
      promptTokens: 10,
      completionTokens: 5,
      costUsd: 0.01,
      sessionId: "child-1",
    },
  }));
  const dispatch = createWorkflowDispatch({
    resolveAgentState,
    modelServiceState: async () => state,
    parentSessionId: () => "parent-1",
    execute: execute as never,
    teams: () => roster,
    activeTeamName: () => undefined,
  });
  return { dispatch, execute };
}

describe("workflow host dispatch", () => {
  it("dispatches a general-purpose agent on the session model by default", async () => {
    const { dispatch, execute } = harness();
    const outcome = await dispatch(
      { prompt: "look at the code", attempt: 1 },
      new AbortController().signal,
    );
    expect(outcome.text).toBe("done");
    expect(outcome.sessionId).toBe("child-1");
    expect(outcome.usage).toEqual({
      promptTokens: 10,
      completionTokens: 5,
      costUsd: 0.01,
    });
    const options = execute.mock.calls[0][0] as never as {
      agent: { model: { name: string; model: string } };
      parentSessionId: string;
    };
    expect(options.agent.model.name).toBe("general-purpose");
    expect(options.agent.model.model).toBe("gpt-main");
    expect(options.parentSessionId).toBe("parent-1");
  });

  it("overrides the model by name and keeps the roster persona", async () => {
    const { dispatch, execute } = harness();
    await dispatch(
      {
        prompt: "review this",
        agentType: "reviewer",
        model: "cheap-model",
        attempt: 1,
      },
      new AbortController().signal,
    );
    const options = execute.mock.calls[0][0] as never as {
      agent: {
        model: {
          name: string;
          model: string;
          chatOptions?: { baseSystemMessage?: string };
        };
      };
      allowedTools?: string[];
    };
    expect(options.agent.model.model).toBe("gpt-cheap");
    expect(options.agent.model.name).toBe("reviewer");
    expect(options.agent.model.chatOptions?.baseSystemMessage).toContain(
      "reviewer persona",
    );
    // Borrowed from a non-active roster: the host narrows the toolset
    // itself, so readonly + deniedTools hold even though the executor
    // cannot see this member.
    expect(options.allowedTools).toBeDefined();
    expect(options.allowedTools).not.toContain("Edit");
    expect(options.allowedTools).not.toContain("Delete");
    expect(options.allowedTools).not.toContain("NotebookEdit");
    expect(options.allowedTools).not.toContain("Exit");
    expect(options.allowedTools).not.toContain("Bash");
    expect(options.allowedTools).not.toContain("Browser");
    expect(options.allowedTools).toContain("Read");
    // Nested workflows are impossible: the child never holds Workflow.
    expect(options.allowedTools).not.toContain("Workflow");
  });

  it("rejects an unknown model instead of falling back silently", async () => {
    const { dispatch, execute } = harness();
    await expect(
      dispatch(
        { prompt: "x", model: "no-such-model", attempt: 1 },
        new AbortController().signal,
      ),
    ).rejects.toThrow(/Unknown workflow model "no-such-model"/);
    expect(execute).not.toHaveBeenCalled();
  });

  it("rejects an unknown agentType and lists what exists", async () => {
    const { dispatch, execute } = harness();
    await expect(
      dispatch(
        { prompt: "x", agentType: "ghost", attempt: 1 },
        new AbortController().signal,
      ),
    ).rejects.toThrow(/Unknown workflow agentType "ghost".*reviewer/);
    expect(execute).not.toHaveBeenCalled();
  });

  it("passes worktree isolation and abort through", async () => {
    const { dispatch, execute } = harness();
    const controller = new AbortController();
    controller.abort();
    await dispatch(
      { prompt: "x", isolation: "worktree", attempt: 1 },
      controller.signal,
    );
    const options = execute.mock.calls[0][0] as never as {
      isolation?: string;
      abortController: AbortController;
    };
    expect(options.isolation).toBe("worktree");
    expect(options.abortController.signal.aborted).toBe(true);
  });

  it("rejects unsupported isolation and failed agents", async () => {
    const { dispatch } = harness();
    await expect(
      dispatch(
        { prompt: "x", isolation: "container", attempt: 1 },
        new AbortController().signal,
      ),
    ).rejects.toThrow(/Unsupported workflow isolation/);

    const failing = createWorkflowDispatch({
      resolveAgentState,
      modelServiceState: async () => state,
      parentSessionId: () => "parent-1",
      execute: (async () => ({
        success: false,
        response: "",
        error: "boom",
      })) as never,
      teams: () => roster,
      activeTeamName: () => undefined,
    });
    await expect(
      failing({ prompt: "x", attempt: 1 }, new AbortController().signal),
    ).rejects.toThrow("boom");
  });

  it("carries failed-agent usage on the rejection for budget booking", async () => {
    const failing = createWorkflowDispatch({
      resolveAgentState,
      modelServiceState: async () => state,
      parentSessionId: () => "parent-1",
      execute: (async () => ({
        success: false,
        response: "",
        error: "boom",
        usage: {
          promptTokens: 40,
          completionTokens: 10,
          costUsd: 1.2,
          sessionId: "child-9",
        },
      })) as never,
      teams: () => roster,
      activeTeamName: () => undefined,
    });
    const error = await failing(
      { prompt: "x", attempt: 1 },
      new AbortController().signal,
    ).then(
      () => null,
      (e: unknown) => e as Error & { usage?: unknown },
    );
    expect(error?.message).toBe("boom");
    expect(error?.usage).toEqual({
      promptTokens: 40,
      completionTokens: 10,
      costUsd: 1.2,
    });
  });
});

describe("workflow host progress reporting", () => {
  it("reports resolved model, output deltas and tool calls, and returns detail", async () => {
    const execute = vi.fn(async (options: never) => {
      const opts = options as unknown as {
        onOutputUpdate: (output: string) => void;
        onHistoryUpdate: (history: unknown[]) => void;
      };
      opts.onHistoryUpdate([
        {
          message: { role: "assistant", content: "" },
          contextItems: [],
          toolCallStates: [
            {
              toolCallId: "call-1",
              toolCall: { function: { name: "Read" } },
              status: "calling",
            },
          ],
        },
      ]);
      opts.onOutputUpdate("partial");
      opts.onOutputUpdate("partial answer");
      opts.onHistoryUpdate([
        {
          message: { role: "assistant", content: "" },
          contextItems: [],
          toolCallStates: [
            {
              toolCallId: "call-1",
              toolCall: { function: { name: "Read" } },
              status: "done",
            },
          ],
        },
      ]);
      return {
        success: true,
        response: "partial answer",
        usage: {
          promptTokens: 10,
          completionTokens: 5,
          costUsd: 0.01,
          sessionId: "child-9",
        },
      };
    });
    const dispatch = createWorkflowDispatch({
      resolveAgentState,
      modelServiceState: async () => state,
      parentSessionId: () => "parent-1",
      execute: execute as never,
      teams: () => roster,
      activeTeamName: () => undefined,
    });
    const reports: unknown[] = [];
    const outcome = await dispatch(
      { prompt: "look", attempt: 1 },
      new AbortController().signal,
      (progress: unknown) => reports.push(progress),
    );
    expect(reports).toEqual([
      { model: "gpt-main" },
      { toolCall: { id: "call-1", name: "Read", status: "running" } },
      { outputDelta: "partial" },
      { outputDelta: " answer" },
      { toolCall: { id: "call-1", name: "Read", status: "completed" } },
    ]);
    expect(outcome).toMatchObject({
      sessionId: "child-9",
      sessionOpenable: true,
      model: "gpt-main",
      toolCalls: [{ id: "call-1", name: "Read", status: "completed" }],
    });
  });
});

describe("workflow host schema passthrough", () => {
  it("tells the subagent the output schema it will be validated against", async () => {
    const { dispatch, execute } = harness();
    await dispatch(
      {
        prompt: "count the files",
        attempt: 1,
        schema: {
          type: "object",
          properties: { count: { type: "number" } },
          required: ["count"],
        },
      },
      new AbortController().signal,
    );
    const options = execute.mock.calls[0][0] as never as { prompt: string };
    expect(options.prompt).toContain("count the files");
    expect(options.prompt).toContain("JSON Schema");
    expect(options.prompt).toContain('"count"');
    expect(options.prompt).toContain("single JSON value");
  });
});

describe("workflow host bound team", () => {
  it("resolves same-named members only inside the bound roster", async () => {
    const other: TeamDefinition = {
      name: "other",
      lead: {
        name: "lead",
        description: "lead",
        team: "other",
        lead: true,
        systemMessage: "other lead",
        source: "default",
      },
      members: [
        {
          name: "reviewer",
          description: "reviews",
          team: "other",
          lead: false,
          systemMessage: "other reviewer persona",
          source: "default",
        },
      ],
    };
    const execute = vi.fn(async (_options: never) => ({
      success: true,
      response: "done",
      usage: { promptTokens: 1, completionTokens: 1, costUsd: 0.01 },
    }));
    const dispatch = createWorkflowDispatch({
      resolveAgentState,
      boundTeam: roster[0],
      modelServiceState: async () => state,
      parentSessionId: () => "parent-1",
      execute: execute as never,
      // Even with the other roster listed first and active, the bound
      // team wins.
      teams: () => [other, ...roster],
      activeTeamName: () => "other",
    });
    await dispatch(
      { prompt: "review", agentType: "reviewer", attempt: 1 },
      new AbortController().signal,
    );
    const options = execute.mock.calls[0][0] as never as {
      agent: { model: { chatOptions?: { baseSystemMessage?: string } } };
      allowedTools?: string[];
    };
    expect(options.agent.model.chatOptions?.baseSystemMessage).toContain(
      "reviewer persona",
    );
    expect(options.agent.model.chatOptions?.baseSystemMessage).not.toContain(
      "other reviewer persona",
    );
    // Bound team counts as active, so the executor re-resolves the
    // member itself (no host-side narrowed allowlist).
    expect(options.allowedTools).toBeUndefined();
  });
});
