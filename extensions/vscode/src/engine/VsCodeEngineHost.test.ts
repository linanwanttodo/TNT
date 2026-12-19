import type { BaseLlmApi } from "@tnt/openai-adapters";
import type { ChatHistoryItem, ModelDescription, Session } from "core";
import fs from "fs";
import os from "os";
import path from "path";
import { afterEach, describe, expect, it } from "vitest";

import type { AgentEvent } from "../../../cli/src/protocol/events";
import {
  accumulateSessionUsage,
  HostChatHistory,
  modelConfigFor,
  policiesForMode,
  startVsCodeEngineTurn,
  systemMessageSectionsFor,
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
    const turn = startVsCodeEngineTurn({
      session,
      model,
      mode: "bypassPermissions",
      agentMode: "agent",
      emit: () => undefined,
      llmApi: textOnlyApi("Hi there"),
      persist: (next) => persisted.push(next),
    });
    await turn.controller.done;
    // persist runs in a finally chained off controller.done
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(session.usage?.promptTokens).toBe(10);
    expect(session.usage?.completionTokens).toBe(2);
    expect(persisted.at(-1)?.usage?.promptTokens).toBe(10);
  });
});
