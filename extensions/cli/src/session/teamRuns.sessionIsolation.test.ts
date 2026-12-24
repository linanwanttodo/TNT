import { afterEach, describe, expect, it } from "vitest";

import {
  beginTeamRun,
  createSession,
  createTeamTask,
  finishTeamRun,
  getCurrentTeamRunId,
  listTeamTasks,
} from "core/session/index.js";

const SESSION_A = "team-session-a";
const SESSION_B = "team-session-b";

describe("the team run of one session", () => {
  afterEach(() => {
    const runId = getCurrentTeamRunId(SESSION_A);
    if (runId) finishTeamRun(runId, "failed");
  });

  it("does not answer for another session", () => {
    createSession([], SESSION_A);
    const run = beginTeamRun({
      team: "dev",
      goal: "ship the feature",
      mode: "parallel",
      members: ["implementer"],
    });
    createTeamTask(run.runId, { subject: "write the parser" });

    expect(getCurrentTeamRunId()).toBe(run.runId);
    expect(listTeamTasks(run.runId)).toHaveLength(1);
    expect(listTeamTasks(run.runId, SESSION_B)).toEqual([]);

    createSession([], SESSION_B);

    expect(getCurrentTeamRunId()).toBeUndefined();
    expect(listTeamTasks(run.runId)).toEqual([]);
    expect(getCurrentTeamRunId(SESSION_A)).toBe(run.runId);
  });
});
