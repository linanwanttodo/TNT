import { afterEach, describe, expect, it } from "vitest";

import {
  rememberTeamWorkflowGraph,
  teamWorkflowGraphFor,
} from "core/session/teamWorkflow.js";
import type { ToolCallCreateWorkflowCausalityGraph } from "core/session/workflowGraph.js";

import {
  beginTeamRun,
  createSession,
  finishTeamRun,
  forgetSessionTeamState,
  getCurrentTeamRunId,
  getTeamRunSessionId,
  startNewSession,
} from "core/session/index.js";

const SESSION_A = "forget-session-a";
const SESSION_B = "forget-session-b";

const graph = {
  steps: [],
  lanes: [],
  participants: [],
  handoffs: [],
} as ToolCallCreateWorkflowCausalityGraph;

function beginRunIn(sessionId: string): { runId: string } {
  createSession([], sessionId);
  return beginTeamRun({
    team: "dev",
    goal: "ship the feature",
    mode: "parallel",
    members: ["implementer"],
  });
}

describe("forgetting one session's team state", () => {
  afterEach(() => {
    for (const sessionId of [SESSION_A, SESSION_B]) {
      const runId = getCurrentTeamRunId(sessionId);
      if (runId) finishTeamRun(runId, "failed");
    }
  });

  it("drops the deleted session's runs and leaves the other untouched", () => {
    const runA = beginRunIn(SESSION_A);
    const runB = beginRunIn(SESSION_B);

    forgetSessionTeamState(SESSION_A);

    expect(getCurrentTeamRunId(SESSION_A)).toBeUndefined();
    expect(getCurrentTeamRunId(SESSION_B)).toBe(runB.runId);
    expect(getTeamRunSessionId(runB.runId)).toBe(SESSION_B);
    expect(getTeamRunSessionId(runA.runId)).toBeUndefined();
  });

  it("forgets the deleted session's remembered workflow graphs only", () => {
    const runA = beginRunIn(SESSION_A);
    const runB = beginRunIn(SESSION_B);
    rememberTeamWorkflowGraph(runA.runId, graph);
    rememberTeamWorkflowGraph(runB.runId, graph);

    forgetSessionTeamState(SESSION_A);

    expect(teamWorkflowGraphFor(runA.runId)).toBeUndefined();
    expect(teamWorkflowGraphFor(runB.runId)).toBe(graph);
  });

  it("clears the closed session when a new one takes its place", () => {
    const runA = beginRunIn(SESSION_A);
    rememberTeamWorkflowGraph(runA.runId, graph);

    startNewSession();

    expect(getCurrentTeamRunId(SESSION_A)).toBeUndefined();
    expect(teamWorkflowGraphFor(runA.runId)).toBeUndefined();
  });
});
