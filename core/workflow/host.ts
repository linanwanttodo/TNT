import type { ModelConfig } from "@tnt/config-yaml";
import { t } from "../i18n/index.js";
import { workspaceRoot } from "../util/workspaceScope.js";
import type {
  WorkflowAgentOutcome,
  WorkflowAgentRequest,
  WorkflowDispatch,
  WorkflowProgressReporter,
  WorkflowToolCallInfo,
} from "./index.js";

import { createLlmApi } from "../config/index.js";
import { engineServices } from "../engine/context.js";
import { getDefaultToolPolicies } from "../permissions/defaultPolicies.js";
import { ModelService } from "../services/ModelService.js";
import type { ModelServiceState } from "../services/types.js";
import { getSessionActiveTeam } from "../session/index.js";
import { composeSubagentBrief } from "../subagent/brief.js";
import { executeSubAgent, type SubAgentResult } from "../subagent/executor.js";
import {
  getAgentNames,
  resolveDispatchableAgent,
  type DispatchableAgent,
} from "../subagent/get-agents.js";
import { WRITE_TOOL_NAMES } from "../subagent/runContext.js";
import { loadTeams, type TeamDefinition } from "../team/loader.js";

/**
 * The CLI host port for the core workflow runtime: one `agent()` call in a
 * script becomes one ordinary subagent dispatch, through the same executor
 * chain the Subagent tool uses. Depth, restrictions, permissions, session
 * persistence and usage booking are therefore the dispatch chain's, not a
 * second implementation.
 *
 * Nested workflows are impossible here by construction: the Workflow tool
 * is only offered to a run that may still delegate (`canDelegate` in
 * `tools/registry.ts`), and a workflow agent sits one depth below its
 * caller — at the delegation limit in both the plain (depth 1 of 1) and
 * team-lead (depth 2 of 2) cases — so its toolset never contains Workflow
 * (or Subagent). Its permission policies additionally turn every "ask"
 * into "exclude", and Workflow's default policy is "ask".
 */

/**
 * Resolves a dispatchable name to a runnable model state. Injected by the
 * surface that owns it (`tools/subagent.ts`) so this module does not import
 * the tools group back — the Workflow tool imports this host, and the
 * architecture ratchet forbids the mutual pair.
 */
export type ResolveAgentState = (
  name: string,
  modelServiceState: ModelServiceState,
  activeTeam?: TeamDefinition,
) => ModelServiceState | null;

export interface WorkflowDispatchDeps {
  resolveAgentState: ResolveAgentState;
  /**
   * Bind dispatch to one resolved roster: member names resolve only
   * inside this team (and it counts as the active team), so a same-named
   * member of another roster can never be substituted. Used by the
   * team-summon workflow path, which already resolved its team.
   */
  boundTeam?: TeamDefinition;
  modelServiceState: () => Promise<ModelServiceState>;
  parentSessionId: () => string | undefined;
  execute?: typeof executeSubAgent;
  teams?: () => TeamDefinition[];
  activeTeamName?: () => string | undefined;
}

interface ResolvedAgent {
  state: ModelServiceState;
  dispatchable?: DispatchableAgent | null;
  /**
   * True when the executor will re-resolve this agent itself (configured,
   * built-in, markdown, plugin, or a member of the active team) and apply
   * its restriction/deniedTools. A roster member borrowed from a team that
   * is not active is invisible to that re-resolution, so the host must
   * narrow the toolset itself.
   */
  executorResolves: boolean;
}

function findRosterTeam(
  name: string,
  teams: TeamDefinition[],
  activeTeamName: string | undefined,
): TeamDefinition | undefined {
  const active = teams.find((team) => team.name === activeTeamName);
  if (active?.members.some((member) => member.name === name)) {
    return active;
  }
  // Team rosters double as workflow role templates: any roster member is
  // addressable by name as an agentType, active team or not. The first
  // roster (project before global before built-in, as loadTeams orders
  // them) that carries the name wins.
  return teams.find((team) =>
    team.members.some((member) => member.name === name),
  );
}

function resolveAgent(
  resolveAgentState: ResolveAgentState,
  req: WorkflowAgentRequest,
  modelServiceState: ModelServiceState,
  teams: TeamDefinition[],
  activeTeamName: string | undefined,
): ResolvedAgent {
  if (!req.agentType) {
    // No role named: a general-purpose agent on the session model.
    const sessionModel = modelServiceState.model;
    if (!sessionModel) {
      throw new Error(t("workflow.noSessionModel"));
    }
    const model: ModelConfig = {
      ...sessionModel,
      name: "general-purpose",
      roles: ["subagent"],
    };
    return {
      state: {
        llmApi: createLlmApi(model),
        model,
        assistant: modelServiceState.assistant,
      },
      executorResolves: true,
    };
  }

  const team = findRosterTeam(req.agentType, teams, activeTeamName);
  const state = resolveAgentState(req.agentType, modelServiceState, team);
  if (!state) {
    const rosterNames = teams.flatMap((candidate) =>
      candidate.members.map((member) => member.name),
    );
    const known = [
      ...new Set([...getAgentNames(modelServiceState), ...rosterNames]),
    ];
    throw new Error(
      t("workflow.unknownAgentType", {
        name: req.agentType,
        agents: known.join(", ") || "none",
      }),
    );
  }
  const dispatchable = resolveDispatchableAgent(
    req.agentType,
    modelServiceState,
    team,
  );
  return {
    state,
    dispatchable,
    executorResolves:
      dispatchable?.kind !== "team" || team?.name === activeTeamName,
  };
}

/**
 * Apply an explicit `model` from the script. Unlike roster model fields —
 * which fall back to the session model when stale — a model named in the
 * script is an instruction, so an unknown name is an error, never a silent
 * substitution. The agent's persona (base system message) is kept.
 */
function applyModelOverride(
  resolved: ResolvedAgent,
  modelName: string,
  modelServiceState: ModelServiceState,
): ModelServiceState {
  const found = ModelService.findModelByName(modelServiceState, modelName);
  if (!found?.model) {
    throw new Error(t("workflow.unknownModel", { name: modelName }));
  }
  const current = resolved.state.model;
  const model: ModelConfig = {
    ...found.model,
    name: current?.name ?? found.model.name,
    roles: ["subagent"],
    chatOptions: {
      ...found.model.chatOptions,
      baseSystemMessage: current?.chatOptions?.baseSystemMessage,
    },
  };
  return {
    llmApi: createLlmApi(model),
    model,
    assistant: modelServiceState.assistant,
  };
}

/**
 * Tool allowlist that reproduces a borrowed roster member's restriction and
 * deniedTools when the executor cannot see them. Built from the built-in
 * names only, so MCP tools are also cut for such a member — narrower than
 * the roster promised, never wider.
 */
function narrowedAllowlist(
  dispatchable: DispatchableAgent,
): string[] | undefined {
  // Delegation tools never ride along: a workflow agent is at its depth
  // limit, and this allowlist must not re-grant what the gate withheld.
  const excluded = new Set<string>([
    "Workflow",
    "Subagent",
    "SummonTeam",
    "ListSubagents",
    "AssignTeamModel",
    "TaskOutput",
    "TaskStop",
    ...(dispatchable.deniedTools ?? []),
  ]);
  if (dispatchable.restriction === "readonly") {
    for (const name of [...WRITE_TOOL_NAMES, "Bash"]) excluded.add(name);
  } else if (dispatchable.restriction === "no-writes") {
    for (const name of WRITE_TOOL_NAMES) excluded.add(name);
  }
  if (excluded.size === 0) {
    return dispatchable.allowedTools
      ? [...dispatchable.allowedTools]
      : undefined;
  }
  // The default policy table names every built-in tool; it is the base the
  // exclusions cut from (MCP tools are cut too, as the module note says).
  const base =
    dispatchable.allowedTools ??
    getDefaultToolPolicies()
      .map((policy) => policy.tool)
      .filter((name) => name !== "*");
  return base.filter((name) => !excluded.has(name));
}

interface DispatchContext {
  state: ModelServiceState;
  dispatchable?: DispatchableAgent;
  executorResolves: boolean;
  parentSessionId: string;
  modelLabel?: string;
}

async function resolveDispatchContext(
  deps: WorkflowDispatchDeps,
  req: WorkflowAgentRequest,
): Promise<DispatchContext> {
  const modelServiceState = await deps.modelServiceState();
  const teams = deps.boundTeam
    ? [deps.boundTeam]
    : deps.teams
      ? deps.teams()
      : loadTeams(workspaceRoot());
  const activeTeamName = deps.boundTeam
    ? deps.boundTeam.name
    : deps.activeTeamName
      ? deps.activeTeamName()
      : getSessionActiveTeam();
  const resolved = resolveAgent(
    deps.resolveAgentState,
    req,
    modelServiceState,
    teams,
    activeTeamName,
  );
  const state = req.model
    ? applyModelOverride(resolved, req.model, modelServiceState)
    : resolved.state;
  const parentSessionId = deps.parentSessionId();
  if (!parentSessionId) {
    throw new Error(t("workflow.noActiveSession"));
  }
  return {
    state,
    dispatchable: resolved.dispatchable ?? undefined,
    executorResolves: resolved.executorResolves,
    parentSessionId,
    modelLabel: state.model?.model ?? state.model?.name,
  };
}

// The runtime validates the outcome against req.schema, so the schema
// must reach the model: without it the agent answers in prose and the
// run fails validation it never knew about.
function buildWorkflowBrief(
  req: WorkflowAgentRequest,
  dispatchable: DispatchableAgent | undefined,
): ReturnType<typeof composeSubagentBrief> {
  const prompt =
    req.schema === undefined
      ? req.prompt
      : `${req.prompt}\n\n---\nYour final answer must be a single JSON value (no prose, no markdown fences) conforming to this JSON Schema:\n${JSON.stringify(req.schema, null, 2)}`;
  return composeSubagentBrief({
    memberName: req.agentType ?? "general-purpose",
    description: req.label,
    prompt,
    restriction: dispatchable?.restriction,
    deniedTools: dispatchable?.deniedTools,
  });
}

// Live detail for the timeline: the resolved model is known before
// dispatch; tool calls and output stream in from the executor's
// history/output callbacks. Token usage is only known at settle
// (the executor reports it in the result), so none is reported live.
function createDispatchReporters(
  execute: typeof executeSubAgent,
  report: WorkflowProgressReporter,
  modelLabel: string | undefined,
  attempt: number,
): {
  toolCalls: Map<string, WorkflowToolCallInfo>;
  onOutputUpdate: (output: string) => void;
  onHistoryUpdate: (
    history: Parameters<
      NonNullable<Parameters<typeof execute>[0]["onHistoryUpdate"]>
    >[0],
  ) => void;
} {
  if (modelLabel) {
    report({ model: modelLabel });
  }
  if (attempt > 1) {
    report({ outputDelta: "\n" });
  }
  const toolCalls = new Map<string, WorkflowToolCallInfo>();
  let previousOutput = "";
  const onOutputUpdate = (output: string) => {
    const delta = output.startsWith(previousOutput)
      ? output.slice(previousOutput.length)
      : output;
    previousOutput = output;
    if (delta) {
      report({ outputDelta: delta });
    }
  };
  const onHistoryUpdate: (
    history: Parameters<
      NonNullable<Parameters<typeof execute>[0]["onHistoryUpdate"]>
    >[0],
  ) => void = (history) => {
    for (const item of history) {
      for (const state of item.toolCallStates ?? []) {
        const status: WorkflowToolCallInfo["status"] =
          state.status === "done"
            ? "completed"
            : state.status === "errored" || state.status === "canceled"
              ? "failed"
              : "running";
        const name = state.toolCall.function.name;
        const existing = toolCalls.get(state.toolCallId);
        if (!existing || existing.status !== status || existing.name !== name) {
          const call = { id: state.toolCallId, name, status };
          toolCalls.set(state.toolCallId, call);
          report({ toolCall: call });
        }
      }
    }
  };
  return { toolCalls, onOutputUpdate, onHistoryUpdate };
}

function createDispatchAbort(signal: AbortSignal): {
  abortController: AbortController;
  dispose: () => void;
} {
  const abortController = new AbortController();
  if (signal.aborted) {
    abortController.abort();
    return { abortController, dispose: () => {} };
  }
  const onAbort = () => abortController.abort();
  signal.addEventListener("abort", onAbort, { once: true });
  return {
    abortController,
    dispose: () => signal.removeEventListener("abort", onAbort),
  };
}

function resolveDispatchAllowedTools(
  context: DispatchContext,
): string[] | undefined {
  if (context.executorResolves) {
    return context.dispatchable?.allowedTools
      ? [...context.dispatchable.allowedTools]
      : undefined;
  }
  return context.dispatchable
    ? narrowedAllowlist(context.dispatchable)
    : undefined;
}

function buildDispatchError(
  result: SubAgentResult,
  modelLabel: string | undefined,
  toolCalls: Map<string, WorkflowToolCallInfo>,
): Error {
  // Carry the failed child's usage on the rejection: the core
  // runtime books `error.usage` against the budget, so a run of
  // expensive failures cannot spend past the cap uncounted.
  return Object.assign(
    new Error(result.error ?? result.response ?? t("workflow.agentFailed")),
    {
      ...(result.usage?.sessionId
        ? { sessionId: result.usage.sessionId, sessionOpenable: true }
        : {}),
      ...(modelLabel ? { model: modelLabel } : {}),
      ...(toolCalls.size > 0 ? { toolCalls: [...toolCalls.values()] } : {}),
      ...(result.usage
        ? {
            usage: {
              promptTokens: result.usage.promptTokens,
              completionTokens: result.usage.completionTokens,
              costUsd: result.usage.costUsd,
            },
          }
        : {}),
    },
  );
}

function buildDispatchOutcome(
  result: SubAgentResult,
  modelLabel: string | undefined,
  toolCalls: Map<string, WorkflowToolCallInfo>,
): WorkflowAgentOutcome {
  return {
    text: result.response,
    sessionId: result.usage?.sessionId,
    // Child sessions are persisted by the executor, so the id names a
    // session a surface can reopen.
    sessionOpenable: result.usage?.sessionId ? true : undefined,
    model: modelLabel,
    toolCalls: toolCalls.size > 0 ? [...toolCalls.values()] : undefined,
    usage: result.usage
      ? {
          promptTokens: result.usage.promptTokens,
          completionTokens: result.usage.completionTokens,
          costUsd: result.usage.costUsd,
        }
      : undefined,
  };
}

export function createWorkflowDispatch(
  deps: WorkflowDispatchDeps,
): WorkflowDispatch {
  const execute = deps.execute ?? executeSubAgent;
  return async (
    req: WorkflowAgentRequest,
    signal: AbortSignal,
    report: WorkflowProgressReporter = () => {},
  ): Promise<WorkflowAgentOutcome> => {
    if (req.isolation !== undefined && req.isolation !== "worktree") {
      throw new Error(
        t("workflow.unsupportedIsolation", { isolation: req.isolation }),
      );
    }
    const context = await resolveDispatchContext(deps, req);
    const brief = buildWorkflowBrief(req, context.dispatchable);
    const { toolCalls, onOutputUpdate, onHistoryUpdate } =
      createDispatchReporters(execute, report, context.modelLabel, req.attempt);
    const { abortController, dispose } = createDispatchAbort(signal);
    let result: SubAgentResult;
    try {
      result = await execute({
        agent: context.state,
        prompt: brief.prompt,
        parentSessionId: context.parentSessionId,
        abortController,
        maxTurns: context.dispatchable?.maxTurns,
        allowedTools: resolveDispatchAllowedTools(context),
        permissionMode: context.dispatchable?.permissionMode,
        skills: context.dispatchable?.skills,
        onOutputUpdate,
        onHistoryUpdate,
        isolation:
          req.isolation === "worktree"
            ? "worktree"
            : context.dispatchable?.isolation,
      });
    } finally {
      dispose();
    }
    if (!result.success) {
      throw buildDispatchError(result, context.modelLabel, toolCalls);
    }
    return buildDispatchOutcome(result, context.modelLabel, toolCalls);
  };
}

/** Dispatch wired to the live services, for the tool and slash commands. */
export function hostWorkflowDispatch(
  resolveAgentState: ResolveAgentState,
  boundTeam?: TeamDefinition,
): WorkflowDispatch {
  return createWorkflowDispatch({
    resolveAgentState,
    boundTeam,
    modelServiceState: async () =>
      engineServices().model.getState() as ModelServiceState,
    parentSessionId: () =>
      engineServices().chatHistory.getSessionId?.() || undefined,
  });
}
