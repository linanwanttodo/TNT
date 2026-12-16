import { beforeEach, describe, expect, it, vi } from "vitest";

import type { AgentEvent } from "../protocol/events.js";

const { streamChatResponse } = vi.hoisted(() => ({
  streamChatResponse: vi.fn(),
}));

vi.mock("../stream/streamChatResponse.js", () => ({ streamChatResponse }));

import { runAgentTurn, startAgentTurn } from "./controller.js";

function eventsOf(): {
  events: AgentEvent[];
  onEvent: (event: AgentEvent) => void;
} {
  const events: AgentEvent[] = [];
  return { events, onEvent: (event) => events.push(event) };
}

function semantic(events: AgentEvent[]): AgentEvent[] {
  return events.filter((event) => event.type !== "turn.state");
}

const model = { model: "test-model" } as never;
const llmApi = {} as never;

beforeEach(() => {
  streamChatResponse.mockReset();
});

describe("session controller", () => {
  it("wraps one turn in started/completed events", async () => {
    streamChatResponse.mockResolvedValue("answer");
    const { events, onEvent } = eventsOf();

    const response = await runAgentTurn({
      chatHistory: [],
      model,
      llmApi,
      sessionId: "session-1",
      turnId: "turn-1",
      onEvent,
    });

    expect(response).toBe("answer");
    expect(semantic(events).map((event) => event.type)).toEqual([
      "turn.started",
      "turn.completed",
    ]);
    expect(semantic(events)[0]).toMatchObject({
      sessionId: "session-1",
      turnId: "turn-1",
      seq: 1,
    });
    expect(semantic(events)[1]).toMatchObject({ content: "answer" });
    expect(semantic(events)[1].seq).toBeGreaterThan(2);
  });

  it("reports a failed turn and rethrows", async () => {
    streamChatResponse.mockRejectedValue(new Error("provider down"));
    const { events, onEvent } = eventsOf();

    await expect(
      runAgentTurn({ chatHistory: [], model, llmApi, onEvent }),
    ).rejects.toThrow("provider down");

    expect(semantic(events).map((event) => event.type)).toEqual([
      "turn.started",
      "turn.failed",
    ]);
    expect(semantic(events)[1]).toMatchObject({ message: "provider down" });
  });

  it("reports an interrupt when the handle aborts", async () => {
    streamChatResponse.mockImplementation(
      (...args: unknown[]) =>
        new Promise<string>((resolve) => {
          const controller = args[3] as AbortController;
          controller.signal.addEventListener("abort", () => resolve("partial"));
        }),
    );
    const { events, onEvent } = eventsOf();
    const handle = startAgentTurn({
      chatHistory: [],
      model,
      llmApi,
      onEvent,
    });

    handle.interrupt();
    await handle.done;

    expect(semantic(events).map((event) => event.type)).toEqual([
      "turn.started",
      "turn.interrupted",
    ]);
    expect(semantic(events)[1]).toMatchObject({ reason: "user_abort" });
  });

  it("reports a normal no-tool-calls ending as completed, not interrupted", async () => {
    streamChatResponse.mockImplementation(
      (...args: unknown[]) =>
        new Promise<string>((resolve) => {
          const callbacks = args[4] as {
            onTurnTerminated?: (reason: string) => void;
          };
          callbacks?.onTurnTerminated?.("no_tool_calls");
          resolve("answer");
        }),
    );
    const { events, onEvent } = eventsOf();

    const response = await runAgentTurn({
      chatHistory: [],
      model,
      llmApi,
      onEvent,
    });

    expect(response).toBe("answer");
    expect(semantic(events).map((event) => event.type)).toEqual([
      "turn.started",
      "turn.completed",
    ]);
    expect(semantic(events)[1]).toMatchObject({ content: "answer" });
  });

  it("reports a truncated turn as interrupted with its notice", async () => {
    streamChatResponse.mockImplementation(
      (...args: unknown[]) =>
        new Promise<string>((resolve) => {
          const callbacks = args[4] as {
            onTurnTerminated?: (
              reason: string,
              detail?: { notice?: string },
            ) => void;
          };
          callbacks?.onTurnTerminated?.("max_steps", {
            notice: "Stopped after reaching the step limit.",
          });
          resolve("partial");
        }),
    );
    const { events, onEvent } = eventsOf();

    const response = await runAgentTurn({
      chatHistory: [],
      model,
      llmApi,
      onEvent,
    });

    expect(response).toBe("partial");
    expect(semantic(events).map((event) => event.type)).toEqual([
      "turn.started",
      "turn.interrupted",
    ]);
    expect(semantic(events)[1]).toMatchObject({
      reason: "max_steps",
      notice: "Stopped after reaching the step limit.",
    });
  });

  it("emits turn.state records alongside the semantic events", async () => {
    streamChatResponse.mockResolvedValue("answer");
    const { events, onEvent } = eventsOf();

    await runAgentTurn({
      chatHistory: [],
      model,
      llmApi,
      sessionId: "session-state",
      turnId: "turn-state",
      onEvent,
    });

    const states = events.filter((event) => event.type === "turn.state");
    expect(states.length).toBeGreaterThanOrEqual(2);
    expect(states[0]).toMatchObject({
      from: "created",
      to: "preparing",
      trigger: "start",
    });
    expect(states.at(-1)).toMatchObject({ to: "completed" });
  });

  it("keeps one turn id and one sequence per run", async () => {
    streamChatResponse.mockResolvedValue("ok");
    const first = eventsOf();
    const second = eventsOf();

    await runAgentTurn({
      chatHistory: [],
      model,
      llmApi,
      onEvent: first.onEvent,
    });
    await runAgentTurn({
      chatHistory: [],
      model,
      llmApi,
      onEvent: second.onEvent,
    });

    expect(first.events[0].turnId).not.toBe(second.events[0].turnId);
    expect(semantic(first.events)[1].seq).toBeGreaterThan(2);
    expect(semantic(second.events)[1].seq).toBeGreaterThan(2);
    const seqs = first.events.map((event) => event.seq);
    expect(seqs).toEqual([...seqs].sort((a, b) => a - b));
  });
});
