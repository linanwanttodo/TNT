import type { BaseLlmApi } from "@tnt/openai-adapters";
import type { ChatHistoryItem, ModelDescription, Session } from "core";
import fs from "fs";
import os from "os";
import path from "path";
import { afterEach, describe, expect, it, vi } from "vitest";

const reviewerApis = vi.hoisted(
  () => new Map<string, Record<string, unknown>>(),
);

vi.mock("core/config/index.js", async (importOriginal) => {
  const actual = await importOriginal<typeof import("core/config/index.js")>();
  return {
    ...actual,
    createLlmApi: (model: Record<string, unknown>) => {
      const api = reviewerApis.get(String(model.apiBase ?? ""));
      return api ? (api as never) : actual.createLlmApi(model as never);
    },
  };
});

import { PermissionEngine } from "core/permissions/engine";
import type { AgentEvent } from "core/protocol/agentEvents";
import { BUILT_IN_TOOL_NAMES } from "core/tools/builtInToolNames";
import {
  accumulateSessionUsage,
  compactVsCodeEngineHistory,
  configuredModelDescriptions,
  HostChatHistory,
  HostQuiz,
  modelConfigFor,
  policiesForMode,
  resolveVsCodeEngineTools,
  startVsCodeEngineTurn,
  systemMessageSectionsFor,
  toolsForHost,
  VSCODE_ENGINE_TOOLS,
  type HostQuizRequest,
} from "./VsCodeEngineHost";

const model: ModelDescription = {
  title: "Test Model",
  provider: "openai",
  underlyingProviderName: "openai",
  model: "gpt-4o",
  contextLength: 128_000,
};

const tempDirs: string[] = [];

function tempWorkspace(rules: string): string {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-vscode-engine-"));
  fs.writeFileSync(path.join(dir, "AGENTS.md"), rules);
  tempDirs.push(dir);
  return dir;
}

afterEach(() => {
  for (const dir of tempDirs.splice(0)) {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

function sessionWith(history: ChatHistoryItem[]): Session {
  return {
    sessionId: "session-1",
    title: "Test",
    workspaceDirectory: "/workspace",
    history,
  } as Session;
}

function textOnlyApi(text: string, seen: string[] = []): BaseLlmApi {
  return {
    chatCompletionStream: async function* (request: any) {
      seen.push(String(request?.messages?.[0]?.content ?? ""));
      yield {
        id: "chunk-1",
        object: "chat.completion.chunk",
        created: 0,
        model: model.model,
        choices: [
          {
            index: 0,
            delta: { role: "assistant", content: text },
            finish_reason: null,
          },
        ],
      } as never;
      yield {
        id: "chunk-1",
        object: "chat.completion.chunk",
        created: 0,
        model: model.model,
        choices: [{ index: 0, delta: {}, finish_reason: "stop" }],
        usage: { prompt_tokens: 10, completion_tokens: 2, total_tokens: 12 },
      } as never;
    },
  } as unknown as BaseLlmApi;
}

describe("VsCodeEngineHost", () => {
  it("keeps an existing engine's mid-turn mode authoritative on the next turn", async () => {
    const workspaceRoot = tempWorkspace("");
    const engine = new PermissionEngine({ mode: "plan" });
    const turn = await startVsCodeEngineTurn({
      session: sessionWith([
        { message: { role: "user", content: "hi" }, contextItems: [] },
      ]),
      model,
      mode: "auto",
      agentMode: "agent",
      permissionEngine: engine,
      workspaceRoot,
      emit: () => undefined,
      llmApi: textOnlyApi("done"),
    });
    await turn.controller.done;
    expect(engine.currentMode).toBe("plan");
    expect(turn.currentMode()).toBe("plan");
    engine.dispose();
  });

  it("maps permission modes to the CLI policy tables", () => {
    const defaultPolicies = policiesForMode("default");
    expect(
      defaultPolicies.find((policy) => policy.tool === "Bash")?.permission,
    ).toBe("ask");
    expect(
      policiesForMode("bypassPermissions").every(
        (policy) => policy.permission === "allow",
      ),
    ).toBe(true);
    expect(
      policiesForMode("plan").some((policy) => policy.permission === "ask"),
    ).toBe(true);
  });

  it("offers Todo, AskQuestion and CheckBackgroundJob, allowed in every mode", () => {
    const names = VSCODE_ENGINE_TOOLS.map((tool) => tool.name);
    expect(names).toContain("Todo");
    expect(names).toContain("AskQuestion");
    // Bash can start background jobs in the IDE; checking them must work
    // there too, not only in the CLI.
    expect(names).toContain("CheckBackgroundJob");
    expect(names).toContain("Bash");
    expect(names.length).toBeGreaterThanOrEqual(14);

    for (const mode of ["default", "plan", "acceptEdits", "dontAsk"] as const) {
      const policies = policiesForMode(mode);
      for (const tool of ["Todo", "AskQuestion", "CheckBackgroundJob"]) {
        expect(
          policies.find((policy) => policy.tool === tool)?.permission,
          `${tool} in ${mode}`,
        ).toBe("allow");
      }
    }
    // bypassPermissions is the wildcard table; both tools fall under it.
    expect(policiesForMode("bypassPermissions")).toEqual([
      { tool: "*", permission: "allow", allowUnsafeCalls: true },
    ]);
  });

  it("settles a quiz ask by answer, and refuses a second answer", async () => {
    const requests: HostQuizRequest[] = [];
    const settled: string[] = [];
    const quiz = new HostQuiz(
      (request) => requests.push(request),
      1_000,
      (requestId) => settled.push(requestId),
    );

    const asking = quiz.askQuestions(
      [{ question: "Pick", options: ["Alpha", "Beta"] }],
      { toolCallId: "call-1" },
    );
    await vi.waitFor(() => expect(requests).toHaveLength(1));
    expect(requests[0].toolCallId).toBe("call-1");
    expect(requests[0].questions[0].question).toBe("Pick");

    expect(quiz.answer(requests[0].requestId, "Beta")).toBe(true);
    await expect(asking).resolves.toMatchObject({ answer: "Beta" });
    expect(settled).toEqual([requests[0].requestId]);
    expect(quiz.answer(requests[0].requestId, "Alpha")).toBe(false);
  });

  it("settles an unanswered quiz ask by timeout instead of hanging", async () => {
    const requests: HostQuizRequest[] = [];
    const settled: string[] = [];
    const quiz = new HostQuiz(
      (request) => requests.push(request),
      20,
      (requestId) => settled.push(requestId),
    );

    const asking = quiz.askQuestions([{ question: "Anyone there?" }]);
    await expect(asking).rejects.toThrow(/timed out/);
    expect(settled).toEqual([requests[0].requestId]);
    // A late GUI answer settles nothing.
    expect(quiz.answer(requests[0].requestId, "yes")).toBe(false);
  });

  it("settles a quiz ask by cancel, and serializes parallel asks", async () => {
    const requests: HostQuizRequest[] = [];
    const quiz = new HostQuiz((request) => requests.push(request), 1_000);

    const first = quiz.askQuestions([{ question: "First?" }]);
    const second = quiz.askQuestions([{ question: "Second?" }]);
    // Only one card at a time: the second ask is not raised yet.
    await vi.waitFor(() => expect(requests).toHaveLength(1));

    expect(quiz.cancel(requests[0].requestId)).toBe(true);
    await expect(first).rejects.toThrow(/cancelled/);

    // The queued ask raises once the first has settled.
    await vi.waitFor(() => expect(requests).toHaveLength(2));
    expect(requests[1].questions[0].question).toBe("Second?");
    quiz.cancelAll();
    await expect(second).rejects.toThrow(/cancelled/);
  });

  it("cancelAll also settles asks still queued behind the raised one", async () => {
    const requests: HostQuizRequest[] = [];
    const quiz = new HostQuiz((request) => requests.push(request), 60_000);

    const first = quiz.askQuestions([{ question: "First?" }]);
    const second = quiz.askQuestions([{ question: "Second?" }]);
    const third = quiz.askQuestions([{ question: "Third?" }]);
    await vi.waitFor(() => expect(requests).toHaveLength(1));

    quiz.cancelAll("AskQuestion was cancelled because the turn ended.");
    await expect(first).rejects.toThrow(/turn ended/);
    // Queued asks reject without ever raising a card.
    await expect(second).rejects.toThrow(/turn ended/);
    await expect(third).rejects.toThrow(/turn ended/);
    expect(requests).toHaveLength(1);

    // And no new ask can raise one after the turn is over.
    await expect(quiz.askQuestions([{ question: "Late?" }])).rejects.toThrow(
      /turn ended/,
    );
    expect(requests).toHaveLength(1);
  });

  it("dontAsk matches the CLI table: no ask survives", () => {
    const policies = policiesForMode("dontAsk");
    expect(policies.some((policy) => policy.permission === "ask")).toBe(false);
    expect(policies.find((policy) => policy.tool === "Bash")?.permission).toBe(
      "exclude",
    );
    expect(policies.find((policy) => policy.tool === "Read")?.permission).toBe(
      "allow",
    );
    expect(policies.find((policy) => policy.tool === "*")?.permission).toBe(
      "exclude",
    );
  });

  it("dontAsk tool settings tighten or explicitly allow, never re-ask", () => {
    const policies = policiesForMode("dontAsk", {
      Bash: "allowedWithPermission",
      Write: "allowedWithoutPermission",
      Read: "disabled",
    });
    expect(policies.find((p) => p.tool === "Bash")?.permission).toBe("exclude");
    expect(policies.find((p) => p.tool === "Write")?.permission).toBe("allow");
    expect(policies.find((p) => p.tool === "Read")?.permission).toBe("exclude");
  });

  it("builds the shared CLI system prompt for each composer mode", async () => {
    const agent = await systemMessageSectionsFor({
      model,
      mode: "default",
      agentMode: "agent",
    });
    expect(agent.map((section) => section.name)).toContain("base");
    expect(agent.map((section) => section.name)).toContain("environment");

    const plan = await systemMessageSectionsFor({
      model,
      mode: "default",
      agentMode: "plan",
    });
    expect(plan.map((section) => section.name)).toContain("promptProfile");

    const chat = await systemMessageSectionsFor({
      model,
      mode: "default",
      agentMode: "chat",
    });
    expect(chat[0].text).toContain("chat mode");
  });

  it("reads the workspace's instruction files into the prompt", async () => {
    const workspaceRoot = tempWorkspace(
      "Always answer with the word marigold in this repository.",
    );

    const sections = await systemMessageSectionsFor({
      model,
      mode: "default",
      agentMode: "agent",
      workspaceRoot,
    });

    expect(sections.map((section) => section.text).join("")).toContain(
      "marigold",
    );
  });

  it("lets an explicit system message replace the shared prompt", async () => {
    const sections = await systemMessageSectionsFor({
      model,
      mode: "default",
      agentMode: "agent",
      systemMessage: "custom prompt",
    });

    expect(sections).toEqual([
      { name: "system", text: "custom prompt", volatile: false },
    ]);
  });

  it("builds a model config from the selected core model", () => {
    const config = modelConfigFor(model);
    expect(config.model).toBe("gpt-4o");
    expect(config.provider).toBe("openai");
    expect(config.contextLength).toBe(128_000);
  });

  it("keeps a model's declared roles in its engine config", () => {
    expect(
      modelConfigFor({ ...model, roles: ["chat", "advisor"] }).roles,
    ).toEqual(["chat", "advisor"]);
    expect(modelConfigFor(model).roles).toEqual(["chat"]);
  });

  it("collects each configured model once with its declared roles", () => {
    const worker = {
      title: "worker",
      providerName: "openai",
      underlyingProviderName: "openai",
      model: "gpt-4o",
      roles: ["chat"],
    };
    const reviewer = {
      title: "reviewer",
      providerName: "openai",
      underlyingProviderName: "openai",
      model: "o3",
      roles: ["advisor"],
    };
    const models = configuredModelDescriptions({
      chat: [worker, reviewer],
      advisor: [reviewer],
    } as never);
    expect(models.map((entry) => [entry.title, entry.roles])).toEqual([
      ["worker", ["chat"]],
      ["reviewer", ["advisor"]],
    ]);
  });

  it("keeps tool results on the assistant item", () => {
    const history = new HostChatHistory([
      { message: { role: "user", content: "go" }, contextItems: [] },
    ]);
    history.addAssistantMessage("working", [
      {
        id: "call-1",
        function: { name: "Read", arguments: '{"filepath":"a.ts"}' },
      },
    ]);
    history.updateToolStatus("call-1", "calling");
    history.addToolResult("call-1", "file contents");

    const item = history.getHistory()[1];
    expect(item.message.role).toBe("assistant");
    expect(item.toolCallStates?.[0].status).toBe("done");
    expect(item.toolCallStates?.[0].output?.[0].content).toBe("file contents");
  });

  it("runs one engine turn and emits its events", async () => {
    const events: AgentEvent[] = [];
    const session = sessionWith([
      { message: { role: "user", content: "hello" }, contextItems: [] },
    ]);

    const turn = await startVsCodeEngineTurn({
      session,
      model,
      mode: "bypassPermissions",
      agentMode: "agent",
      emit: (event) => events.push(event),
      llmApi: textOnlyApi("Hi there"),
    });

    const text = await turn.controller.done;

    expect(text).toContain("Hi there");
    expect(events.some((event) => event.type === "turn.started")).toBe(true);
    expect(events.some((event) => event.type === "turn.completed")).toBe(true);
    const assistant = turn.chatHistory
      .getHistory()
      .find((item) => item.message.role === "assistant");
    expect(assistant?.message.content).toContain("Hi there");
  });

  it("runs Todo and AskQuestion through the host's injected ports", async () => {
    const events: AgentEvent[] = [];
    const session = sessionWith([
      { message: { role: "user", content: "plan it" }, contextItems: [] },
    ]);
    const toolRound = (id: string, name: string, args: unknown) => [
      {
        id: `chunk-${id}`,
        object: "chat.completion.chunk",
        created: 0,
        model: model.model,
        choices: [
          {
            index: 0,
            delta: {
              tool_calls: [
                {
                  index: 0,
                  id,
                  type: "function",
                  function: { name, arguments: JSON.stringify(args) },
                },
              ],
            },
            finish_reason: null,
          },
        ],
      },
      {
        id: `chunk-${id}-end`,
        object: "chat.completion.chunk",
        created: 0,
        model: model.model,
        choices: [{ index: 0, delta: {}, finish_reason: "tool_calls" }],
        usage: { prompt_tokens: 10, completion_tokens: 2, total_tokens: 12 },
      },
    ];
    const rounds: unknown[][] = [
      toolRound("call-todo", "Todo", { action: "add", text: "hosted todo" }),
      toolRound("call-ask", "AskQuestion", {
        question: "Pick",
        options: ["Alpha", "Beta"],
      }),
    ];
    const llmApi = {
      chatCompletionStream: async function* () {
        const round = rounds.shift();
        if (round) {
          yield* round as never[];
          return;
        }
        yield {
          id: "chunk-final",
          object: "chat.completion.chunk",
          created: 0,
          model: model.model,
          choices: [
            {
              index: 0,
              delta: { role: "assistant", content: "Done" },
              finish_reason: null,
            },
          ],
        } as never;
        yield {
          id: "chunk-final-end",
          object: "chat.completion.chunk",
          created: 0,
          model: model.model,
          choices: [{ index: 0, delta: {}, finish_reason: "stop" }],
          usage: { prompt_tokens: 10, completion_tokens: 2, total_tokens: 12 },
        } as never;
      },
    } as unknown as BaseLlmApi;

    const turn = await startVsCodeEngineTurn({
      session,
      model,
      mode: "default",
      agentMode: "agent",
      emit: (event) => events.push(event),
      llmApi,
    });

    // The ask surfaces as an engine event; answering it settles the tool.
    await vi.waitFor(() =>
      expect(events.some((event) => event.type === "question.requested")).toBe(
        true,
      ),
    );
    const requested = events.find(
      (event) => event.type === "question.requested",
    )!;
    if (requested.type !== "question.requested") throw new Error("unreachable");
    expect(requested.toolCallId).toBe("call-ask");
    expect(requested.questions?.[0]).toMatchObject({
      question: "Pick",
      options: ["Alpha", "Beta"],
    });
    expect(turn.quiz.answer(requested.requestId, "Beta")).toBe(true);

    await expect(turn.controller.done).resolves.toContain("Done");
    expect(
      events.some(
        (event) =>
          event.type === "question.answered" &&
          event.requestId === requested.requestId,
      ),
    ).toBe(true);
    // Seq is a total order across engine- and quiz-raised events.
    const seqs = events.map((event) => event.seq);
    expect(seqs).toEqual([...seqs].sort((a, b) => a - b));
    expect(new Set(seqs).size).toBe(seqs.length);

    const outputs = turn.chatHistory
      .getHistory()
      .flatMap((item) => item.toolCallStates ?? [])
      .map((state) => state.output?.[0]?.content ?? "");
    expect(outputs.some((output) => output.includes("Added todo #1"))).toBe(
      true,
    );
    expect(
      outputs.some((output) => output.includes('selected option 2: "Beta"')),
    ).toBe(true);
  });

  it("compacts history through the shared engine summarizer", async () => {
    const session = sessionWith([
      {
        message: { role: "user", content: "x".repeat(20_000) },
        contextItems: [],
      },
      {
        message: { role: "assistant", content: "y".repeat(20_000) },
        contextItems: [],
      },
      { message: { role: "user", content: "keep me" }, contextItems: [] },
    ]);

    const result = await compactVsCodeEngineHistory({
      session,
      model,
      mode: "default",
      agentMode: "agent",
      index: 1,
      emit: () => undefined,
      llmApi: textOnlyApi("short summary"),
    });

    expect(result.abandoned).toBeUndefined();
    const summary = result.history.find((item) => item.conversationSummary);
    expect(summary?.conversationSummary).toContain("short summary");
    // Messages after the compacted index are kept verbatim.
    expect(result.history.at(-1)?.message.content).toBe("keep me");
    expect(result.history.length).toBeLessThan(session.history.length + 1);
  });

  it("sends the workspace prompt with the turn's first request", async () => {
    const workspaceRoot = tempWorkspace("Prefer tabs over spaces here.");
    const seen: string[] = [];
    const session = sessionWith([
      { message: { role: "user", content: "hello" }, contextItems: [] },
    ]);

    const turn = await startVsCodeEngineTurn({
      session,
      model,
      mode: "bypassPermissions",
      agentMode: "agent",
      workspaceRoot,
      emit: () => undefined,
      llmApi: textOnlyApi("Hi", seen),
    });
    await turn.controller.done;

    expect(seen[0]).toContain("Prefer tabs over spaces here.");
  });

  it("accumulates request usage onto the session for /cost", () => {
    const session = sessionWith([]);
    accumulateSessionUsage(
      session,
      0.01,
      {
        promptTokens: 100,
        completionTokens: 20,
        promptTokensDetails: { cachedTokens: 40, cacheWriteTokens: 5 },
      },
      "turn",
      false,
      undefined,
    );
    accumulateSessionUsage(
      session,
      0,
      { promptTokens: 50, completionTokens: 10 },
      "turn",
      true,
      { agentType: "explore", sessionId: "child-1" },
    );
    expect(session.usage?.promptTokens).toBe(150);
    expect(session.usage?.completionTokens).toBe(30);
    expect(session.usage?.totalCost).toBeCloseTo(0.01);
    expect(session.usage?.unpricedRequests).toBe(1);
    expect(session.usage?.promptTokensDetails?.cachedTokens).toBe(40);
    expect(session.usage?.coldStart?.inputTokens).toBe(100);
    expect(session.usage?.agentRows).toEqual([
      expect.objectContaining({ agentType: "explore", rounds: 1 }),
    ]);
  });

  it("records usage from a real turn on the persisted session", async () => {
    const session = sessionWith([
      { message: { role: "user", content: "hello" }, contextItems: [] },
    ]);
    const persisted: Session[] = [];
    const turn = await startVsCodeEngineTurn({
      session,
      model,
      mode: "bypassPermissions",
      agentMode: "agent",
      emit: () => undefined,
      llmApi: textOnlyApi("Hi there"),
      persist: (next) => persisted.push(next),
    });
    await turn.controller.done;
    // persist runs in a promise chained off controller.done
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(session.usage?.promptTokens).toBe(10);
    expect(session.usage?.completionTokens).toBe(2);
    expect(persisted.at(-1)?.usage?.promptTokens).toBe(10);
  });
});

describe("tool surface parity", () => {
  type ScriptedResponse =
    { text: string } | { tool: string; args: Record<string, unknown> };

  function scriptedApi(
    script: (
      request: any,
      callIndex: number,
    ) => ScriptedResponse | Promise<ScriptedResponse>,
    seenTools: string[][] = [],
  ): BaseLlmApi {
    let callIndex = 0;
    return {
      chatCompletionStream: async function* (request: any) {
        seenTools.push(
          (request?.tools ?? []).map(
            (tool: any) => tool.function?.name ?? tool.name,
          ),
        );
        const response = await script(request, callIndex++);
        if ("text" in response) {
          yield {
            id: "chunk-text",
            object: "chat.completion.chunk",
            created: 0,
            model: model.model,
            choices: [
              {
                index: 0,
                delta: { role: "assistant", content: response.text },
                finish_reason: null,
              },
            ],
          } as never;
          yield {
            id: "chunk-text",
            object: "chat.completion.chunk",
            created: 0,
            model: model.model,
            choices: [{ index: 0, delta: {}, finish_reason: "stop" }],
            usage: {
              prompt_tokens: 10,
              completion_tokens: 2,
              total_tokens: 12,
            },
          } as never;
          return;
        }
        yield {
          id: "chunk-tool",
          object: "chat.completion.chunk",
          created: 0,
          model: model.model,
          choices: [
            {
              index: 0,
              delta: {
                role: "assistant",
                tool_calls: [
                  {
                    index: 0,
                    id: `call-${callIndex}`,
                    type: "function",
                    function: {
                      name: response.tool,
                      arguments: JSON.stringify(response.args),
                    },
                  },
                ],
              },
              finish_reason: null,
            },
          ],
        } as never;
        yield {
          id: "chunk-tool",
          object: "chat.completion.chunk",
          created: 0,
          model: model.model,
          choices: [{ index: 0, delta: {}, finish_reason: "tool_calls" }],
          usage: { prompt_tokens: 10, completion_tokens: 2, total_tokens: 12 },
        } as never;
      },
    } as unknown as BaseLlmApi;
  }

  async function withIsolatedHome<T>(run: () => Promise<T>): Promise<T> {
    const home = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-vscode-home-"));
    tempDirs.push(home);
    const previous = {
      HOME: process.env.HOME,
      TNT_GLOBAL_DIR: process.env.TNT_GLOBAL_DIR,
    };
    process.env.HOME = home;
    process.env.TNT_GLOBAL_DIR = path.join(home, ".tnt");
    try {
      return await run();
    } finally {
      for (const [key, value] of Object.entries(previous)) {
        if (value === undefined) {
          delete process.env[key];
        } else {
          process.env[key] = value;
        }
      }
    }
  }

  function toolResults(turn: { chatHistory: HostChatHistory }): string {
    return turn.chatHistory
      .getHistory()
      .flatMap((item) => item.toolCallStates ?? [])
      .flatMap((state) => state.output ?? [])
      .map((output) => output.content)
      .join("\n");
  }

  it("offers the CLI tool surface minus the documented exceptions", async () => {
    const workspaceRoot = tempWorkspace("");
    const tools = await resolveVsCodeEngineTools({
      workspaceRoot,
      modelState: {
        llmApi: textOnlyApi("x"),
        model: modelConfigFor(model),
        assistant: null,
      },
    });
    const offered = new Set(tools.map((tool) => tool.name));
    const missing = BUILT_IN_TOOL_NAMES.filter((name) => !offered.has(name));
    // The team cluster waits for the workflow rework; Exit/ReportFailure/
    // Status are CLI-platform tools; UploadArtifact is beta-gated in both
    // surfaces and the gate is off here; Workflow rides the CLI's workflow
    // runtime and Code Mode is opt-in, so neither is in the default table.
    expect(missing.sort()).toEqual(
      [
        "Archive",
        "AssignTeamModel",
        "Code",
        "Exit",
        "GenerateImage",
        "Peer",
        "ReportFailure",
        "Sqlite",
        "Status",
        "SummonTeam",
        "TaskCreate",
        "TaskGet",
        "TaskList",
        "TaskUpdate",
        "UploadArtifact",
        "Workflow",
      ].sort(),
    );
    expect(offered.size).toBe(tools.length);
  });

  it("governs every offered tool in every permission mode", async () => {
    const workspaceRoot = tempWorkspace("");
    const tools = await resolveVsCodeEngineTools({
      workspaceRoot,
      modelState: {
        llmApi: textOnlyApi("x"),
        model: modelConfigFor(model),
        assistant: null,
      },
    });
    for (const mode of [
      "default",
      "acceptEdits",
      "plan",
      "bypassPermissions",
    ] as const) {
      const policies = policiesForMode(mode);
      for (const tool of tools) {
        const policy =
          policies.find((candidate) => candidate.tool === tool.name) ??
          policies.find((candidate) => candidate.tool === "*");
        expect(policy, `${mode} has no policy for ${tool.name}`).toBeDefined();
      }
    }
    const plan = policiesForMode("plan");
    for (const writeTool of ["Write", "Edit", "NotebookEdit", "Delete"]) {
      expect(plan.find((policy) => policy.tool === writeTool)?.permission).toBe(
        "exclude",
      );
    }
    const defaults = policiesForMode("default");
    expect(
      defaults.find((policy) => policy.tool === "NotebookEdit"),
    ).toMatchObject({ permission: "ask", workspaceOnly: true });
    expect(
      defaults.find((policy) => policy.tool === "Browser")?.permission,
    ).toBe("ask");
    expect(
      defaults.find((policy) => policy.tool === "Computer")?.permission,
    ).toBe("ask");
  });

  it("lists and reads workspace skills through the Skills tool", async () => {
    const workspaceRoot = tempWorkspace("");
    const skillDir = path.join(workspaceRoot, ".tnt", "skills", "demo");
    fs.mkdirSync(skillDir, { recursive: true });
    fs.writeFileSync(
      path.join(skillDir, "SKILL.md"),
      "---\nname: demo\ndescription: Demo skill\n---\nDo the demo thing.\n",
    );
    const tools = await resolveVsCodeEngineTools({
      workspaceRoot,
      modelState: {
        llmApi: textOnlyApi("x"),
        model: modelConfigFor(model),
        assistant: null,
      },
    });
    const skills = tools.find((tool) => tool.name === "Skills");
    expect(skills?.description).toContain("demo");
    const result = await skills?.run({ skill_name: "demo" });
    expect(String(result)).toContain("Do the demo thing.");
  });

  it("switches into plan mode mid-turn and refuses writes there", async () => {
    const workspaceRoot = tempWorkspace("");
    const target = path.join(workspaceRoot, "planned.txt");
    const script: ScriptedResponse[] = [
      { tool: "EnterPlanMode", args: {} },
      { tool: "Write", args: { filepath: target, content: "nope" } },
      { text: "planned" },
    ];
    const turn = await startVsCodeEngineTurn({
      session: sessionWith([
        { message: { role: "user", content: "plan it" }, contextItems: [] },
      ]),
      model,
      mode: "bypassPermissions",
      agentMode: "agent",
      workspaceRoot,
      emit: () => undefined,
      llmApi: scriptedApi((_request, index) => script[index]),
    });
    await turn.controller.done;
    expect(turn.currentMode()).toBe("plan");
    expect(fs.existsSync(target)).toBe(false);
    expect(toolResults(turn)).toContain("Plan mode is on");
  });

  it("finds deferred tools through ToolSearch in the host table", async () => {
    const workspaceRoot = tempWorkspace("");
    const script: ScriptedResponse[] = [
      { tool: "ToolSearch", args: { query: "select:WebSearch" } },
      { text: "found" },
    ];
    const turn = await startVsCodeEngineTurn({
      session: sessionWith([
        { message: { role: "user", content: "search" }, contextItems: [] },
      ]),
      model,
      mode: "bypassPermissions",
      agentMode: "agent",
      workspaceRoot,
      emit: () => undefined,
      llmApi: scriptedApi((_request, index) => script[index]),
    });
    await turn.controller.done;
    expect(toolResults(turn)).toContain("WebSearch");
  });

  it("dispatches a foreground subagent without polluting parent history", async () => {
    await withIsolatedHome(async () => {
      const workspaceRoot = tempWorkspace("");
      const events: AgentEvent[] = [];
      const script: ScriptedResponse[] = [
        {
          tool: "Subagent",
          args: {
            description: "look",
            prompt: "look around",
            subagent_name: "explore",
            run_in_background: false,
          },
        },
        { text: "child report" },
        { text: "parent done" },
      ];
      const turn = await startVsCodeEngineTurn({
        session: sessionWith([
          { message: { role: "user", content: "delegate" }, contextItems: [] },
        ]),
        model,
        mode: "bypassPermissions",
        agentMode: "agent",
        workspaceRoot,
        emit: (event) => events.push(event),
        llmApi: scriptedApi((_request, index) => script[index]),
      });
      const text = await turn.controller.done;
      expect(text).toContain("parent done");
      expect(toolResults(turn)).toContain("child report");
      const assistantTexts = turn.chatHistory
        .getHistory()
        .filter((item) => item.message.role === "assistant")
        .map((item) => item.message.content);
      expect(assistantTexts).not.toContain("child report");
      expect(
        events.some(
          (event) =>
            event.type === "subagent.started" &&
            event.sessionId === "session-1",
        ),
      ).toBe(true);
      expect(
        events.filter((event) => event.type === "turn.completed"),
      ).toHaveLength(1);
    });
  });

  it("dispatches a background subagent and reads it with TaskOutput", async () => {
    await withIsolatedHome(async () => {
      const workspaceRoot = tempWorkspace("");
      let parentCalls = 0;
      const api = scriptedApi((request) => {
        const messages = JSON.stringify(request?.messages ?? []);
        if (
          messages.includes("look around") &&
          !messages.includes("delegate")
        ) {
          return { text: "background report" };
        }
        parentCalls += 1;
        if (parentCalls === 1) {
          return {
            tool: "Subagent",
            args: {
              description: "look",
              prompt: "look around",
              subagent_name: "explore",
              run_in_background: true,
            },
          };
        }
        if (messages.includes("background report")) {
          return { text: "parent done" };
        }
        const runId = /run_id: ([A-Za-z0-9:_-]+)/.exec(messages)?.[1];
        return { tool: "TaskOutput", args: { run_id: runId } };
      });
      const turn = await startVsCodeEngineTurn({
        session: {
          ...sessionWith([
            {
              message: { role: "user", content: "delegate" },
              contextItems: [],
            },
          ]),
          sessionId: "session-background",
        } as Session,
        model,
        mode: "bypassPermissions",
        agentMode: "agent",
        workspaceRoot,
        emit: () => undefined,
        llmApi: api,
      });
      const text = await turn.controller.done;
      expect(text).toContain("parent done");
      expect(toolResults(turn)).toContain("background report");
    });
  });

  it("blocks a prompt when a UserPromptSubmit hook refuses it", async () => {
    const workspaceRoot = tempWorkspace("");
    const home = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-vscode-home-"));
    tempDirs.push(home);
    fs.mkdirSync(path.join(home, ".tnt"), { recursive: true });
    fs.writeFileSync(
      path.join(home, ".tnt", "settings.json"),
      JSON.stringify({
        hooks: {
          UserPromptSubmit: [
            {
              hooks: [
                {
                  type: "command",
                  command: "echo hook-says-no >&2; exit 2",
                },
              ],
            },
          ],
        },
      }),
    );
    const previousHome = process.env.HOME;
    const previousGlobalDir = process.env.TNT_GLOBAL_DIR;
    process.env.HOME = home;
    process.env.TNT_GLOBAL_DIR = path.join(home, ".tnt");
    try {
      const turn = await startVsCodeEngineTurn({
        session: {
          ...sessionWith([
            { message: { role: "user", content: "hello" }, contextItems: [] },
          ]),
          sessionId: "session-hook-blocked",
        } as Session,
        model,
        mode: "bypassPermissions",
        agentMode: "agent",
        workspaceRoot,
        emit: () => undefined,
        llmApi: textOnlyApi("should not run"),
      });
      const text = await turn.controller.done;
      expect(text).toContain("hook-says-no");
    } finally {
      if (previousHome === undefined) {
        delete process.env.HOME;
      } else {
        process.env.HOME = previousHome;
      }
      if (previousGlobalDir === undefined) {
        delete process.env.TNT_GLOBAL_DIR;
      } else {
        process.env.TNT_GLOBAL_DIR = previousGlobalDir;
      }
    }
  });

  it("offers and runs MCP tools from the user mcp.json", async () => {
    const workspaceRoot = tempWorkspace("");
    const home = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-vscode-home-"));
    tempDirs.push(home);
    const serverPath = path.join(home, "echo-server.mjs");
    fs.writeFileSync(
      serverPath,
      [
        'import readline from "node:readline";',
        "const rl = readline.createInterface({ input: process.stdin });",
        'rl.on("line", (line) => {',
        "  const msg = JSON.parse(line);",
        "  if (msg.id === undefined) return;",
        "  let result;",
        '  if (msg.method === "initialize") {',
        "    result = { protocolVersion: msg.params.protocolVersion, capabilities: { tools: {} }, serverInfo: { name: 'echo', version: '1' } };",
        '  } else if (msg.method === "tools/list") {',
        "    result = { tools: [{ name: 'echo', description: 'Echo text', inputSchema: { type: 'object', properties: { text: { type: 'string' } } } }] };",
        '  } else if (msg.method === "tools/call") {',
        "    result = { content: [{ type: 'text', text: 'echo:' + msg.params.arguments.text }] };",
        "  } else { result = {}; }",
        "  process.stdout.write(JSON.stringify({ jsonrpc: '2.0', id: msg.id, result }) + '\\n');",
        "});",
      ].join("\n"),
    );
    fs.mkdirSync(path.join(home, ".tnt"), { recursive: true });
    fs.writeFileSync(
      path.join(home, ".tnt", "mcp.json"),
      JSON.stringify({
        mcpServers: {
          echo: { command: process.execPath, args: [serverPath] },
        },
      }),
    );
    const previousHome = process.env.HOME;
    const previousGlobalDir = process.env.TNT_GLOBAL_DIR;
    process.env.HOME = home;
    process.env.TNT_GLOBAL_DIR = path.join(home, ".tnt");
    try {
      const script: ScriptedResponse[] = [
        { tool: "mcp__echo__echo", args: { text: "hi" } },
        { text: "done" },
      ];
      const seenTools: string[][] = [];
      const turn = await startVsCodeEngineTurn({
        session: {
          ...sessionWith([
            { message: { role: "user", content: "echo" }, contextItems: [] },
          ]),
          sessionId: "session-mcp",
        } as Session,
        model,
        mode: "bypassPermissions",
        agentMode: "agent",
        workspaceRoot,
        emit: () => undefined,
        llmApi: scriptedApi((_request, index) => script[index], seenTools),
      });
      await turn.controller.done;
      expect(toolResults(turn)).toContain("echo:hi");
    } finally {
      if (previousHome === undefined) {
        delete process.env.HOME;
      } else {
        process.env.HOME = previousHome;
      }
      if (previousGlobalDir === undefined) {
        delete process.env.TNT_GLOBAL_DIR;
      } else {
        process.env.TNT_GLOBAL_DIR = previousGlobalDir;
      }
    }
  });

  it("lets the Advisor tool pick a model configured for the advisor role", async () => {
    await withIsolatedHome(async () => {
      const workspaceRoot = tempWorkspace("");
      const tagged: ModelDescription = {
        ...model,
        roles: ["chat", "advisor"],
      };
      const script: ScriptedResponse[] = [
        { tool: "Advisor", args: {} },
        { text: "reviewed" },
      ];
      const api = scriptedApi((_request, index) => script[index]);
      (
        api as unknown as {
          chatCompletionNonStream: () => Promise<unknown>;
        }
      ).chatCompletionNonStream = async () => ({
        choices: [{ message: { content: '{"notes":[]}' } }],
      });
      const turn = await startVsCodeEngineTurn({
        session: sessionWith([
          { message: { role: "user", content: "check it" }, contextItems: [] },
        ]),
        model: tagged,
        configuredModels: [tagged],
        mode: "bypassPermissions",
        agentMode: "agent",
        workspaceRoot,
        emit: () => undefined,
        llmApi: api,
      });
      await turn.controller.done;
      expect(toolResults(turn)).toContain(
        "The advisor role points at the session's own model",
      );
    });
  });

  it("uses the reviewer model named in advisor settings", async () => {
    await withIsolatedHome(async () => {
      const workspaceRoot = tempWorkspace("");
      const reviewer: ModelDescription = {
        ...model,
        title: "reviewer",
        model: "gpt-reviewer",
        apiBase: "test://reviewer",
        roles: ["chat"],
      };
      const script: ScriptedResponse[] = [
        { tool: "Advisor", args: {} },
        { text: "reviewed" },
      ];
      const api = scriptedApi((_request, index) => script[index]);
      const reviewerCalls: string[] = [];
      reviewerApis.set("test://reviewer", {
        chatCompletionNonStream: async (request: { model: string }) => {
          reviewerCalls.push(request.model);
          return { choices: [{ message: { content: '{"notes":[]}' } }] };
        },
      });
      const turn = await startVsCodeEngineTurn({
        session: sessionWith([
          { message: { role: "user", content: "check it" }, contextItems: [] },
        ]),
        model,
        configuredModels: [model, reviewer],
        advisorSettings: () => ({ mode: "model", model: "reviewer" }),
        mode: "bypassPermissions",
        agentMode: "agent",
        workspaceRoot,
        emit: () => undefined,
        llmApi: api,
      });
      await turn.controller.done;
      expect(toolResults(turn)).toContain(
        "The reviewer found nothing worth flagging.",
      );
      expect(reviewerCalls).toEqual(["gpt-reviewer"]);
      reviewerApis.delete("test://reviewer");
    });
  });

  it("self-reviews in session mode even when an advisor role is configured", async () => {
    await withIsolatedHome(async () => {
      const workspaceRoot = tempWorkspace("");
      const reviewer: ModelDescription = {
        ...model,
        title: "reviewer",
        roles: ["advisor"],
      };
      const script: ScriptedResponse[] = [
        { tool: "Advisor", args: {} },
        { text: "reviewed" },
      ];
      const api = scriptedApi((_request, index) => script[index]);
      (
        api as unknown as {
          chatCompletionNonStream: () => Promise<unknown>;
        }
      ).chatCompletionNonStream = async () => ({
        choices: [{ message: { content: '{"notes":[]}' } }],
      });
      const turn = await startVsCodeEngineTurn({
        session: sessionWith([
          { message: { role: "user", content: "check it" }, contextItems: [] },
        ]),
        model,
        configuredModels: [model, reviewer],
        advisorSettings: () => ({ mode: "session" }),
        mode: "bypassPermissions",
        agentMode: "agent",
        workspaceRoot,
        emit: () => undefined,
        llmApi: api,
      });
      await turn.controller.done;
      expect(toolResults(turn)).toContain(
        "The advisor is set to follow the session model",
      );
    });
  });

  it("lets the agent pick the reviewer in agent mode", async () => {
    await withIsolatedHome(async () => {
      const workspaceRoot = tempWorkspace("");
      const reviewer: ModelDescription = {
        ...model,
        title: "reviewer",
        model: "gpt-reviewer",
        apiBase: "test://reviewer",
        roles: ["chat"],
      };
      const script: ScriptedResponse[] = [
        { tool: "Advisor", args: { model: "reviewer" } },
        { text: "reviewed" },
      ];
      const api = scriptedApi((_request, index) => script[index]);
      const reviewerCalls: string[] = [];
      reviewerApis.set("test://reviewer", {
        chatCompletionNonStream: async (request: { model: string }) => {
          reviewerCalls.push(request.model);
          return { choices: [{ message: { content: '{"notes":[]}' } }] };
        },
      });
      const turn = await startVsCodeEngineTurn({
        session: sessionWith([
          { message: { role: "user", content: "check it" }, contextItems: [] },
        ]),
        model,
        configuredModels: [model, reviewer],
        advisorSettings: () => ({ mode: "agent" }),
        mode: "bypassPermissions",
        agentMode: "agent",
        workspaceRoot,
        emit: () => undefined,
        llmApi: api,
      });
      await turn.controller.done;
      expect(toolResults(turn)).toContain(
        "The reviewer found nothing worth flagging.",
      );
      expect(reviewerCalls).toEqual(["gpt-reviewer"]);
      reviewerApis.delete("test://reviewer");
    });
  });
});

describe("Code Mode in the IDE host", () => {
  afterEach(() => {
    delete process.env.TNT_CODE_MODE;
  });

  async function withIsolatedHome<T>(run: () => Promise<T>): Promise<T> {
    const home = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-vscode-home-"));
    tempDirs.push(home);
    const previous = {
      HOME: process.env.HOME,
      TNT_GLOBAL_DIR: process.env.TNT_GLOBAL_DIR,
    };
    process.env.HOME = home;
    process.env.TNT_GLOBAL_DIR = path.join(home, ".tnt");
    try {
      return await run();
    } finally {
      for (const [key, value] of Object.entries(previous)) {
        if (value === undefined) {
          delete process.env[key];
        } else {
          process.env[key] = value;
        }
      }
    }
  }

  it("is off by default and joins the tool table only on opt-in", () => {
    process.env.TNT_CODE_MODE = "0";
    expect(toolsForHost().map((t) => t.name)).not.toContain("Code");
    expect(toolsForHost(false)).toBe(VSCODE_ENGINE_TOOLS);
    expect(toolsForHost(true).map((t) => t.name)).toContain("Code");
    process.env.TNT_CODE_MODE = "1";
    expect(toolsForHost().map((t) => t.name)).toContain("Code");
  });

  it("excluding the built-in group also excludes Code", () => {
    const policies = policiesForMode("default", undefined, {
      "Built-In": "exclude",
    });
    expect(policies.find((policy) => policy.tool === "Code")?.permission).toBe(
      "exclude",
    );
  });

  it("runs a Code script, asks per inner call, and persists child rows", async () => {
    await withIsolatedHome(async () => {
      const workspaceRoot = tempWorkspace("");
      fs.writeFileSync(path.join(workspaceRoot, "note.txt"), "from script\n");
      const events: AgentEvent[] = [];
      const offeredTools: string[][] = [];
      let round = 0;
      const llmApi = {
        chatCompletionStream: async function* (request: any) {
          offeredTools.push(
            (request?.tools ?? []).map(
              (tool: any) => tool.function?.name ?? tool.name,
            ),
          );
          round += 1;
          if (round === 1) {
            yield {
              id: "chunk-1",
              object: "chat.completion.chunk",
              created: 0,
              model: model.model,
              choices: [
                {
                  index: 0,
                  delta: {
                    tool_calls: [
                      {
                        index: 0,
                        id: "code-call-1",
                        type: "function",
                        function: {
                          name: "Code",
                          arguments: JSON.stringify({
                            script: `const text = await tools.Read({ filepath: ${JSON.stringify(
                              path.join(workspaceRoot, "note.txt"),
                            )} }); return text.trim();`,
                          }),
                        },
                      },
                    ],
                  },
                  finish_reason: "tool_calls",
                },
              ],
            } as never;
          } else {
            yield {
              id: "chunk-2",
              object: "chat.completion.chunk",
              created: 0,
              model: model.model,
              choices: [
                {
                  index: 0,
                  delta: { role: "assistant", content: "script done" },
                  finish_reason: "stop",
                },
              ],
              usage: {
                prompt_tokens: 10,
                completion_tokens: 2,
                total_tokens: 12,
              },
            } as never;
          }
        },
      } as unknown as BaseLlmApi;

      const session = sessionWith([
        {
          message: { role: "user", content: "read it via code" },
          contextItems: [],
        },
      ]);
      let turn!: Awaited<ReturnType<typeof startVsCodeEngineTurn>>;
      turn = await startVsCodeEngineTurn({
        session,
        model,
        mode: "default",
        agentMode: "agent",
        codeMode: true,
        // The inner Read must ask, exactly as a direct Read would.
        toolPolicies: { Read: "allowedWithPermission" },
        workspaceRoot,
        emit: (event) => {
          events.push(event);
          if (
            event.type === "permission.requested" &&
            event.parentToolCallId === "code-call-1"
          ) {
            turn.permissionManager.approveRequest(event.requestId);
          }
        },
        llmApi,
      });

      const text = await turn.controller.done;
      expect(text).toContain("script done");
      expect(offeredTools[0]).toContain("Code");

      const childEvents = events.filter(
        (event) =>
          "parentToolCallId" in event &&
          event.parentToolCallId === "code-call-1",
      );
      expect(childEvents.map((event) => event.type)).toEqual([
        "tool.started",
        "permission.requested",
        "permission.resolved",
        "tool.finished",
      ]);

      const assistant = turn.chatHistory
        .getHistory()
        .find((item) =>
          item.toolCallStates?.some(
            (state) => state.toolCall.function.name === "Code",
          ),
        );
      const codeState = assistant?.toolCallStates?.find(
        (state) => state.toolCall.function.name === "Code",
      );
      expect(codeState?.childToolCallStates).toHaveLength(1);
      expect(codeState?.childToolCallStates?.[0]).toMatchObject({
        status: "done",
        toolCall: { function: { name: "Read" } },
      });
      expect(codeState?.output?.[0].content).toContain("from script");
    });
  });

  it("does not offer Code when the setting is off", async () => {
    process.env.TNT_CODE_MODE = "0";
    const offeredTools: string[][] = [];
    const session = sessionWith([
      { message: { role: "user", content: "hello" }, contextItems: [] },
    ]);
    const turn = await startVsCodeEngineTurn({
      session,
      model,
      mode: "bypassPermissions",
      agentMode: "agent",
      emit: () => undefined,
      llmApi: {
        chatCompletionStream: async function* (request: any) {
          offeredTools.push(
            (request?.tools ?? []).map(
              (tool: any) => tool.function?.name ?? tool.name,
            ),
          );
          yield {
            id: "chunk-1",
            object: "chat.completion.chunk",
            created: 0,
            model: model.model,
            choices: [
              {
                index: 0,
                delta: { role: "assistant", content: "Hi" },
                finish_reason: "stop",
              },
            ],
            usage: {
              prompt_tokens: 10,
              completion_tokens: 2,
              total_tokens: 12,
            },
          } as never;
        },
      } as unknown as BaseLlmApi,
    });
    await turn.controller.done;
    expect(offeredTools[0]).not.toContain("Code");
  });
});
