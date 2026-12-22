import type { ModelConfig } from "@tnt/config-yaml";
import type { ChatHistoryItem } from "core/index.js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const createLlmApiMock = vi.hoisted(() => vi.fn());

vi.mock("../config/index.js", () => ({
  createLlmApi: createLlmApiMock,
}));

import { runWithEngineServices } from "../engine/context.js";
import type { EngineServices } from "../engine/context.js";

import { advisorTool, resolveAdvisorReviewer } from "./advisor.js";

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
  args: { focus?: string } = {},
  sessionId = "advisor-test-session",
): Promise<string> {
  const services = {
    chatHistory: { getHistory: () => history },
    model: { getState: () => state },
    session: { sessionId },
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
});
