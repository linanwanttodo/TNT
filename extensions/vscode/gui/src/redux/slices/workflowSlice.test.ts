import { describe, expect, it } from "vitest";
import reducer, {
  confirmResponded,
  INITIAL_WORKFLOW_STATE,
  workflowEventReceived,
  workflowListReceived,
  WorkflowState,
} from "./workflowSlice";

const plan = {
  meta: {
    name: "audit",
    description: "Audit the repo",
    phases: ["Scan", "Fix"],
  },
  limits: { concurrency: 4, maxAgents: 50, budgetUsd: 2 },
  scriptPreview: "phase('Scan')",
  script: "phase('Scan'); await agent('look', { agentType: 'Explore' });",
};

function confirm(state: WorkflowState, runId = "r1"): WorkflowState {
  return reducer(
    state,
    workflowEventReceived({
      runId,
      event: { type: "confirm_requested", plan },
    }),
  );
}

describe("workflowSlice", () => {
  it("queues a confirm request with pending phases from meta", () => {
    const state = confirm(INITIAL_WORKFLOW_STATE);
    expect(state.confirmQueue).toEqual(["r1"]);
    const run = state.runs.r1;
    expect(run.status).toBe("awaiting_confirmation");
    expect(run.name).toBe("audit");
    expect(run.phases.map((p) => [p.title, p.status])).toEqual([
      ["Scan", "pending"],
      ["Fix", "pending"],
    ]);
  });

  it("approve moves the run to running and dequeues it; reject settles it", () => {
    const approved = reducer(
      confirm(INITIAL_WORKFLOW_STATE),
      confirmResponded({ runId: "r1", approved: true }),
    );
    expect(approved.confirmQueue).toEqual([]);
    expect(approved.runs.r1.status).toBe("running");

    const rejected = reducer(
      confirm(INITIAL_WORKFLOW_STATE),
      confirmResponded({ runId: "r1", approved: false }),
    );
    expect(rejected.confirmQueue).toEqual([]);
    expect(rejected.runs.r1.status).toBe("rejected");
    expect(rejected.runs.r1.plan).toBeUndefined();
  });

  it("tracks phase and agent status through the timeline", () => {
    let state = reducer(
      confirm(INITIAL_WORKFLOW_STATE),
      confirmResponded({ runId: "r1", approved: true }),
    );
    const send = (event: any) => {
      state = reducer(state, workflowEventReceived({ runId: "r1", event }));
    };
    send({
      type: "run_started",
      runId: "r1",
      meta: plan.meta,
      timestamp: 1000,
    });
    send({ type: "phase", title: "Scan", timestamp: 1100 });
    send({
      type: "agent_started",
      id: "a1",
      label: "scan-src",
      agentType: "Explore",
      model: "deepseek-flash",
      timestamp: 1200,
    });
    send({
      type: "agent_started",
      id: "a2",
      label: "scan-tests",
      timestamp: 1250,
    });

    let run = state.runs.r1;
    expect(run.phases[0].status).toBe("running");
    expect(run.phases[1].status).toBe("pending");
    expect(run.agents.a1.status).toBe("running");
    expect(run.agents.a1.phase).toBe("Scan");
    expect(run.agentsStarted).toBe(2);

    send({
      type: "agent_finished",
      id: "a1",
      usage: { promptTokens: 100, completionTokens: 20, costUsd: 0.01 },
      timestamp: 2000,
    });
    send({ type: "agent_failed", id: "a2", error: "boom", timestamp: 2100 });
    run = state.runs.r1;
    expect(run.agents.a1.status).toBe("completed");
    expect(run.agents.a2.status).toBe("failed");
    expect(run.usage).toEqual({
      promptTokens: 100,
      completionTokens: 20,
      costUsd: 0.01,
    });
    // Still the current phase, so it reads running until the run moves on.
    expect(run.phases[0].status).toBe("running");

    send({ type: "phase", title: "Fix", timestamp: 2200 });
    run = state.runs.r1;
    expect(run.phases[0].status).toBe("failed");
    expect(run.phases[1].status).toBe("running");

    send({ type: "run_finished", status: "failed", timestamp: 3000 });
    run = state.runs.r1;
    expect(run.status).toBe("failed");
    expect(run.finishedAt).toBe(3000);
    expect(state.notices).toHaveLength(1);
    expect(state.notices[0]).toMatchObject({
      runId: "r1",
      name: "audit",
      status: "failed",
      durationMs: 2000,
      agentsStarted: 2,
      phaseCount: 2,
    });
  });

  it("cancels still-running agents when the run is cancelled", () => {
    let state = confirm(INITIAL_WORKFLOW_STATE);
    const send = (event: any) => {
      state = reducer(state, workflowEventReceived({ runId: "r1", event }));
    };
    send({ type: "run_started", runId: "r1", timestamp: 0 });
    send({ type: "agent_started", id: "a1", timestamp: 10 });
    send({ type: "run_finished", status: "cancelled", timestamp: 20 });
    expect(state.runs.r1.agents.a1.status).toBe("cancelled");
    expect(state.notices[0].status).toBe("cancelled");
  });

  it("merges run_summary and notices a background completion once", () => {
    let state = confirm(INITIAL_WORKFLOW_STATE);
    const summary = {
      runId: "r1",
      name: "audit",
      status: "completed" as const,
      startedAt: 1000,
      finishedAt: 4000,
      agentsStarted: 3,
      phases: ["Scan", "Fix"],
      usage: { promptTokens: 900, completionTokens: 100, costUsd: 0.05 },
      resultPreview: '{"ok":true}',
    };
    state = reducer(
      state,
      workflowEventReceived({
        runId: "r1",
        event: { type: "run_summary", summary },
      }),
    );
    // A duplicate terminal summary must not double-notice.
    state = reducer(
      state,
      workflowEventReceived({
        runId: "r1",
        event: { type: "run_summary", summary },
      }),
    );
    expect(state.runs.r1.status).toBe("completed");
    expect(state.runs.r1.resultPreview).toBe('{"ok":true}');
    expect(state.confirmQueue).toEqual([]);
    expect(state.notices).toHaveLength(1);
    expect(state.notices[0].durationMs).toBe(3000);
  });

  it("list load seeds runs and saved without notices for old terminal runs", () => {
    const state = reducer(
      INITIAL_WORKFLOW_STATE,
      workflowListReceived({
        runs: [
          {
            runId: "old",
            name: "yesterday",
            status: "completed",
            startedAt: 1,
            finishedAt: 2,
            agentsStarted: 1,
            phases: ["Scan"],
            usage: { promptTokens: 1, completionTokens: 1, costUsd: 0 },
          },
        ],
        saved: [
          {
            name: "audit",
            scope: "project",
            filePath: ".tnt/workflows/audit.js",
            phases: ["Scan"],
          },
        ],
      }),
    );
    expect(state.listLoaded).toBe(true);
    expect(state.runs.old.status).toBe("completed");
    expect(state.notices).toEqual([]);
    expect(state.saved).toHaveLength(1);
  });

  it("keeps logs bounded", () => {
    let state = confirm(INITIAL_WORKFLOW_STATE);
    for (let i = 0; i < 120; i++) {
      state = reducer(
        state,
        workflowEventReceived({
          runId: "r1",
          event: { type: "log", message: `line ${i}`, timestamp: i },
        }),
      );
    }
    expect(state.runs.r1.logs).toHaveLength(100);
    expect(state.runs.r1.logs[0].message).toBe("line 20");
  });
});
