import {
  parseWorkflowMeta,
  runWorkflow,
  type WorkflowAgentRequest,
} from "core/workflow/index.js";
import { describe, expect, it } from "vitest";

import { DEFAULT_TEAMS } from "core/team/defaultTeams.js";
import type { TeamDefinition } from "core/team/loader.js";

import {
  buildTeamWorkflow,
  isLegacyTeamDispatch,
  teamWorkflowLimits,
} from "core/workflow/teamScript.js";

function devTeam(): TeamDefinition {
  return DEFAULT_TEAMS.find((team) => team.name === "dev")!;
}

function membersOf(team: TeamDefinition, names: string[]) {
  return names.map((name) =>
    team.members.find((member) => member.name === name)!,
  );
}

describe("buildTeamWorkflow script shape", () => {
  it("carries roster data in args, not interpolated into the script", () => {
    const team = devTeam();
    const plan = buildTeamWorkflow({
      team,
      goal: 'ship "it" `now` ${process.exit()}',
      mode: "parallel",
      members: membersOf(team, ["implementer", "tester"]),
    });

    expect(plan.name).toBe("team-dev");
    expect(plan.args).toMatchObject({
      team: "dev",
      mode: "parallel",
      lead: { name: "project-manager" },
      members: [{ name: "implementer" }, { name: "tester" }],
    });
    // The hostile goal must not appear in the source at all.
    expect(plan.script).not.toContain("process.exit");
    expect(parseWorkflowMeta(plan.script)).toMatchObject({
      name: "team-dev",
      phases: ["members", "synthesis"],
    });
    expect(plan.script).toContain("await parallel(");
    expect(plan.script).toContain('phase("synthesis")');
  });

  it("auto mode plans with the lead under a schema before dispatching", () => {
    const team = devTeam();
    const plan = buildTeamWorkflow({
      team,
      goal: "ship it",
      mode: "auto",
      members: membersOf(team, ["implementer", "tester"]),
    });

    expect(parseWorkflowMeta(plan.script)?.phases).toEqual([
      "plan",
      "members",
      "synthesis",
    ]);
    expect(plan.script).toContain('phase("plan")');
    expect(plan.script).toContain("schema:");
    expect(plan.script).toContain("assignments");
  });

  it("serial mode hands each member the previous reports, in order", () => {
    const team = devTeam();
    const plan = buildTeamWorkflow({
      team,
      goal: "ship it",
      mode: "serial",
      members: membersOf(team, ["tester", "implementer"]),
    });

    expect(plan.script).toContain("for (const assignment of assignments)");
    expect(plan.script).toContain(
      "Reports from the members who ran before you",
    );
    expect(plan.limits.concurrency).toBe(1);
  });

  it("tells members intercom is frozen and reports are the only channel", () => {
    const team = devTeam();
    const plan = buildTeamWorkflow({
      team,
      goal: "ship it",
      mode: "parallel",
      members: membersOf(team, ["implementer"]),
    });

    expect(plan.script).toContain("cannot message the other members");
  });
});

describe("teamWorkflowLimits", () => {
  it("caps concurrency at 8 and agents at members + plan + synthesis", () => {
    expect(
      teamWorkflowLimits({ mode: "parallel", memberCount: 12, env: {} }),
    ).toMatchObject({ concurrency: 8, maxAgents: 14 });
    expect(
      teamWorkflowLimits({ mode: "auto", memberCount: 3, env: {} }),
    ).toMatchObject({ concurrency: 3, maxAgents: 5 });
  });

  it("reads budget and concurrency overrides from the environment", () => {
    const limits = teamWorkflowLimits({
      mode: "parallel",
      memberCount: 12,
      env: {
        TNT_TEAM_BUDGET_USD: "2.5",
        TNT_TEAM_BUDGET_TOKENS: "100000",
        TNT_TEAM_CONCURRENCY: "4",
      },
    });
    expect(limits).toMatchObject({
      concurrency: 4,
      budgetUsd: 2.5,
      budgetTokens: 100000,
    });
    // Invalid values are ignored, never a crash or a zero cap.
    expect(
      teamWorkflowLimits({
        mode: "parallel",
        memberCount: 2,
        env: { TNT_TEAM_BUDGET_USD: "free" },
      }).budgetUsd,
    ).toBeUndefined();
  });
});

describe("isLegacyTeamDispatch", () => {
  it("defaults to the workflow path and accepts explicit opt-ins", () => {
    expect(isLegacyTeamDispatch({})).toBe(false);
    expect(isLegacyTeamDispatch({ TNT_TEAM_LEGACY: "0" })).toBe(false);
    expect(isLegacyTeamDispatch({ TNT_TEAM_LEGACY: "1" })).toBe(true);
    expect(isLegacyTeamDispatch({ TNT_TEAM_LEGACY: "true" })).toBe(true);
  });
});

describe("generated script under the core runtime (mock dispatch)", () => {
  it("parallel: dispatches every member by agentType, lead synthesizes", async () => {
    const team = devTeam();
    const plan = buildTeamWorkflow({
      team,
      goal: "ship it",
      mode: "parallel",
      members: membersOf(team, ["implementer", "tester"]),
    });
    const seen: string[] = [];
    const result = await runWorkflow({
      script: plan.script,
      args: plan.args,
      limits: plan.limits,
      dispatch: async (req: WorkflowAgentRequest) => {
        seen.push(req.agentType ?? "?");
        return {
          text:
            req.agentType === "project-manager"
              ? "synthesized report"
              : `${req.agentType} report`,
        };
      },
    });

    expect(result.status).toBe("completed");
    expect(result.result).toMatchObject({
      report: "synthesized report",
      dispatched: ["implementer", "tester"],
      failed: [],
    });
    expect(seen.sort()).toEqual(["implementer", "project-manager", "tester"]);
    expect(result.phases).toEqual(["members", "synthesis"]);
  });

  it("auto: lead plan picks a subset; unknown and duplicate picks are dropped", async () => {
    const team = devTeam();
    const plan = buildTeamWorkflow({
      team,
      goal: "ship it",
      mode: "auto",
      members: membersOf(team, ["implementer", "tester", "code-reviewer"]),
    });
    const seen: string[] = [];
    const result = await runWorkflow({
      script: plan.script,
      args: plan.args,
      limits: plan.limits,
      dispatch: async (req: WorkflowAgentRequest) => {
        seen.push(req.label ?? req.agentType ?? "?");
        if (req.label?.endsWith("(plan)")) {
          return {
            text: JSON.stringify({
              assignments: [
                { member: "tester", task: "test the change" },
                { member: "tester", task: "duplicate" },
                { member: "ghost", task: "not in scope" },
              ],
            }),
          };
        }
        if (req.label?.endsWith("(synthesis)")) {
          expect(req.prompt).toContain("tester report");
          return { text: "final" };
        }
        expect(req.prompt).toContain("test the change");
        return { text: "tester report" };
      },
    });

    expect(result.status).toBe("completed");
    expect(result.result).toMatchObject({
      report: "final",
      dispatched: ["tester"],
    });
    expect(seen).toEqual([
      "project-manager (plan)",
      "tester",
      "project-manager (synthesis)",
    ]);
  });

  it("serial: runs in order and chains reports into the next prompt", async () => {
    const team = devTeam();
    const plan = buildTeamWorkflow({
      team,
      goal: "ship it",
      mode: "serial",
      members: membersOf(team, ["implementer", "tester"]),
    });
    const order: string[] = [];
    const result = await runWorkflow({
      script: plan.script,
      args: plan.args,
      limits: plan.limits,
      dispatch: async (req: WorkflowAgentRequest) => {
        order.push(req.agentType ?? "?");
        if (req.agentType === "tester") {
          expect(req.prompt).toContain("implementer report");
        }
        return { text: `${req.agentType} report` };
      },
    });

    expect(result.status).toBe("completed");
    expect(order).toEqual(["implementer", "tester", "project-manager"]);
  });

  it("a failed member degrades synthesis instead of sinking the run", async () => {
    const team = devTeam();
    const plan = buildTeamWorkflow({
      team,
      goal: "ship it",
      mode: "parallel",
      members: membersOf(team, ["implementer", "tester"]),
    });
    const result = await runWorkflow({
      script: plan.script,
      args: plan.args,
      limits: plan.limits,
      dispatch: async (req: WorkflowAgentRequest) => {
        if (req.agentType === "tester") {
          throw new Error("tester exploded");
        }
        if (req.agentType === "project-manager") {
          expect(req.prompt).toContain("[failed:");
          return { text: "partial synthesis" };
        }
        return { text: "implementer report" };
      },
    });

    expect(result.status).toBe("completed");
    expect(result.result).toMatchObject({
      report: "partial synthesis",
      failed: ["tester"],
    });
  });

  it("all members failing fails the run with no synthesis dispatch", async () => {
    const team = devTeam();
    const plan = buildTeamWorkflow({
      team,
      goal: "ship it",
      mode: "parallel",
      members: membersOf(team, ["implementer"]),
    });
    const seen: string[] = [];
    const result = await runWorkflow({
      script: plan.script,
      args: plan.args,
      limits: plan.limits,
      dispatch: async (req: WorkflowAgentRequest) => {
        seen.push(req.agentType ?? "?");
        throw new Error("boom");
      },
    });

    expect(result.status).toBe("failed");
    expect(result.error).toContain("Every dispatched member failed");
    expect(seen).toEqual(["implementer"]);
  });
});
