import type { BaseLlmApi } from "@tnt/openai-adapters";
import type { ChatHistoryItem, ModelDescription, Session } from "core";
import fs from "fs";
import os from "os";
import path from "path";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { AgentEvent } from "../../../cli/src/protocol/events";
import {
  HostChatHistory,
  HostQuiz,
  modelConfigFor,
  policiesForMode,
  startVsCodeEngineTurn,
  systemMessageSectionsFor,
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
    expect(names).toHaveLength(14);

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

    const turn = startVsCodeEngineTurn({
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

    const turn = startVsCodeEngineTurn({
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

  it("sends the workspace prompt with the turn's first request", async () => {
    const workspaceRoot = tempWorkspace("Prefer tabs over spaces here.");
    const seen: string[] = [];
    const session = sessionWith([
      { message: { role: "user", content: "hello" }, contextItems: [] },
    ]);

    const turn = startVsCodeEngineTurn({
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
});
