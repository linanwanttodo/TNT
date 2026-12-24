import type { ModelConfig } from "@tnt/config-yaml";
import type { ChatHistoryItem } from "core/index.js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const createLlmApiMock = vi.hoisted(() => vi.fn());

vi.mock("core/config/index.js", () => ({
  createLlmApi: createLlmApiMock,
}));

import { runWithEngineServices } from "../engine/context.js";
import type { EngineServices } from "../engine/context.js";

import { advisorTool, resolveAdvisorReviewer } from "core/tools/advisor.js";

function model(overrides: Partial<ModelConfig>): ModelConfig {
  return {
    name: "model",
    provider: "openai",
    model: "gpt-4o",
    roles: ["chat"],
    ...overrides,
  } as ModelConfig;
}

function answer(text: string) {
  return {
    chatCompletionNonStream: vi.fn().mockResolvedValue({
      choices: [{ message: { content: text } }],
    }),
  };
}

const history: ChatHistoryItem[] = [
  {
    message: { role: "user", content: "Make the build pass" },
    contextItems: [],
  } as unknown as ChatHistoryItem,
];

function runTool(
  state: {
    llmApi: unknown;
    model: ModelConfig | null;
    assistant?: { models?: ModelConfig[] } | null;
  },
  args: { focus?: string; model?: string } = {},
  sessionId = "advisor-test-session",
  settings?: { mode?: "session" | "model" | "agent"; model?: string },
): Promise<string> {
  const services = {
    chatHistory: { getHistory: () => history },
    model: { getState: () => state },
    session: { sessionId },
    advisorSettings: () => settings,
  } as unknown as EngineServices;
  return runWithEngineServices(services, () =>
    advisorTool.run(args, { toolCallId: "call-1", parallelToolCallCount: 1 }),
  ) as Promise<string>;
}

describe("resolveAdvisorReviewer", () => {
  beforeEach(() => {
    createLlmApiMock.mockReset();
  });

  it("answers nothing when the session has no model", () => {
    expect(resolveAdvisorReviewer(null)).toBeNull();
    expect(
      resolveAdvisorReviewer({ llmApi: null, model: null, assistant: null }),
    ).toBeNull();
  });

  it("falls back to the session's own model when no advisor is configured", () => {
    const sessionApi = answer('{"notes":[]}');
    const session = model({ name: "session", roles: ["chat"] });

    const reviewer = resolveAdvisorReviewer({
      llmApi: sessionApi as never,
      model: session,
      assistant: { models: [session] },
    });

    expect(reviewer).toMatchObject({
      llmApi: sessionApi,
      model: session,
      separate: false,
      configured: false,
    });
    expect(createLlmApiMock).not.toHaveBeenCalled();
  });

  it("prefers a model that declares the advisor role", () => {
    const sessionApi = answer('{"notes":[]}');
    const session = model({ name: "session", roles: ["chat"] });
    const reviewerModel = model({ name: "reviewer", roles: ["advisor"] });
    const reviewerApi = answer('{"notes":[]}');
    createLlmApiMock.mockReturnValue(reviewerApi);

    const reviewer = resolveAdvisorReviewer({
      llmApi: sessionApi as never,
      model: session,
      assistant: { models: [session, reviewerModel] },
    });

    expect(reviewer).toMatchObject({
      llmApi: reviewerApi,
      model: reviewerModel,
      separate: true,
      configured: true,
    });
    expect(createLlmApiMock).toHaveBeenCalledWith(reviewerModel);
  });

  it("does not count the session's own model as a second opinion", () => {
    const sessionApi = answer('{"notes":[]}');
    const session = model({
      name: "session",
      roles: ["chat", "advisor"],
    });

    const reviewer = resolveAdvisorReviewer({
      llmApi: sessionApi as never,
      model: session,
      assistant: { models: [session] },
    });

    expect(reviewer).toMatchObject({
      llmApi: sessionApi,
      separate: false,
      configured: true,
    });
    expect(createLlmApiMock).not.toHaveBeenCalled();
  });

  it("falls back to the session model when the advisor model cannot build a client", () => {
    const sessionApi = answer('{"notes":[]}');
    const session = model({ name: "session" });
    createLlmApiMock.mockReturnValue(null);

    const reviewer = resolveAdvisorReviewer({
      llmApi: sessionApi as never,
      model: session,
      assistant: {
        models: [model({ name: "reviewer", roles: ["advisor"] })],
      },
    });

    expect(reviewer).toMatchObject({
      separate: false,
      configured: false,
      source: "session",
      fallback: "reviewer-unavailable",
      requested: "reviewer",
    });
  });

  it("follows the session model in session mode even with an advisor role", () => {
    const sessionApi = answer('{"notes":[]}');
    const session = model({ name: "session" });
    const reviewer = resolveAdvisorReviewer(
      {
        llmApi: sessionApi as never,
        model: session,
        assistant: {
          models: [session, model({ name: "reviewer", roles: ["advisor"] })],
        },
      },
      { settings: { mode: "session" } },
    );

    expect(reviewer).toMatchObject({
      llmApi: sessionApi,
      model: session,
      separate: false,
      source: "session",
    });
    expect(createLlmApiMock).not.toHaveBeenCalled();
  });

  it("uses the model named in settings in model mode", () => {
    const sessionApi = answer('{"notes":[]}');
    const session = model({ name: "session" });
    const chosen = model({ name: "strong" });
    const chosenApi = answer('{"notes":[]}');
    createLlmApiMock.mockReturnValue(chosenApi);

    const reviewer = resolveAdvisorReviewer(
      {
        llmApi: sessionApi as never,
        model: session,
        assistant: { models: [session, chosen] },
      },
      { settings: { mode: "model", model: "strong" } },
    );

    expect(reviewer).toMatchObject({
      llmApi: chosenApi,
      model: chosen,
      separate: true,
      source: "explicit",
    });
    expect(createLlmApiMock).toHaveBeenCalledWith(chosen);
  });

  it("falls back to the session model when the named model is missing", () => {
    const sessionApi = answer('{"notes":[]}');
    const session = model({ name: "session" });

    const reviewer = resolveAdvisorReviewer(
      {
        llmApi: sessionApi as never,
        model: session,
        assistant: { models: [session] },
      },
      { settings: { mode: "model", model: "gone" } },
    );

    expect(reviewer).toMatchObject({
      llmApi: sessionApi,
      model: session,
      separate: false,
      source: "session",
      fallback: "model-missing",
      requested: "gone",
    });
  });

  it("takes the model the agent names in agent mode", () => {
    const sessionApi = answer('{"notes":[]}');
    const session = model({ name: "session" });
    const picked = model({ name: "picked" });
    const pickedApi = answer('{"notes":[]}');
    createLlmApiMock.mockReturnValue(pickedApi);

    const reviewer = resolveAdvisorReviewer(
      {
        llmApi: sessionApi as never,
        model: session,
        assistant: { models: [session, picked] },
      },
      { settings: { mode: "agent" }, agentModel: "picked" },
    );

    expect(reviewer).toMatchObject({
      llmApi: pickedApi,
      model: picked,
      separate: true,
      source: "agent-picked",
    });
  });

  it("falls back when the agent names an unknown model", () => {
    const sessionApi = answer('{"notes":[]}');
    const session = model({ name: "session" });
    const reviewer = resolveAdvisorReviewer(
      {
        llmApi: sessionApi as never,
        model: session,
        assistant: { models: [session] },
      },
      { settings: { mode: "agent" }, agentModel: "ghost" },
    );

    expect(reviewer).toMatchObject({
      llmApi: sessionApi,
      model: session,
      separate: false,
      source: "session",
      fallback: "agent-model-missing",
      requested: "ghost",
    });
  });
});

describe("Advisor tool", () => {
  beforeEach(() => {
    createLlmApiMock.mockReset();
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("returns the reviewer's notes as advisory elements", async () => {
    const sessionApi = answer(
      JSON.stringify({
        notes: [
          { severity: "concern", note: "The Windows path was never run." },
        ],
      }),
    );

    const result = await runTool({
      llmApi: sessionApi,
      model: model({ name: "session" }),
      assistant: { models: [] },
    });

    expect(result).toContain('<advisory severity="concern"');
    expect(result).toContain("The Windows path was never run.");
    expect(result).toContain("session model itself");
  });

  it("does not label a configured second model as the session model", async () => {
    const session = model({ name: "session" });
    const reviewerModel = model({ name: "reviewer", roles: ["advisor"] });
    createLlmApiMock.mockReturnValue(
      answer(
        JSON.stringify({
          notes: [
            { severity: "blocker", note: "The lock is double-unlocked." },
          ],
        }),
      ),
    );

    const result = await runTool({
      llmApi: answer('{"notes":[]}'),
      model: session,
      assistant: { models: [session, reviewerModel] },
    });

    expect(result).toContain("The lock is double-unlocked.");
    expect(result).not.toContain("session model itself");
  });

  it("passes the focus as the task rather than the last user turn", async () => {
    const sessionApi = answer('{"notes":[]}');

    await runTool(
      {
        llmApi: sessionApi,
        model: model({ name: "session" }),
        assistant: { models: [] },
      },
      { focus: "Check the retry loop" },
    );

    const request = sessionApi.chatCompletionNonStream.mock.calls[0][0];
    expect(request.messages[1].content).toContain(
      "The task the agent is working on:\nCheck the retry loop",
    );
  });

  it("sends the last user turn when no focus is given", async () => {
    const sessionApi = answer('{"notes":[]}');

    await runTool({
      llmApi: sessionApi,
      model: model({ name: "session" }),
      assistant: { models: [] },
    });

    const request = sessionApi.chatCompletionNonStream.mock.calls[0][0];
    expect(request.messages[1].content).toContain("Make the build pass");
  });

  it("says a configured reviewer found nothing worth flagging", async () => {
    createLlmApiMock.mockReturnValue(answer('{"notes":[]}'));
    const result = await runTool({
      llmApi: answer('{"notes":[]}'),
      model: model({ name: "session" }),
      assistant: {
        models: [
          model({ name: "session" }),
          model({ name: "reviewer", roles: ["advisor"] }),
        ],
      },
    });

    expect(result).toBe("The reviewer found nothing worth flagging.");
  });

  it("says the session model reviewed its own work when nothing is configured", async () => {
    const result = await runTool({
      llmApi: answer('{"notes":[]}'),
      model: model({ name: "session" }),
      assistant: { models: [] },
    });

    expect(result).toContain("No advisor model is configured");
  });

  it("says the configured reviewer could not be initialized instead of claiming none is configured", async () => {
    const sessionApi = answer(
      JSON.stringify({ notes: [{ severity: "nit", note: "Fallback hit." }] }),
    );
    createLlmApiMock.mockReturnValue(null);

    const result = await runTool({
      llmApi: sessionApi,
      model: model({ name: "session" }),
      assistant: {
        models: [
          model({ name: "session" }),
          model({ name: "reviewer", roles: ["advisor"] }),
        ],
      },
    });

    expect(result).toContain("Fallback hit.");
    expect(result).toContain(
      "The configured reviewer model (reviewer) could not be initialized",
    );
    expect(result).toContain("Configured models: session, reviewer.");
    expect(result).not.toContain("No second model was configured");
  });

  it("says the chosen reviewer could not be initialized in model mode", async () => {
    const sessionApi = answer(
      JSON.stringify({ notes: [{ severity: "nit", note: "Fallback hit." }] }),
    );
    createLlmApiMock.mockReturnValue(null);

    const result = await runTool(
      {
        llmApi: sessionApi,
        model: model({ name: "session" }),
        assistant: {
          models: [model({ name: "session" }), model({ name: "strong" })],
        },
      },
      {},
      "reviewer-unavailable-session",
      { mode: "model", model: "strong" },
    );

    expect(result).toContain("strong");
    expect(result).toContain("could not be initialized");
  });

  it("fails open when the reviewer cannot answer", async () => {
    const sessionApi = {
      chatCompletionNonStream: vi.fn().mockRejectedValue(new Error("502")),
    };

    const result = await runTool({
      llmApi: sessionApi,
      model: model({ name: "session" }),
      assistant: { models: [] },
    });

    expect(result).toBe(
      "The advisor did not return a usable review. Carry on without it.",
    );
  });

  it("does not repeat a finding it already delivered in the same session", async () => {
    const sessionApi = answer(
      JSON.stringify({
        notes: [
          { severity: "concern", note: "The Windows path was never run." },
        ],
      }),
    );
    const state = {
      llmApi: sessionApi,
      model: model({ name: "session" }),
      assistant: { models: [] },
    };

    const first = await runTool(state, {}, "repeat-session");
    const second = await runTool(state, {}, "repeat-session");

    expect(first).toContain("The Windows path was never run.");
    expect(second).not.toContain("The Windows path was never run.");
  });

  it("reports when no reviewer model is available at all", async () => {
    const result = await runTool({
      llmApi: null,
      model: null,
      assistant: null,
    });

    expect(result).toContain("no reviewer model is available");
  });

  it("self-reviews in session mode even when an advisor role exists", async () => {
    const sessionApi = answer(
      JSON.stringify({ notes: [{ severity: "nit", note: "Small thing." }] }),
    );
    const result = await runTool(
      {
        llmApi: sessionApi,
        model: model({ name: "session" }),
        assistant: {
          models: [
            model({ name: "session" }),
            model({ name: "reviewer", roles: ["advisor"] }),
          ],
        },
      },
      {},
      "session-mode-session",
      { mode: "session" },
    );

    expect(result).toContain("Small thing.");
    expect(result).toContain("follow the session model");
    expect(createLlmApiMock).not.toHaveBeenCalled();
  });

  it("says the session model reviewed when session mode finds nothing", async () => {
    const result = await runTool(
      {
        llmApi: answer('{"notes":[]}'),
        model: model({ name: "session" }),
        assistant: {
          models: [
            model({ name: "session" }),
            model({ name: "reviewer", roles: ["advisor"] }),
          ],
        },
      },
      {},
      "session-mode-empty-session",
      { mode: "session" },
    );

    expect(result).toContain("follow the session model");
    expect(result).toContain("found nothing worth flagging");
  });

  it("asks the model named in settings in model mode", async () => {
    const sessionApi = answer('{"notes":[]}');
    const chosenApi = answer(
      JSON.stringify({ notes: [{ severity: "concern", note: "Named hit." }] }),
    );
    const chosen = model({ name: "strong" });
    createLlmApiMock.mockReturnValue(chosenApi);

    const result = await runTool(
      {
        llmApi: sessionApi,
        model: model({ name: "session" }),
        assistant: { models: [model({ name: "session" }), chosen] },
      },
      {},
      "model-mode-session",
      { mode: "model", model: "strong" },
    );

    expect(result).toContain("Named hit.");
    expect(createLlmApiMock).toHaveBeenCalledWith(chosen);
    expect(chosenApi.chatCompletionNonStream).toHaveBeenCalled();
    expect(sessionApi.chatCompletionNonStream).not.toHaveBeenCalled();
  });

  it("names the missing model when model mode points at an unknown one", async () => {
    const sessionApi = answer(
      JSON.stringify({ notes: [{ severity: "nit", note: "Fallback hit." }] }),
    );
    const result = await runTool(
      {
        llmApi: sessionApi,
        model: model({ name: "session" }),
        assistant: { models: [model({ name: "session" })] },
      },
      {},
      "model-missing-session",
      { mode: "model", model: "gone" },
    );

    expect(result).toContain("Fallback hit.");
    expect(result).toContain("gone");
    expect(result).toContain("not configured");
    expect(result).toContain("session model");
  });

  it("uses the model the agent names in agent mode", async () => {
    const sessionApi = answer('{"notes":[]}');
    const picked = model({ name: "picked" });
    const pickedApi = answer(
      JSON.stringify({ notes: [{ severity: "nit", note: "Agent pick." }] }),
    );
    createLlmApiMock.mockReturnValue(pickedApi);

    const result = await runTool(
      {
        llmApi: sessionApi,
        model: model({ name: "session" }),
        assistant: { models: [model({ name: "session" }), picked] },
      },
      { model: "picked" },
      "agent-picked-session",
      { mode: "agent" },
    );

    expect(result).toContain("Agent pick.");
    expect(createLlmApiMock).toHaveBeenCalledWith(picked);
    expect(sessionApi.chatCompletionNonStream).not.toHaveBeenCalled();
  });

  it("ignores the agent model outside agent mode", async () => {
    const sessionApi = answer('{"notes":[]}');
    const picked = model({ name: "picked" });
    const result = await runTool(
      {
        llmApi: sessionApi,
        model: model({ name: "session" }),
        assistant: { models: [model({ name: "session" }), picked] },
      },
      { model: "picked" },
      "agent-ignored-session",
      { mode: "session" },
    );

    expect(createLlmApiMock).not.toHaveBeenCalled();
    expect(sessionApi.chatCompletionNonStream).toHaveBeenCalled();
    expect(result).toContain("found nothing worth flagging");
  });

  it("falls back and names an unknown agent model", async () => {
    const sessionApi = answer(
      JSON.stringify({ notes: [{ severity: "nit", note: "Fallback hit." }] }),
    );
    const result = await runTool(
      {
        llmApi: sessionApi,
        model: model({ name: "session" }),
        assistant: { models: [model({ name: "session" })] },
      },
      { model: "ghost" },
      "agent-missing-session",
      { mode: "agent" },
    );

    expect(result).toContain("Fallback hit.");
    expect(result).toContain("ghost");
    expect(result).toContain("not configured");
    expect(result).toContain("Configured models: session.");
  });

  it("lists the configured models when the agent names an unknown one", async () => {
    const sessionApi = answer(
      JSON.stringify({ notes: [{ severity: "nit", note: "Fallback hit." }] }),
    );
    const result = await runTool(
      {
        llmApi: sessionApi,
        model: model({ name: "session" }),
        assistant: {
          models: [
            model({ name: "session" }),
            model({ name: "reviewer", roles: ["advisor"] }),
          ],
        },
      },
      { model: "ghost" },
      "agent-missing-list-session",
      { mode: "agent" },
    );

    expect(result).toContain("Configured models: session, reviewer.");
  });

  it("says no models are configured when the agent names an unknown one and none exist", async () => {
    const sessionApi = answer(
      JSON.stringify({ notes: [{ severity: "nit", note: "Fallback hit." }] }),
    );
    const result = await runTool(
      {
        llmApi: sessionApi,
        model: model({ name: "session" }),
        assistant: { models: [] },
      },
      { model: "ghost" },
      "agent-missing-empty-session",
      { mode: "agent" },
    );

    expect(result).toContain("ghost");
    expect(result).toContain("No models are configured.");
  });

  it("lists the configured models when model mode points at an unknown one", async () => {
    const sessionApi = answer(
      JSON.stringify({ notes: [{ severity: "nit", note: "Fallback hit." }] }),
    );
    const result = await runTool(
      {
        llmApi: sessionApi,
        model: model({ name: "session" }),
        assistant: {
          models: [model({ name: "session" }), model({ name: "strong" })],
        },
      },
      {},
      "model-missing-list-session",
      { mode: "model", model: "gone" },
    );

    expect(result).toContain("gone");
    expect(result).toContain("Configured models: session, strong.");
  });

  it("keeps the default choice in agent mode when no model is named", async () => {
    const sessionApi = answer('{"notes":[]}');
    const reviewerModel = model({ name: "reviewer", roles: ["advisor"] });
    createLlmApiMock.mockReturnValue(answer('{"notes":[]}'));

    const result = await runTool(
      {
        llmApi: sessionApi,
        model: model({ name: "session" }),
        assistant: { models: [model({ name: "session" }), reviewerModel] },
      },
      {},
      "agent-default-session",
      { mode: "agent" },
    );

    expect(createLlmApiMock).toHaveBeenCalledWith(reviewerModel);
    expect(result).toBe("The reviewer found nothing worth flagging.");
  });
});
