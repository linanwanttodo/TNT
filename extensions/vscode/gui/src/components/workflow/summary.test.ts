import { describe, expect, it } from "vitest";
import type { WorkflowAgentState } from "../../redux/slices/workflowSlice";
import { agentIdleMs, agentTokens, summarizeAgents } from "./summary";

const agent = (partial: Partial<WorkflowAgentState>): WorkflowAgentState => ({
  id: "a",
  status: "running",
  ...partial,
});

describe("summarizeAgents", () => {
  it("counts settled including failures and sums reported tokens only", () => {
    const summary = summarizeAgents(
      [
        agent({
          id: "1",
          status: "completed",
          startedAt: 1000,
          finishedAt: 61_000,
          usage: { promptTokens: 50_000, completionTokens: 6_900 },
        }),
        agent({
          id: "2",
          status: "failed",
          startedAt: 2000,
          finishedAt: 32_000,
          usage: { promptTokens: 1000, completionTokens: 100 },
        }),
        agent({ id: "3", status: "running", startedAt: 3000 }),
      ],
      91_000,
    );
    expect(summary).toMatchObject({
      total: 3,
      settled: 2,
      completed: 1,
      failed: 1,
      running: 1,
      tokensReported: true,
      tokens: 58_000,
      elapsedMs: 90_000,
    });
  });

  it("reports no tokens and no elapsed when nothing was reported", () => {
    const summary = summarizeAgents([agent({ status: "pending" })], 5000);
    expect(summary.tokensReported).toBe(false);
    expect(summary.elapsedMs).toBeUndefined();
    expect(summarizeAgents([], 5000).total).toBe(0);
  });
});

describe("agentIdleMs / agentTokens", () => {
  it("derives idle from the newest event past the threshold", () => {
    const running = agent({
      startedAt: 0,
      lastActivityAt: 50_000,
    });
    expect(agentIdleMs(running, 55_000)).toBeUndefined();
    expect(agentIdleMs(running, 90_000)).toBe(40_000);
    expect(
      agentIdleMs(agent({ status: "completed", lastActivityAt: 0 }), 90_000),
    ).toBeUndefined();
  });

  it("is undefined until usage settles", () => {
    expect(agentTokens(agent({}))).toBeUndefined();
    expect(
      agentTokens(agent({ usage: { promptTokens: 10, completionTokens: 5 } })),
    ).toBe(15);
  });
});
