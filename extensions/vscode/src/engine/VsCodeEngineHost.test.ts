import type { BaseLlmApi } from "@tnt/openai-adapters";
import type { ChatHistoryItem, ModelDescription, Session } from "core";
import fs from "fs";
import os from "os";
import path from "path";
import { afterEach, describe, expect, it } from "vitest";

import type { AgentEvent } from "../../../cli/src/protocol/events";
import {
  HostChatHistory,
  modelConfigFor,
  policiesForMode,
  startVsCodeEngineTurn,
  systemMessageSectionsFor,
  toolsForHost,
  VSCODE_ENGINE_TOOLS,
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
});

describe("Code Mode in the IDE host", () => {
  afterEach(() => {
    delete process.env.TNT_CODE_MODE;
  });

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
    let turn: ReturnType<typeof startVsCodeEngineTurn>;
    turn = startVsCodeEngineTurn({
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
        "parentToolCallId" in event && event.parentToolCallId === "code-call-1",
    );
    expect(childEvents.map((event) => event.type)).toEqual([
      "tool.started",
      "permission.requested",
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

  it("does not offer Code when the setting is off", async () => {
    process.env.TNT_CODE_MODE = "0";
    const offeredTools: string[][] = [];
    const session = sessionWith([
      { message: { role: "user", content: "hello" }, contextItems: [] },
    ]);
    const turn = startVsCodeEngineTurn({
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
