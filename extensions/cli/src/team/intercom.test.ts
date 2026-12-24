import type { AgentEvent } from "core/protocol/agentEvents.js";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import {
  resetAgentEventBus,
  subscribeAgentEvents,
} from "core/protocol/eventBus.js";
import {
  beginTeamRun,
  clearSessionTeamRuns,
  getTeamBriefs,
  updateSessionHistory,
} from "core/session/index.js";

import { shareTeamBrief } from "core/team/intercom.js";

let events: AgentEvent[];

beforeEach(() => {
  updateSessionHistory([]);
  clearSessionTeamRuns();
  events = [];
  subscribeAgentEvents((event) => events.push(event));
});

afterEach(() => {
  clearSessionTeamRuns();
  resetAgentEventBus();
});

describe("team intercom", () => {
  it("persists and publishes a short member brief", () => {
    const run = beginTeamRun({
      team: "dev",
      goal: "ship",
      mode: "parallel",
      members: ["implementer", "tester"],
    });

    const brief = shareTeamBrief({
      teamRunId: run.runId,
      from: "implementer",
      to: "tester",
      type: "sync",
      content: "Endpoint is ready.",
    });

    expect(brief).toMatchObject({
      from: "implementer",
      to: "tester",
      content: "Endpoint is ready.",
    });
    expect(getTeamBriefs(run.runId)).toHaveLength(1);
    expect(events).toEqual([
      expect.objectContaining({
        type: "team.brief",
        teamRunId: run.runId,
        from: "implementer",
        to: "tester",
      }),
    ]);
  });
});
