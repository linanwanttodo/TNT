import { t } from "core/i18n/index.js";
import type { TeamRunMode } from "core/index.js";
import {
  linkedAbortController,
  type Tool,
  type ToolRunContext,
} from "core/tools/types.js";
import { workspaceRoot as currentWorkspaceRoot } from "core/util/workspaceScope.js";

import { services } from "../services/index.js";
import { serviceContainer } from "../services/ServiceContainer.js";
import type { ModelServiceState } from "../services/types.js";
import { SERVICE_NAMES } from "../services/types.js";
import {
  beginTeamRun,
  finishTeamRun,
  getSessionActiveTeam,
  MAX_TEAM_RUN_MEMBERS,
  runInTeamRunScope,
} from "../session/index.js";
import { buildTeamWorkflowGraph } from "../session/teamWorkflow.js";
import { TEAM_RUN_MAX_SUBAGENT_DEPTH } from "../subagent/depth.js";
import { executeSubAgent } from "../subagent/executor.js";
import { SUMMON_TEAM_TOOL_META } from "../subagent/index.js";
import {
  formatSubagentToolResult,
  noteVerificationOutcome,
} from "../subagent/report.js";
import { parseVerdict } from "../subagent/verdict.js";
import {
  loadTeams,
  type TeamDefinition,
  type TeamMember,
} from "../team/loader.js";
import { hostWorkflowDispatch } from "../workflow/host.js";
import { startWorkflowRun } from "../workflow/runs.js";
import {
  buildTeamWorkflow,
  isLegacyTeamDispatch,
  teamWorkflowLimits,
} from "../workflow/teamScript.js";

import { resolveAgentState } from "./subagent.js";

const RUN_MODES: readonly TeamRunMode[] = ["auto", "parallel", "serial"];

export interface LeadBriefOptions {
  mode?: TeamRunMode;
  /** The members this run may dispatch; defaults to every non-lead member. */
  members?: readonly TeamMember[];
}

function modeInstruction(mode: TeamRunMode): string {
  switch (mode) {
    case "serial":
      return "Run strategy: serial. Dispatch these members one at a time, in the order listed: do not start a member until the previous member has finished. Declare each member's files scope.";
    case "parallel":
      return "Run strategy: parallel. Dispatch these members together in one batch, one Subagent call per member. Declare each member's files scope so calls with non-overlapping scopes run together; overlapping scopes are serialized.";
    case "auto":
    default:
      return "Run strategy: auto. Decide the order yourself: dispatch independent members together and dependent members in sequence. Declare each member's files scope so the planner can run non-overlapping work together.";
  }
}

/**
 * The brief the lead receives. It carries the goal, the roster the lead is
 * expected to dispatch from, and the strategy the main agent chose, because the
 * lead's own prompt describes its role but not which members this run may use.
 * Descriptions are the roster file's, so a changed roster changes the brief
 * without changing any cached tool schema.
 */
export function composeLeadBrief(
  team: TeamDefinition,
  goal: string,
  options: LeadBriefOptions = {},
): string {
  const scoped =
    options.members ??
    team.members.filter((member) => member.name !== team.lead?.name);
  const allNonLead = team.members.filter(
    (member) => member.name !== team.lead?.name,
  );
  const narrowed = scoped.length < allNonLead.length;

  const roster = scoped
    .map((member) => `- ${member.name}: ${member.description}`)
    .join("\n");

  return [
    `You are the lead of the ${team.name} team.`,
    team.lead?.description ? `Your role: ${team.lead.description}` : "",
    goal.trim()
      ? `Goal from the main agent:\n${goal.trim()}`
      : "Work from the user's request as described in the conversation; the main agent did not set a separate goal.",
    `Team members in scope for this run (dispatch these with the Subagent tool, by name):\n${roster}`,
    narrowed
      ? "Only these members are in scope for this run; do not dispatch other members."
      : "",
    modeInstruction(options.mode ?? "auto"),
    "Plan the work, dispatch the members the plan needs, and report back with the result: what was done, what verification found, and what still needs a decision. The main agent receives your report.",
  ]
    .filter(Boolean)
    .join("\n\n");
}

function failure(message: string): string {
  return formatSubagentToolResult({ success: false, response: message });
}

/**
 * A roster is chosen by an explicit name, then the active roster, then the
 * only loaded one. No /team activation is a precondition: dispatch is the main
 * agent's decision, and requiring a separate user command made the capability
 * undiscoverable. Several rosters with none active is the only ambiguous case.
 */
function resolveRoster(requested?: string): {
  team?: TeamDefinition;
  available: string[];
} {
  const teams = loadTeams(currentWorkspaceRoot());
  const available = teams.map((team) => team.name);
  const name = requested?.trim() || getSessionActiveTeam();
  const team = name
    ? teams.find((candidate) => candidate.name === name)
    : teams.length === 1
      ? teams[0]
      : undefined;
  return { team, available };
}

function parseRunMode(raw: unknown): TeamRunMode | undefined {
  if (raw === undefined || raw === null || raw === "") {
    return "auto";
  }
  return RUN_MODES.includes(raw as TeamRunMode)
    ? (raw as TeamRunMode)
    : undefined;
}

type MemberSelection = { members: TeamMember[] } | { error: string };

/**
 * Resolve the requested member names against the roster.
 *
 * Names are kept in the order the caller gave them because serial mode runs
 * "in order". A name that is not a dispatchable member is an error rather than
 * a silent skip: the caller asked for work that cannot happen.
 */
function selectMembers(
  team: TeamDefinition,
  rawMembers: unknown,
): MemberSelection {
  const nonLead = team.members.filter(
    (member) => member.name !== team.lead?.name,
  );

  if (rawMembers === undefined || rawMembers === null) {
    if (nonLead.length === 0) {
      return { error: t("tools.summonTeamNoMembers", { team: team.name }) };
    }
    if (nonLead.length > MAX_TEAM_RUN_MEMBERS) {
      return {
        error: t("tools.summonTeamTooManyMembers", {
          count: nonLead.length,
          max: MAX_TEAM_RUN_MEMBERS,
        }),
      };
    }
    return { members: nonLead };
  }

  if (!Array.isArray(rawMembers)) {
    return { error: t("tools.summonTeamNoMembers", { team: team.name }) };
  }

  const names: string[] = [];
  for (const value of rawMembers) {
    if (typeof value !== "string") continue;
    const name = value.trim();
    if (name && !names.includes(name)) {
      names.push(name);
    }
  }

  if (names.length === 0) {
    return { error: t("tools.summonTeamNoMembers", { team: team.name }) };
  }
  if (names.length > MAX_TEAM_RUN_MEMBERS) {
    return {
      error: t("tools.summonTeamTooManyMembers", {
        count: names.length,
        max: MAX_TEAM_RUN_MEMBERS,
      }),
    };
  }

  const members: TeamMember[] = [];
  for (const name of names) {
    const member = nonLead.find((candidate) => candidate.name === name);
    if (!member) {
      return {
        error: t("tools.summonTeamUnknownMember", {
          name,
          team: team.name,
          members:
            nonLead.map((candidate) => candidate.name).join(", ") || "none",
        }),
      };
    }
    members.push(member);
  }

  return { members };
}

interface ResolvedSummon {
  team: TeamDefinition;
  lead: TeamMember;
  members: TeamMember[];
  mode: TeamRunMode;
  goal: string;
}

/**
 * Resolve a SummonTeam call against the loaded rosters without dispatching
 * anything. Shared by `preprocess` (the confirmation preview) and `run`, so
 * the plan the user approves is the run that executes. Failures come back
 * as the same error strings the tool has always returned; `preprocess`
 * shows them in the preview instead of throwing, so the error shape the
 * model receives does not change.
 */
function resolveSummon(
  args: any,
  modelServiceState: ModelServiceState,
  legacy: boolean,
): ResolvedSummon | { error: string } {
  // The main agent decides whether a stated goal helps; with none the team
  // still runs (each member does its role's standard pass) instead of
  // refusing the dispatch.
  const goal = typeof args?.goal === "string" ? args.goal.trim() : "";

  const mode = parseRunMode(args?.mode);
  if (!mode) {
    return {
      error: t("tools.summonTeamUnknownMode", { mode: String(args?.mode) }),
    };
  }

  const requestedTeam = typeof args?.team === "string" ? args.team.trim() : "";
  const { team, available } = resolveRoster(requestedTeam);
  if (!team) {
    return {
      error: requestedTeam
        ? t("tools.summonTeamUnknownTeam", {
            name: requestedTeam,
            available: available.join(", ") || "none",
          })
        : t("tools.summonTeamNoActiveTeam", {
            available: available.join(", ") || "none",
          }),
    };
  }

  const lead = team.lead;
  if (!lead) {
    return { error: t("tools.summonTeamNoLead", { team: team.name }) };
  }

  const selection = selectMembers(team, args?.members);
  if ("error" in selection) {
    return { error: selection.error };
  }

  if (!resolveAgentState(lead.name, modelServiceState, team)) {
    return {
      error: t("tools.summonTeamUnresolvedLead", {
        name: lead.name,
        team: team.name,
      }),
    };
  }

  if (!legacy) {
    // The workflow path dispatches every selected member by name; resolve
    // them all up front so an unresolvable member fails the call before
    // any dispatch, not halfway through the fan-out. The legacy path
    // keeps its old behavior: the lead discovers member problems itself.
    for (const member of selection.members) {
      if (!resolveAgentState(member.name, modelServiceState, team)) {
        return {
          error: t("tools.summonTeamUnknownMember", {
            name: member.name,
            team: team.name,
            members:
              selection.members.map((candidate) => candidate.name).join(", ") ||
              "none",
          }),
        };
      }
    }
  }

  return { team, lead, members: selection.members, mode, goal };
}

/**
 * The confirmation preview, shown when the permission policy asks — the
 * same gate the Workflow tool uses (SummonTeam's default policy is "ask",
 * plan mode excludes it). Denial happens in the permission flow before
 * `run` is ever called, so a refused summon dispatches zero agents.
 */
function summonPlanPreview(resolved: ResolvedSummon, legacy: boolean): string {
  const limits = teamWorkflowLimits({
    mode: resolved.mode,
    memberCount: resolved.members.length,
  });
  const budgets: string[] = [];
  if (limits.budgetUsd !== undefined) {
    budgets.push(`$${limits.budgetUsd}`);
  }
  if (limits.budgetTokens !== undefined) {
    budgets.push(`${limits.budgetTokens} tokens`);
  }
  const lines = [
    t(
      legacy ? "tools.summonTeamPlanLegacyTitle" : "tools.summonTeamPlanTitle",
      { team: resolved.team.name, mode: resolved.mode },
    ),
    t("tools.summonTeamPlanMembers", {
      members: resolved.members.map((member) => member.name).join(", "),
    }),
    t("tools.summonTeamPlanLead", { lead: resolved.lead.name }),
  ];
  if (!legacy) {
    lines.push(
      t("tools.summonTeamPlanLimits", {
        concurrency: limits.concurrency ?? 8,
        maxAgents: limits.maxAgents ?? resolved.members.length + 2,
        budget: budgets.length
          ? budgets.join(", ")
          : t("tools.summonTeamPlanNoBudget"),
      }),
      t("tools.summonTeamPlanFrozen"),
    );
  }
  return lines.join("\n");
}

function beginSummonLedger(resolved: ResolvedSummon) {
  return beginTeamRun({
    team: resolved.team.name,
    goal: resolved.goal,
    mode: resolved.mode,
    members: resolved.members.map((member) => member.name),
    // Built from the roster before dispatch, so the tool row can paint
    // while the members are still running.
    workflowGraph: buildTeamWorkflowGraph({
      team: resolved.team.name,
      goal: resolved.goal,
      mode: resolved.mode,
      members: resolved.members.map((member) => ({
        name: member.name,
        description: member.description,
      })),
    }),
  });
}

/**
 * The default path: generate an orchestration script from the roster
 * (`workflow/teamScript.ts`) and run it on the core workflow runtime
 * through the existing CLI dispatch. The team-run ledger and scope are
 * kept, so member attribution, the member limiter and the tool-row graph
 * behave as before; what changes is who holds the plan (the script, not
 * the lead's context) and that member briefs/intercom no longer happen —
 * dispatch bypasses the Subagent tool, where brief injection lives.
 *
 * The return shape is unchanged for the model: the lead's report (now the
 * synthesis) in the usual subagent result envelope, verdict included.
 */
async function runWorkflowSummon(
  resolved: ResolvedSummon,
  context?: ToolRunContext,
): Promise<string> {
  const parentSessionId = services.chatHistory.getSessionId();
  if (!parentSessionId) {
    return failure(t("tools.noActiveSession"));
  }

  const plan = buildTeamWorkflow({
    team: resolved.team,
    goal: resolved.goal,
    mode: resolved.mode,
    members: resolved.members,
  });
  const run = beginSummonLedger(resolved);

  let succeeded = false;
  let record: ReturnType<typeof startWorkflowRun> | undefined;
  // The legacy path streamed the lead's output against the tool call; the
  // script path has no single stream, so report run progress instead.
  const ticker = context?.toolCallId
    ? setInterval(() => {
        try {
          services.chatHistory.addToolResult(
            context.toolCallId,
            `Team ${resolved.team.name} (${resolved.mode}): ` +
              `${record?.phases.join(" → ") || "starting"}, ` +
              `${record?.agentsStarted ?? 0} agents started`,
            "calling",
          );
        } catch {
          // Ignore errors during streaming updates
        }
      }, 2000)
    : undefined;
  ticker?.unref?.();

  try {
    const result = await runInTeamRunScope(run.runId, () => {
      record = startWorkflowRun({
        script: plan.script,
        args: plan.args,
        name: plan.name,
        limits: plan.limits,
        // Bind to the resolved roster: member names must not resolve
        // against another team that happens to share a member name.
        dispatch: hostWorkflowDispatch(resolveAgentState, resolved.team),
        signal: context?.signal,
      });
      return record.promise;
    });

    const report =
      result.status === "completed" &&
      typeof (result.result as { report?: unknown })?.report === "string"
        ? (result.result as { report: string }).report
        : undefined;
    if (report === undefined) {
      return failure(
        t("tools.summonTeamWorkflowFailed", {
          team: resolved.team.name,
          message: result.error ?? result.status,
        }),
      );
    }
    succeeded = true;
    const verdict = parseVerdict(report);
    return formatSubagentToolResult(
      { success: true, response: report, verdict },
      noteVerificationOutcome(verdict),
    );
  } catch (error: any) {
    return failure(
      t("tools.summonTeamWorkflowFailed", {
        team: resolved.team.name,
        message: error?.message ?? String(error),
      }),
    );
  } finally {
    if (ticker) {
      clearInterval(ticker);
    }
    finishTeamRun(run.runId, succeeded ? "completed" : "failed");
  }
}

/**
 * The legacy path (TNT_TEAM_LEGACY=1): dispatch the lead as an ordinary
 * subagent with a brief, and let the lead model plan and dispatch members
 * itself, member briefs and all. Kept as a compatibility escape hatch
 * while the workflow path beds in; maintained, not extended.
 *
 * The lead runs at depth 2's parent (depth 1) because a lead that cannot
 * call Subagent cannot run its team.
 */
async function runLegacySummon(
  resolved: ResolvedSummon,
  modelServiceState: ModelServiceState,
  context?: ToolRunContext,
): Promise<string> {
  const agent = resolveAgentState(
    resolved.lead.name,
    modelServiceState,
    resolved.team,
  );
  if (!agent) {
    return failure(
      t("tools.summonTeamUnresolvedLead", {
        name: resolved.lead.name,
        team: resolved.team.name,
      }),
    );
  }

  const parentSessionId = services.chatHistory.getSessionId();
  if (!parentSessionId) {
    return failure(t("tools.noActiveSession"));
  }

  const run = beginSummonLedger(resolved);

  let result: Awaited<ReturnType<typeof executeSubAgent>>;
  let succeeded = false;
  try {
    result = await runInTeamRunScope(run.runId, () =>
      executeSubAgent({
        agent,
        prompt: composeLeadBrief(resolved.team, resolved.goal, {
          mode: resolved.mode,
          members: resolved.members,
        }),
        parentSessionId,
        abortController: linkedAbortController(context?.signal),
        maxDelegationDepth: TEAM_RUN_MAX_SUBAGENT_DEPTH,
        onOutputUpdate: context?.toolCallId
          ? (output: string) => {
              try {
                services.chatHistory.addToolResult(
                  context.toolCallId,
                  output,
                  "calling",
                );
              } catch {
                // Ignore errors during streaming updates
              }
            }
          : undefined,
      }),
    );
    succeeded = result.success;
  } catch (error: any) {
    return failure(
      t("tools.summonTeamFailed", {
        team: resolved.team.name,
        message: error?.message ?? String(error),
      }),
    );
  } finally {
    finishTeamRun(run.runId, succeeded ? "completed" : "failed");
  }

  if (!result.success) {
    return failure(
      result.error ||
        result.response ||
        t("tools.summonTeamFailed", {
          team: resolved.team.name,
          message: "no report",
        }),
    );
  }

  const unverifiedNudge = noteVerificationOutcome(result.verdict);
  return formatSubagentToolResult(result, unverifiedNudge);
}

/**
 * Team is the legacy orchestration surface, kept for compatibility: the
 * roster is now primarily a library of role templates that workflow
 * scripts address by name (`agent(prompt, { agentType: "<member>" })`,
 * restrictions and deniedTools included), and deterministic fan-out belongs
 * to the Workflow tool. Lead-driven dispatch and member intercom
 * (SendMessage briefs) are frozen — maintained, not extended.
 *
 * SummonTeam: the roster is a preset of role templates, and a summon is a
 * workflow run generated from it (`workflow/teamScript.ts`) — lead plans in
 * auto mode, members dispatch in parallel or serially, lead synthesizes.
 * Deterministic fan-out beyond the roster belongs to the Workflow tool,
 * where roster members are addressable as `agentType` role templates.
 * Lead-driven dispatch and member intercom (SendMessage briefs) are frozen
 * on the default path; TNT_TEAM_LEGACY=1 restores them.
 *
 * Tool name, parameters and return shape are unchanged for the model. The
 * confirmation gate matches the Workflow tool: default policy "ask" with
 * the plan in the permission preview (see `preprocess`), plan mode
 * excludes the tool, and a denial dispatches nothing.
 */
export const summonTeamTool = async (): Promise<Tool> => {
  const modelServiceState = await serviceContainer.get<ModelServiceState>(
    SERVICE_NAMES.MODEL,
  );

  return {
    ...SUMMON_TEAM_TOOL_META,
    interruptible: "self",
    description:
      SUMMON_TEAM_TOOL_META.description +
      " For deterministic multi-stage or large fan-out work, prefer the Workflow tool: roster members are available there as agentType role templates, and intermediate results stay out of your context.",

    preprocess: async (args: any) => {
      const legacy = isLegacyTeamDispatch();
      const resolved = resolveSummon(args, modelServiceState, legacy);
      return {
        args: args as Record<string, unknown>,
        preview: [
          {
            type: "text" as const,
            content:
              "error" in resolved
                ? resolved.error
                : summonPlanPreview(resolved, legacy),
          },
        ],
      };
    },

    run: async (args: any, context?: ToolRunContext) => {
      const legacy = isLegacyTeamDispatch();
      const resolved = resolveSummon(args, modelServiceState, legacy);
      if ("error" in resolved) {
        return failure(resolved.error);
      }
      return legacy
        ? runLegacySummon(resolved, modelServiceState, context)
        : runWorkflowSummon(resolved, context);
    },
  };
};
