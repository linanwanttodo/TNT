import {
  clearSubagentRuns,
  createSubagentRun,
  findSubagentRunBySessionId,
  getSubagentRun,
  listSubagentRuns,
  MAX_SETTLED_SUBAGENT_RUNS,
  updateSubagentRun,
} from "core/subagent/runtime/spawner.js";
import { beforeEach, describe, expect, it } from "vitest";

const agent = { model: { name: "explore" }, llmApi: {}, assistant: {} } as any;

beforeEach(() => {
  clearSubagentRuns();
});

describe("subagent run registry", () => {
  it("creates a unique live handle for a persisted child session", () => {
    const run = createSubagentRun({
      sessionId: "child-1",
      parentSessionId: "parent-1",
      realmId: 7,
      agent,
    });

    expect(run).toMatchObject({
      sessionId: "child-1",
      parentSessionId: "parent-1",
      realmId: 7,
      agentType: "explore",
      status: "pending",
    });
    expect(getSubagentRun(run.runId)).toBe(run);
    expect(findSubagentRunBySessionId("child-1")).toBe(run);
  });

  it("lists only runs belonging to the requested parent", () => {
    createSubagentRun({
      sessionId: "child-1",
      parentSessionId: "parent-1",
      realmId: 1,
      agent,
    });
    createSubagentRun({
      sessionId: "child-2",
      parentSessionId: "parent-2",
      realmId: 1,
      agent,
    });

    expect(listSubagentRuns("parent-1")).toHaveLength(1);
    expect(listSubagentRuns()).toHaveLength(2);
  });

  it("updates status without replacing the run identity", () => {
    const run = createSubagentRun({
      sessionId: "child-1",
      parentSessionId: "parent-1",
      realmId: 1,
      agent,
    });
    updateSubagentRun(run.runId, { status: "waiting_input" });

    expect(getSubagentRun(run.runId)).toBe(run);
    expect(run.status).toBe("waiting_input");
  });
});

describe("settled run retention", () => {
  it("drops the oldest settled runs past the cap", () => {
    const runs = [];
    for (let index = 0; index <= MAX_SETTLED_SUBAGENT_RUNS; index += 1) {
      const run = createSubagentRun({
        sessionId: `child-${index}`,
        parentSessionId: "parent-1",
        realmId: 1,
        agent,
      });
      updateSubagentRun(run.runId, {
        status: "done",
        result: { success: true, response: "ok" },
      });
      runs.push(run);
    }

    expect(getSubagentRun(runs[0].runId)).toBeUndefined();
    expect(getSubagentRun(runs[runs.length - 1].runId)).toBeDefined();
    expect(listSubagentRuns()).toHaveLength(MAX_SETTLED_SUBAGENT_RUNS);
  });

  it("keeps the parent context and queued messages until the run is pruned", () => {
    const run = createSubagentRun({
      sessionId: "child-1",
      parentSessionId: "parent-1",
      realmId: 1,
      agent,
      parentContext: { id: "ctx-1" } as any,
    });
    run.pendingMessages.push("steer after settle");

    updateSubagentRun(run.runId, {
      status: "done",
      result: { success: true, response: "ok" },
    });

    expect(run.parentContext).toEqual({ id: "ctx-1" });
    expect(run.pendingMessages).toEqual(["steer after settle"]);
    expect(run.result?.response).toBe("ok");
  });
});
