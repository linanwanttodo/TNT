import type { ModelConfig } from "@tnt/config-yaml";
import { t } from "core/i18n/index.js";
import { loadAllPlugins } from "core/plugins/loader.js";
import { builtInAgentByName } from "core/subagent/builtInAgents.js";
import {
  linkedAbortController,
  Tool,
  ToolRunContext,
} from "core/tools/types.js";
import { logger } from "core/util/log.js";
import { workspaceRoot as currentWorkspaceRoot } from "core/util/workspaceScope.js";

import { createLlmApi } from "../config/index.js";
import {
  currentEngineSessionId,
  engineServices,
  hasEngineServices,
} from "../engine/context.js";
import { services } from "../services/index.js";
import { ModelService } from "../services/ModelService.js";
import { serviceContainer } from "../services/ServiceContainer.js";
import { ModelServiceState, SERVICE_NAMES } from "../services/types.js";
import {
  getCurrentTeamRunId,
  getCurrentTeamRunMember,
  getSessionActiveTeam,
  getSessionTeamModelOverride,
  getSessionTeamModelOverrides,
  getTeamBriefs,
} from "../session/index.js";
import {
  getSubagentPreference,
  isSubagentEnabled,
  subagentStateKey,
} from "../subagent/agentState.js";
import {
  dispatchSubAgent,
  resumeSubagentRun,
} from "../subagent/asyncExecutor.js";
import { composeSubagentBrief } from "../subagent/brief.js";
import { executeSubAgent } from "../subagent/executor.js";
import {
  generateSubagentToolDescription,
  resolveDispatchableAgent,
  type DispatchableAgent,
  getAgentNames as getSubagentNames,
} from "../subagent/get-agents.js";
import {
  LIST_SUBAGENTS_TOOL_META,
  SUBAGENT_TOOL_META,
} from "../subagent/index.js";
import {
  loadMarkdownAgents,
  markdownAgentIsEnabled,
} from "../subagent/markdownAgents.js";
import {
  formatSubagentToolResult,
  noteVerificationOutcome,
} from "../subagent/report.js";
import { loadTeams, type TeamDefinition } from "../team/loader.js";

/**
 * Agents contributed by installed plugins. Failures are swallowed because a
 * broken plugin must not break the agent listing the model depends on.
 */
function getPluginAgents(): {
  name: string;
  description?: string;
  content: string;
}[] {
  try {
    return loadAllPlugins().agents;
  } catch (error) {
    logger.warn("Failed to load plugin agents:", error);
    return [];
  }
}

/**
 * Resolve any dispatchable name to a runnable state.
 *
 * Configured agents come straight from the model service. A team member or a
 * plugin agent was listed but never dispatched: both run on the session's own
 * model, renamed, with the persona the dispatch chain resolved as their base
 * system message - the same inherit pattern ModelService uses for built-ins.
 *
 * A team member that names a model runs on that model instead. The name is
 * matched the way ModelService.findModelByName matches it (entry name or model
 * id); an unknown name logs and falls back to the session model rather than
 * failing the dispatch. The roster persona stays the base system message, and a
 * configured agent of the same name still shadows the member entirely.
 *
 * Priority for a team member: a session assignment made by AssignTeamModel
 * wins over the roster's `model` field. The assignment is validated when it is
 * written, but the configuration can change under a resumed session, so an
 * unknown assigned name falls back exactly like an unknown roster name.
 */
export function resolveAgentState(
  name: string,
  modelServiceState: ModelServiceState,
  activeTeam?: TeamDefinition,
): ModelServiceState | null {
  const configured = ModelService.getSubagentModels(modelServiceState).find(
    (agent) => agent.model.name === name,
  );
  if (configured) {
    return configured;
  }

  const dispatchable = resolveDispatchableAgent(
    name,
    modelServiceState,
    activeTeam ?? getActiveTeam(),
  );
  if (!dispatchable) {
    return null;
  }

  // A per-agent model choice made in settings beats the roster's field. Team
  // assignments already validated at write time; a markdown agent's frontmatter
  // model and a built-in/plugin override are resolved the same way, falling
  // back to the session model when the name no longer exists.
  const overrideKey =
    dispatchable.kind === "team"
      ? null
      : dispatchable.kind === "plugin"
        ? subagentStateKey("plugin", name.slice("plugin:".length))
        : dispatchable.kind === "markdown"
          ? subagentStateKey(
              "markdown",
              name,
              loadMarkdownAgents().find(
                (agent) => agent.name.toLowerCase() === name.toLowerCase(),
              )?.scope,
            )
          : subagentStateKey("builtin", name);
  const override =
    overrideKey === null
      ? getSessionTeamModelOverride(name)
      : getSubagentPreference(overrideKey).model;
  const requestedModel = override ?? dispatchable.model;
  const assigned = requestedModel
    ? ModelService.findModelByName(modelServiceState, requestedModel)
    : null;
  if (requestedModel && !assigned) {
    logger.warn(
      override
        ? `Team member ${name} is assigned unknown model "${override}": falling back to the session model`
        : `Team member ${name} asks for unknown model "${requestedModel}": falling back to the session model`,
    );
  }

  const inheritFrom = assigned?.model ?? modelServiceState.model;
  if (!inheritFrom || !dispatchable.systemMessage) {
    return null;
  }

  const model: ModelConfig = {
    ...inheritFrom,
    name,
    roles: ["subagent"],
    chatOptions: {
      ...inheritFrom.chatOptions,
      baseSystemMessage: dispatchable.systemMessage,
    },
  };
  return {
    // Inheriting the session model inherits its adapter too: a host may
    // have built that adapter from credentials the model config does not
    // carry, and rebuilding it would silently change the endpoint.
    llmApi:
      !assigned && modelServiceState.llmApi
        ? modelServiceState.llmApi
        : createLlmApi(model),
    model,
    assistant: modelServiceState.assistant,
  };
}

function getActiveTeam() {
  const activeTeamName = getSessionActiveTeam();
  return activeTeamName
    ? loadTeams(currentWorkspaceRoot()).find(
        (team) => team.name === activeTeamName,
      )
    : undefined;
}

function isolationFor(
  args: Record<string, unknown>,
  dispatchable?: DispatchableAgent | null,
): "worktree" | undefined {
  return args.isolation === "worktree" ? "worktree" : dispatchable?.isolation;
}

function shouldDispatchInBackground(
  args: Record<string, unknown>,
  dispatchable?: DispatchableAgent | null,
): boolean {
  return (
    args.run_in_background === true ||
    dispatchable?.background === true ||
    (args.run_in_background !== false && !getCurrentTeamRunId())
  );
}

export const subagentTool = async (
  hostedModelState?: ModelServiceState,
): Promise<Tool> => {
  const modelServiceState =
    hostedModelState ??
    (await serviceContainer.get<ModelServiceState>(SERVICE_NAMES.MODEL));

  return {
    ...SUBAGENT_TOOL_META,
    interruptible: "self",

    description: generateSubagentToolDescription(),

    parameters: {
      ...SUBAGENT_TOOL_META.parameters,
      properties: {
        ...SUBAGENT_TOOL_META.parameters.properties,
        subagent_name: {
          type: "string",
          description:
            "The type of specialized agent to use for this task. Call the agent listing tool to see the available agents.",
        },
      },
    },

    preprocess: async (args: any) => {
      const { description, subagent_name } = args;

      const agent = resolveAgentState(subagent_name, modelServiceState);
      if (!agent) {
        throw new Error(
          t("tools.unknownAgentTypeWithList", {
            name: subagent_name,
            agents: getSubagentNames(modelServiceState).join(", "),
          }),
        );
      }

      return {
        args,
        preview: [
          {
            type: "text",
            content: `Spawning ${agent.model?.name} to: ${description}`,
          },
        ],
      };
    },

    run: async (args: any, context?: ToolRunContext) => {
      const { description, files, prompt, subagent_name, session_id } = args;

      logger.debug("subagent args", { args, context });

      // get agent configuration
      const agent = resolveAgentState(subagent_name, modelServiceState);
      if (!agent) {
        throw new Error(t("tools.unknownAgentType", { name: subagent_name }));
      }

      const chatHistoryService = services.chatHistory;
      const parentSessionId = currentEngineSessionId();
      if (!parentSessionId) {
        throw new Error(t("tools.noActiveSession"));
      }

      // The dispatch chain already resolved what this member may not do; reuse
      // that answer so the brief states exactly the restrictions in force.
      const dispatchable = resolveDispatchableAgent(
        subagent_name,
        modelServiceState,
        getActiveTeam(),
      );
      const runtimeConfig = {
        maxTurns: dispatchable?.maxTurns,
        allowedTools: dispatchable?.allowedTools,
        permissionMode: dispatchable?.permissionMode,
        skills: dispatchable?.skills,
        isolation: isolationFor(args, dispatchable),
      };
      const teamRunId = getCurrentTeamRunMember(subagent_name)?.runId;
      const teamBriefs = teamRunId ? getTeamBriefs(teamRunId) : [];
      const teamContext = teamBriefs.length
        ? `\n\nTeam briefs available at dispatch:\n${teamBriefs
            .map((brief) => `- ${brief.from} → ${brief.to}: ${brief.content}`)
            .join("\n")}`
        : "";
      const dispatchPrompt = `${typeof prompt === "string" ? prompt : ""}${teamContext}`;
      const brief = composeSubagentBrief({
        memberName: subagent_name,
        description: typeof description === "string" ? description : undefined,
        prompt: dispatchPrompt,
        restriction: dispatchable?.restriction,
        deniedTools: dispatchable?.deniedTools,
        files: Array.isArray(files)
          ? files.filter((file): file is string => typeof file === "string")
          : undefined,
      });
      logger.debug("subagent brief", {
        agent: subagent_name,
        composed: brief.composed,
        prompt: brief.prompt,
      });

      const onOutputUpdate = context?.toolCallId
        ? (output: string) => {
            try {
              const history = hasEngineServices()
                ? engineServices().chatHistory
                : chatHistoryService;
              history.addToolResult(context.toolCallId, output, "calling");
            } catch {
              // Ignore errors during streaming updates
            }
          }
        : undefined;

      if (typeof session_id === "string" && session_id.trim()) {
        const resumed = await resumeSubagentRun(
          session_id.trim(),
          brief.prompt,
          {
            agent,
            parentSessionId,
            teamRunId,
            ...runtimeConfig,
          },
        );
        return resumed
          ? `Subagent session resumed.\nrun_id: ${resumed.runId}\nsession_id: ${resumed.sessionId}\nstatus: ${resumed.status}`
          : `Could not resume child session ${session_id}.`;
      }

      const background = shouldDispatchInBackground(args, dispatchable);
      if (background) {
        // No linked controller: a background run outlives this turn, so the
        // turn's signal must not end it. It registers under the session
        // instead, where an explicit stop (requestStop / interrupt /
        // TaskStop) can still reach it in a later turn.
        const dispatched = await dispatchSubAgent({
          agent,
          prompt: brief.prompt,
          parentSessionId,
          onOutputUpdate,
          teamRunId,
          ...runtimeConfig,
        });
        return [
          "Subagent dispatched in the background.",
          `run_id: ${dispatched.runId}`,
          `session_id: ${dispatched.sessionId}`,
          `status: ${dispatched.status}`,
          "Use TaskOutput to read the report, SendMessage to steer or resume it, and TaskStop to stop it.",
        ].join("\n");
      }

      // Execute subagent with output streaming
      const result = await executeSubAgent({
        agent,
        prompt: brief.prompt,
        parentSessionId,
        abortController: linkedAbortController(context?.signal),
        onOutputUpdate,
        ...runtimeConfig,
      });

      logger.debug("subagent result", { result });

      // A PASS nobody re-ran is a claim, not a verification: the outcome
      // feeds the unverified-streak reminder, and PASS reports carry the
      // spot-check guidance on their tail.
      const unverifiedNudge = noteVerificationOutcome(result.verdict);
      const output = formatSubagentToolResult(result, unverifiedNudge);

      // The composed brief is visible to the caller so it can see exactly what
      // instructions were sent. A structured prompt is already the caller's
      // text, so echoing it back would only duplicate context.
      return brief.composed ? `${output}\n\nBrief:\n${brief.prompt}` : output;
    },
  };
};

/**
 * Reports the agents that can be delegated to.
 *
 * Kept out of the delegation tool's description so the cached prompt prefix
 * does not change when the agent configuration does.
 */
export const listSubagentsTool = async (
  hostedModelState?: ModelServiceState,
): Promise<Tool> => {
  const modelServiceState =
    hostedModelState ??
    (await serviceContainer.get<ModelServiceState>(SERVICE_NAMES.MODEL));

  return {
    ...LIST_SUBAGENTS_TOOL_META,
    interruptible: "self",
    run: async () => {
      const agents = ModelService.getSubagentModels(modelServiceState);
      const lines = agents
        .filter(
          (agent) =>
            !builtInAgentByName(agent.model.name) ||
            isSubagentEnabled(subagentStateKey("builtin", agent.model.name)),
        )
        .map((agent) => {
          const description =
            agent.model.chatOptions?.baseSystemMessage?.trim().split("\n")[0] ??
            "no description";
          return `- ${agent.model.name}: ${description}`;
        });

      for (const agent of getPluginAgents()) {
        const firstLine = agent.content.trim().split("\n")[0] ?? "";
        lines.push(`- plugin:${agent.name}: ${agent.description ?? firstLine}`);
      }

      for (const agent of loadMarkdownAgents()) {
        if (
          lines.some((line) => line.startsWith(`- ${agent.name}:`)) ||
          !markdownAgentIsEnabled(agent)
        ) {
          continue;
        }
        const description =
          agent.description || agent.systemMessage.split("\n")[0] || "agent";
        lines.push(`- ${agent.name}: ${description}`);
      }

      const activeTeamName = getSessionActiveTeam();
      const teams = loadTeams(currentWorkspaceRoot());
      const activeTeam = activeTeamName
        ? teams.find((team) => team.name === activeTeamName)
        : undefined;
      // Rosters are listed even when none is active so the model can choose a
      // team with SummonTeam's team argument without asking the user to /team.
      const rosterLines = teams.map((team) => {
        const members = team.members
          .filter((member) => member.name !== team.lead?.name)
          .map((member) => member.name)
          .join(", ");
        const state = team.name === activeTeamName ? " (active)" : "";
        return `- ${team.name}${state}: ${team.lead?.name ?? "no lead"} leads [${members || "no members"}]`;
      });
      if (activeTeam) {
        const overrides = getSessionTeamModelOverrides();
        const sessionModelLabel =
          modelServiceState.model?.name ??
          modelServiceState.model?.model ??
          "session default";
        for (const member of activeTeam.members) {
          if (agents.some((agent) => agent.model.name === member.name)) {
            continue;
          }
          const override = overrides?.[member.name];
          const requested = override ?? member.model;
          const resolved = requested
            ? ModelService.findConfiguredModel(modelServiceState, requested)
            : null;
          const modelLabel = resolved
            ? (resolved.name ?? resolved.model)
            : requested
              ? `${sessionModelLabel} (fallback)`
              : sessionModelLabel;
          const assignment = override ? " (assigned)" : "";
          lines.push(
            `- ${member.name}: ${member.description} [model: ${modelLabel}${assignment}]`,
          );
        }
      }

      const sections =
        lines.length > 0
          ? [`Available subagents:\n${lines.join("\n")}`]
          : ["No subagents are configured."];
      if (rosterLines.length > 0) {
        sections.push(`Available teams:\n${rosterLines.join("\n")}`);
      }
      return sections.join("\n\n");
    },
  };
};
