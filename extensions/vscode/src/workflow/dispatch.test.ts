import { describe, expect, it, vi } from "vitest";

import {
  composeWorkflowSubagentPrompt,
  createVsCodeWorkflowDispatch,
} from "./dispatch";

const signal = new AbortController().signal;

describe("createVsCodeWorkflowDispatch", () => {
  it("runs general-purpose agents through the injected turn", async () => {
    const runTurn = vi.fn(
      async (_prompt: string, _signal: AbortSignal, _report?: unknown) => ({
        text: "answer",
        sessionId: "s1",
        usage: { promptTokens: 3, completionTokens: 2, costUsd: 0.001 },
      }),
    );
    const dispatch = createVsCodeWorkflowDispatch(runTurn);
    const outcome = await dispatch(
      { prompt: "look", agentType: "general-purpose", attempt: 1 },
      signal,
      () => {},
    );
    expect(outcome).toEqual({
      text: "answer",
      sessionId: "s1",
      usage: { promptTokens: 3, completionTokens: 2, costUsd: 0.001 },
    });
    expect(runTurn.mock.calls[0][0]).toContain("look");
    expect(runTurn.mock.calls[0][0]).toContain("read-only");
  });

  it("errors explicitly on roster agents, model overrides, isolation", async () => {
    const runTurn = vi.fn(async () => ({ text: "answer" }));
    const dispatch = createVsCodeWorkflowDispatch(runTurn);
    await expect(
      dispatch(
        { prompt: "x", agentType: "reviewer", attempt: 1 },
        signal,
        () => {},
      ),
    ).rejects.toThrow(/does not support agentType "reviewer"/);
    await expect(
      dispatch({ prompt: "x", model: "gpt-4o", attempt: 1 }, signal, () => {}),
    ).rejects.toThrow(/does not support a per-agent model/);
    await expect(
      dispatch(
        { prompt: "x", isolation: "worktree", attempt: 1 },
        signal,
        () => {},
      ),
    ).rejects.toThrow(/does not support isolation "worktree"/);
    expect(runTurn).not.toHaveBeenCalled();
  });

  it("asks for JSON only when the script requested a schema", () => {
    const prompt = composeWorkflowSubagentPrompt({
      prompt: "count files",
      schema: { type: "object", properties: { n: { type: "number" } } },
      attempt: 1,
    });
    expect(prompt).toContain("JSON only");
    expect(prompt).toContain('"n"');
    expect(prompt).toContain("count files");
  });
});

describe("createToolCallTracker", () => {
  it("pairs started/finished by id and synthesizes ids when absent", async () => {
    const { createToolCallTracker } = await import("./dispatch");
    const tracker = createToolCallTracker("turn-1");
    expect(tracker.started("Read", "c1")).toEqual({
      id: "c1",
      name: "Read",
      status: "running",
    });
    const synthesized = tracker.started("Search");
    expect(synthesized.id).toBe("turn-1-tool-1");
    expect(tracker.finished("Search", undefined, false)).toEqual({
      id: "turn-1-tool-1",
      name: "Search",
      status: "completed",
    });
    expect(tracker.finished("Read", "c1", true).status).toBe("failed");
    expect(tracker.list()).toHaveLength(2);
  });

  it("passes the progress reporter through to the turn", async () => {
    const reports: unknown[] = [];
    const runTurn = vi.fn(async (_prompt, _signal, report) => {
      report({ model: "m", outputDelta: "hi" });
      return {
        text: "answer",
        sessionId: "s1",
        model: "m",
        toolCalls: [{ id: "t1", name: "Read", status: "completed" as const }],
      };
    });
    const dispatch = createVsCodeWorkflowDispatch(runTurn as never);
    const outcome = await dispatch(
      { prompt: "look", attempt: 1 },
      signal,
      (progress) => reports.push(progress),
    );
    expect(reports).toEqual([{ model: "m", outputDelta: "hi" }]);
    expect(outcome).toMatchObject({
      model: "m",
      toolCalls: [{ id: "t1", name: "Read", status: "completed" }],
    });
    // Ephemeral engine session: never marked openable.
    expect(outcome.sessionOpenable).toBeUndefined();
  });
});
