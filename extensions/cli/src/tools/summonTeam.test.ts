import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const teamsValue = vi.hoisted(() => ({
  value: [] as unknown[],
}));
const executeMock = vi.hoisted(() => vi.fn());

vi.mock("core/subagent/executor.js", () => ({
  executeSubAgent: executeMock,
}));

vi.mock("core/team/loader.js", async (importOriginal) => {
  const actual = await importOriginal<typeof import("core/team/loader.js")>();
  return { ...actual, loadTeams: vi.fn(() => teamsValue.value) };
});

import {
  ACCEPT_EDITS_MODE_POLICIES,
  getDefaultToolPolicies,
  PLAN_MODE_POLICIES,
} from "core/permissions/defaultPolicies.js";
import { services } from "../services/index.js";
import { serviceContainer } from "core/services/ServiceContainer.js";
import type { ModelServiceState } from "core/services/types.js";
import { SERVICE_NAMES } from "core/services/types.js";
import {
  clearSessionTeamModelOverride,
  clearSessionTeamRuns,
  getSessionTeamRuns,
  MAX_TEAM_RUN_MEMBERS,
  setSessionActiveTeam,
  setSessionTeamModelOverride,
} from "core/session/index.js";
import { resolveDispatchableAgent } from "core/subagent/get-agents.js";
import { DEFAULT_TEAMS } from "core/team/defaultTeams.js";
import type { TeamDefinition } from "core/team/loader.js";

import { getAllAvailableTools } from "core/tools/registry.js";
import { composeLeadBrief, summonTeamTool } from "core/tools/team.js";

const sessionModel = {
  name: "work-model",
  provider: "openai",
  model: "gpt-x",
  roles: ["chat"],
} as any;

const cheapModel = {
  name: "cheap-model",
  provider: "openai",
  model: "haiku",
  roles: ["chat"],
  chatOptions: {},
} as any;

function modelState(): ModelServiceState {
  return {
    llmApi: null,
    model: sessionModel,
    assistant: { models: [cheapModel] },
  } as unknown as ModelServiceState;
}

function devTeam(): TeamDefinition {
  return DEFAULT_TEAMS.find((team) => team.name === "dev")!;
}

function teamWithLeadModel(model: string): TeamDefinition {
  const dev = devTeam();
  return {
    ...dev,
    lead: { ...dev.lead, model },
    members: dev.members.map((member) =>
      member.name === dev.lead.name ? { ...member, model } : member,
    ),
  };
}

function parentSession(): void {
  vi.spyOn(services.chatHistory, "getSessionId").mockReturnValue(
    "parent-session-id",
  );
  vi.spyOn(services.chatHistory, "addToolResult").mockReturnValue(undefined);
}

beforeEach(() => {
  teamsValue.value = [devTeam()];
  setSessionActiveTeam("dev");
  clearSessionTeamModelOverride();
  clearSessionTeamRuns();
  executeMock.mockReset();
  // Mock dispatch for both paths: the workflow script's plan call gets a
  // schema-shaped assignment list, synthesis and the legacy lead brief get
  // the lead report, members get their own report.
  executeMock.mockImplementation(async (options: any) => {
    const name = options.agent.model.name;
    if (options.prompt.includes("Plan the work: choose only")) {
      return {
        success: true,
        response: JSON.stringify({
          assignments: [
            { member: "implementer", task: "build it" },
            { member: "tester", task: "test it" },
          ],
        }),
      };
    }
    if (
      options.prompt.includes("Member reports:") ||
      options.prompt.includes("dispatch these with the Subagent tool")
    ) {
      return { success: true, response: "lead report" };
    }
    return { success: true, response: `${name} report` };
  });
  delete process.env.TNT_TEAM_LEGACY;
  serviceContainer.registerValue(SERVICE_NAMES.MODEL, modelState() as never);
  serviceContainer.registerValue(SERVICE_NAMES.MCP, {
    connections: [],
    tools: [],
  } as never);
});

afterEach(() => {
  delete process.env.TNT_TEAM_LEGACY;
  clearSessionTeamModelOverride();
  clearSessionTeamRuns();
  setSessionActiveTeam(undefined);
  teamsValue.value = [];
  vi.restoreAllMocks();
});

describe("SummonTeam registration", () => {
  it("is offered natively with delegation, with or without an active team", async () => {
    const withTeam = (await getAllAvailableTools(false, true)).map(
      (tool) => tool.name,
    );
    expect(withTeam).toContain("SummonTeam");

    setSessionActiveTeam(undefined);
    const withoutTeam = (await getAllAvailableTools(false, true)).map(
      (tool) => tool.name,
    );
    expect(withoutTeam).toContain("SummonTeam");

    const noDelegate = (await getAllAvailableTools(false, false)).map(
      (tool) => tool.name,
    );
    expect(noDelegate).not.toContain("SummonTeam");
  });
});

describe("the lead brief", () => {
  it("carries the goal and the roster descriptions, without the lead", () => {
    const brief = composeLeadBrief(devTeam(), "ship the feature");

    expect(brief).toContain("ship the feature");
    expect(brief).toContain("You are the lead of the dev team.");
    for (const member of devTeam().members.filter((m) => !m.lead)) {
      expect(brief).toContain(`- ${member.name}: ${member.description}`);
    }
    expect(brief).not.toContain("- project-manager:");
    expect(brief).toContain("Subagent tool");
  });

  it("tells a serial lead to run the members one at a time, in order", () => {
    const brief = composeLeadBrief(devTeam(), "ship the feature", {
      mode: "serial",
    });

    expect(brief).toContain("Run strategy: serial");
    expect(brief).toContain("one at a time, in the order listed");
    expect(brief).toContain("do not start a member until the previous");
  });

  it("tells a parallel lead to dispatch non-overlapping members together", () => {
    const brief = composeLeadBrief(devTeam(), "ship the feature", {
      mode: "parallel",
    });

    expect(brief).toContain("Run strategy: parallel");
    expect(brief).toContain("together in one batch");
    expect(brief).toContain("non-overlapping scopes run together");
  });

  it("lets an auto lead decide the order", () => {
    const brief = composeLeadBrief(devTeam(), "ship the feature", {
      mode: "auto",
    });

    expect(brief).toContain("Run strategy: auto");
    expect(brief).toContain("Decide the order yourself");
  });

  it("lists only the requested members and says so", () => {
    const team = devTeam();
    const implementer = team.members.find((m) => m.name === "implementer")!;
    const brief = composeLeadBrief(team, "ship the feature", {
      members: [implementer],
    });

    expect(brief).toContain(`- implementer: ${implementer.description}`);
    expect(brief).not.toContain("- tester:");
    expect(brief).toContain("Only these members are in scope for this run");
  });
});

describe("SummonTeam", () => {
  it("runs the generated workflow: lead plans, members dispatch, lead synthesizes", async () => {
    parentSession();
    const tool = await summonTeamTool();

    const output = await tool.run({ goal: "ship the feature" });

    // Plan (lead) -> assigned members -> synthesis (lead). The lead never
    // dispatches members itself; the script structure does.
    const names = executeMock.mock.calls.map(
      (call: any[]) => call[0].agent.model.name,
    );
    expect(names[0]).toBe("project-manager");
    expect(names[names.length - 1]).toBe("project-manager");
    expect(names).toContain("implementer");
    expect(names).toContain("tester");
    expect(names).not.toContain("code-reviewer");

    const planOptions = executeMock.mock.calls[0][0];
    expect(planOptions.parentSessionId).toBe("parent-session-id");
    expect(planOptions.agent.model.chatOptions.baseSystemMessage).toContain(
      "你是 dev 团队的管理者",
    );
    expect(planOptions.prompt).toContain("ship the feature");
    expect(planOptions.prompt).toContain(
      devTeam().members.find((m) => m.name === "implementer")!.description,
    );

    // Member prompts are self-contained and state the frozen intercom.
    const memberOptions = executeMock.mock.calls.find(
      (call: any[]) => call[0].agent.model.name === "implementer",
    )![0];
    expect(memberOptions.prompt).toContain("build it");
    expect(memberOptions.prompt).toContain("cannot message the other members");
    // No brief broadcast is injected on this path.
    expect(memberOptions.prompt).not.toContain("Team briefs available");

    // The dispatched name resolves to the lead's roster restriction in the
    // same dispatch chain the Subagent tool uses.
    const dispatchable = resolveDispatchableAgent(
      planOptions.agent.model.name,
      planOptions.agent,
      devTeam(),
    );
    expect(dispatchable?.restriction).toBe("readonly");

    // Return shape unchanged: the lead's report in the usual envelope.
    expect(output).toContain("lead report");
    expect(output).toContain("status: completed");
  });

  it("parallel mode dispatches every selected member, then synthesizes", async () => {
    parentSession();
    const tool = await summonTeamTool();

    const output = await tool.run({
      goal: "ship the feature",
      mode: "parallel",
      members: ["tester", "implementer", "code-reviewer"],
    });

    const names = executeMock.mock.calls.map(
      (call: any[]) => call[0].agent.model.name,
    );
    expect(names.slice(0, 3).sort()).toEqual([
      "code-reviewer",
      "implementer",
      "tester",
    ]);
    expect(names[3]).toBe("project-manager");
    const synthesis = executeMock.mock.calls[3][0];
    expect(synthesis.prompt).toContain("tester report");
    expect(synthesis.prompt).toContain("code-reviewer report");
    expect(output).toContain("lead report");
  });

  it("runs the lead on the roster's model", async () => {
    parentSession();
    teamsValue.value = [teamWithLeadModel("cheap-model")];
    const tool = await summonTeamTool();

    await tool.run({ goal: "ship the feature" });

    const options = executeMock.mock.calls[0][0];
    expect(options.agent.model.model).toBe("haiku");
    expect(options.agent.model.name).toBe("project-manager");
  });

  it("runs the lead on a model the main agent assigned", async () => {
    parentSession();
    setSessionTeamModelOverride("project-manager", "cheap-model");
    const tool = await summonTeamTool();

    await tool.run({ goal: "ship the feature" });

    const options = executeMock.mock.calls[0][0];
    expect(options.agent.model.model).toBe("haiku");
    expect(options.agent.model.chatOptions.baseSystemMessage).toContain(
      "你是 dev 团队的管理者",
    );
  });

  it("streams the lead's output against the tool call (legacy path)", async () => {
    process.env.TNT_TEAM_LEGACY = "1";
    parentSession();
    const tool = await summonTeamTool();

    await tool.run(
      { goal: "ship the feature" },
      { toolCallId: "call-1", parallelToolCallCount: 1 },
    );

    const options = executeMock.mock.calls[0][0];
    options.onOutputUpdate("partial");
    expect(services.chatHistory.addToolResult).toHaveBeenCalledWith(
      "call-1",
      "partial",
      "calling",
    );
  });

  it("defaults to auto over every non-lead member and opens the ledger", async () => {
    parentSession();
    const tool = await summonTeamTool();

    await tool.run({ goal: "ship the feature" });

    // Auto: the plan prompt scopes every non-lead member; the lead's plan
    // decides the dispatched subset.
    const planOptions = executeMock.mock.calls[0][0];
    expect(planOptions.prompt).toContain("- code-reviewer:");

    const [run] = getSessionTeamRuns();
    expect(run).toMatchObject({
      team: "dev",
      goal: "ship the feature",
      mode: "auto",
      status: "completed",
    });
    expect(run.members.map((member) => member.name)).toEqual(
      devTeam()
        .members.filter((member) => !member.lead)
        .map((member) => member.name),
    );
  });

  it("serial mode runs members in order, chaining reports, and opens the ledger", async () => {
    parentSession();
    const tool = await summonTeamTool();

    await tool.run({
      goal: "ship the feature",
      mode: "serial",
      members: ["tester", "implementer"],
    });

    const names = executeMock.mock.calls.map(
      (call: any[]) => call[0].agent.model.name,
    );
    expect(names).toEqual(["tester", "implementer", "project-manager"]);
    // The second member is handed the first member's report explicitly —
    // the structured replacement for brief broadcasts.
    expect(executeMock.mock.calls[1][0].prompt).toContain("tester report");
    expect(executeMock.mock.calls[0][0].prompt).not.toContain("code-reviewer");

    const [run] = getSessionTeamRuns();
    expect(run.mode).toBe("serial");
    expect(run.members.map((member) => member.name)).toEqual([
      "tester",
      "implementer",
    ]);
  });

  it("marks the ledger run failed when the lead fails", async () => {
    parentSession();
    executeMock.mockResolvedValue({
      success: false,
      response: "",
      error: "lead stopped",
    });
    const tool = await summonTeamTool();

    await tool.run({ goal: "ship the feature" });

    expect(getSessionTeamRuns()[0].status).toBe("failed");
  });

  it("rejects an unknown member before dispatching", async () => {
    parentSession();
    const tool = await summonTeamTool();

    const output = await tool.run({
      goal: "ship the feature",
      members: ["no-such-member"],
    });

    expect(output).toContain("not a dispatchable member");
    expect(executeMock).not.toHaveBeenCalled();
    expect(getSessionTeamRuns()).toEqual([]);
  });

  it("rejects more members than one run may dispatch", async () => {
    parentSession();
    const tool = await summonTeamTool();
    const tooMany = Array.from(
      { length: MAX_TEAM_RUN_MEMBERS + 1 },
      (_, index) => `member-${index}`,
    );

    const output = await tool.run({
      goal: "ship the feature",
      members: tooMany,
    });

    expect(output).toContain(`at most ${MAX_TEAM_RUN_MEMBERS}`);
    expect(executeMock).not.toHaveBeenCalled();
    expect(getSessionTeamRuns()).toEqual([]);
  });

  it("rejects an unknown mode before dispatching", async () => {
    parentSession();
    const tool = await summonTeamTool();

    const output = await tool.run({
      goal: "ship the feature",
      mode: "everyone-at-once",
    });

    expect(output).toContain("Unknown run mode");
    expect(executeMock).not.toHaveBeenCalled();
  });
});

describe("SummonTeam failures", () => {
  it("lists rosters when several exist and none can be chosen", async () => {
    setSessionActiveTeam(undefined);
    teamsValue.value = [
      devTeam(),
      { ...devTeam(), name: "sec", members: devTeam().members },
    ];
    parentSession();
    const tool = await summonTeamTool();

    const output = await tool.run({ goal: "ship the feature" });

    expect(output).toContain("No roster could be chosen");
    expect(output).toContain("dev");
    expect(output).toContain("sec");
    expect(output).toContain("status: failed");
    expect(executeMock).not.toHaveBeenCalled();
  });

  it("names the requested roster without a prior /team activation", async () => {
    setSessionActiveTeam(undefined);
    parentSession();
    const tool = await summonTeamTool();

    const output = await tool.run({ team: "dev", goal: "ship the feature" });

    expect(output).not.toContain("status: failed");
    // Plan + two assigned members + synthesis.
    expect(executeMock).toHaveBeenCalledTimes(4);
  });

  it("runs with no stated goal when the main agent decides not to set one", async () => {
    parentSession();
    const tool = await summonTeamTool();

    const output = await tool.run({});

    expect(output).not.toContain("needs a goal");
    expect(output).not.toContain("status: failed");
    expect(executeMock).toHaveBeenCalledTimes(4);
  });

  it("returns a clear failure when the active team has no lead", async () => {
    const broken = {
      name: "broken",
      members: devTeam().members.map((member) => ({
        ...member,
        lead: false,
      })),
    };
    teamsValue.value = [broken];
    setSessionActiveTeam("broken");
    parentSession();
    const tool = await summonTeamTool();

    const output = await tool.run({ goal: "ship the feature" });

    expect(output).toContain("Team broken has no lead");
    expect(output).toContain("status: failed");
    expect(executeMock).not.toHaveBeenCalled();
  });

  it("returns the dispatch failure instead of throwing", async () => {
    parentSession();
    executeMock.mockRejectedValue(new Error("model exploded"));
    const tool = await summonTeamTool();

    const output = await tool.run({ goal: "ship the feature" });

    expect(output).toContain("model exploded");
    expect(output).toContain("status: failed");
  });

  it("reports a failed lead run as failed metadata", async () => {
    parentSession();
    executeMock.mockResolvedValue({
      success: false,
      response: "",
      error: "lead stopped",
    });
    const tool = await summonTeamTool();

    const output = await tool.run({ goal: "ship the feature" });

    expect(output).toContain("lead stopped");
    expect(output).toContain("status: failed");
  });
});

describe("SummonTeam confirmation gate", () => {
  it("asks like Workflow by default and in acceptEdits, excluded in plan mode", () => {
    // The permission ask is the confirmation card; denial happens in the
    // permission flow before run() is called, so a refused summon
    // dispatches zero agents. The preview below is what the ask shows.
    expect(
      getDefaultToolPolicies().find((policy) => policy.tool === "SummonTeam")
        ?.permission,
    ).toBe("ask");
    expect(
      ACCEPT_EDITS_MODE_POLICIES.find((policy) => policy.tool === "SummonTeam")
        ?.permission,
    ).toBe("ask");
    expect(
      PLAN_MODE_POLICIES.find((policy) => policy.tool === "SummonTeam")
        ?.permission,
    ).toBe("exclude");
  });

  it("previews team, mode, members and limits without dispatching", async () => {
    parentSession();
    const tool = await summonTeamTool();

    const { preview } = await tool.preprocess!({
      goal: "ship the feature",
      mode: "parallel",
      members: ["implementer", "tester"],
    });
    const text = preview?.map((entry) => entry.content).join("\n") ?? "";

    expect(text).toContain("SummonTeam: dev (parallel)");
    expect(text).toContain("implementer, tester");
    expect(text).toContain("Concurrency: 2, max agents: 4");
    expect(text).toContain("cannot message each other");
    expect(text).toContain("TNT_TEAM_LEGACY=1");
    // Preprocess is the gate's preview only: nothing has dispatched, and
    // no ledger run exists for a summon the user has not approved.
    expect(executeMock).not.toHaveBeenCalled();
    expect(getSessionTeamRuns()).toEqual([]);
  });

  it("previews the resolution error instead of throwing", async () => {
    parentSession();
    const tool = await summonTeamTool();

    const { preview } = await tool.preprocess!({
      goal: "ship the feature",
      members: ["no-such-member"],
    });
    const text = preview?.map((entry) => entry.content).join("\n") ?? "";

    expect(text).toContain("not a dispatchable member");
    expect(executeMock).not.toHaveBeenCalled();
  });

  it("states the frozen intercom and the legacy switch in its description", async () => {
    const tool = await summonTeamTool();
    expect(tool.description).toContain(
      "Members cannot message each other during the run",
    );
    expect(tool.description).toContain("TNT_TEAM_LEGACY=1");
  });
});

describe("SummonTeam legacy dispatch (TNT_TEAM_LEGACY=1)", () => {
  it("dispatches only the lead, with the old brief, at depth 2", async () => {
    process.env.TNT_TEAM_LEGACY = "1";
    parentSession();
    const tool = await summonTeamTool();

    const output = await tool.run({
      goal: "ship the feature",
      mode: "serial",
      members: ["tester", "implementer"],
    });

    expect(executeMock).toHaveBeenCalledTimes(1);
    const options = executeMock.mock.calls[0][0];
    expect(options.agent.model.name).toBe("project-manager");
    expect(options.maxDelegationDepth).toBe(2);
    expect(options.prompt).toContain("Run strategy: serial");
    expect(options.prompt.indexOf("- tester:")).toBeLessThan(
      options.prompt.indexOf("- implementer:"),
    );
    expect(output).toContain("lead report");
    expect(output).toContain("status: completed");
    expect(getSessionTeamRuns()[0]).toMatchObject({
      mode: "serial",
      status: "completed",
    });
  });

  it("previews the legacy path as legacy", async () => {
    process.env.TNT_TEAM_LEGACY = "1";
    parentSession();
    const tool = await summonTeamTool();

    const { preview } = await tool.preprocess!({ goal: "ship the feature" });
    const text = preview?.map((entry) => entry.content).join("\n") ?? "";

    expect(text).toContain("legacy lead dispatch (TNT_TEAM_LEGACY=1)");
    expect(executeMock).not.toHaveBeenCalled();
  });
});
