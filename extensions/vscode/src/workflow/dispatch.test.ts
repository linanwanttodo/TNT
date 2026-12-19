import { describe, expect, it, vi } from "vitest";

import {
  composeWorkflowSubagentPrompt,
  createVsCodeWorkflowDispatch,
} from "./dispatch";

const signal = new AbortController().signal;

describe("createVsCodeWorkflowDispatch", () => {
  it("runs general-purpose agents through the injected turn", async () => {
    const runTurn = vi.fn(async () => ({
      text: "answer",
      sessionId: "s1",
      usage: { promptTokens: 3, completionTokens: 2, costUsd: 0.001 },
    }));
    const dispatch = createVsCodeWorkflowDispatch(runTurn);
    const outcome = await dispatch(
      { prompt: "look", agentType: "general-purpose", attempt: 1 },
      signal,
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
      dispatch({ prompt: "x", agentType: "reviewer", attempt: 1 }, signal),
    ).rejects.toThrow(/does not support agentType "reviewer"/);
    await expect(
      dispatch({ prompt: "x", model: "gpt-4o", attempt: 1 }, signal),
    ).rejects.toThrow(/does not support a per-agent model/);
    await expect(
      dispatch({ prompt: "x", isolation: "worktree", attempt: 1 }, signal),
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
