import type { ModelConfig } from "@tnt/config-yaml";
import { t } from "../i18n/index.js";
import type { Tool, ToolRunContext } from "./types.js";

import { createLlmApi } from "../config/index.js";
import { engineServices } from "../engine/context.js";
import {
  formatPeerResult,
  normalizePeerRequest,
  runPeerExploration,
  type PeerReplicaRunner,
} from "../peer/engine.js";
import type { ModelServiceState } from "../services/types.js";
import { executeSubAgent } from "../subagent/executor.js";

import { PEER_TOOL_META } from "./peerMeta.js";

/**
 * Tools a peer replica must never hold, on top of the no-writes restriction.
 * Delegation tools would let a replica fan out its own replicas and blow the
 * budget the engine just checked; AskQuestion would block on a user who is
 * watching the main turn, not this child; SendMessage to the parent pauses
 * the child waiting for a reply nobody is routed to give. Delete and
 * NotebookEdit mutate files but sit outside the restriction's write list, so
 * they are named here. Browser can act on pages the user has open.
 */
const PEER_DENIED_TOOLS: readonly string[] = [
  "Peer",
  "Subagent",
  // Bash can write files (`echo x > f`) and Workflow can dispatch agents that
  // do, so neither belongs in a replica whose contract is read-only.
  "Bash",
  "Workflow",
  "SummonTeam",
  "AssignTeamModel",
  "ListSubagents",
  "TaskOutput",
  "TaskStop",
  "SendMessage",
  "AskQuestion",
  "Exit",
  "Delete",
  "NotebookEdit",
  "Browser",
  "Todo",
  "EnterPlanMode",
  "ExitPlanMode",
];

const PEER_SYSTEM_MESSAGE = `You are a peer replica: one of several copies of the same model exploring one question in parallel from different angles, coordinated through a shared board that carries conclusions only.

Explore with evidence. Read the workspace, search, and run read-only checks where they settle a claim; you cannot modify files and must not try. Your tool output stays in this session - the other replicas and the lead see only the conclusion you return, so put the finding, its evidence (file:line or the command and what it printed), and what remains unknown into that conclusion. Never invent a path, a line or a result you did not observe. If another replica's board conclusion is wrong, say which claim and what evidence contradicts it; agreement without evidence is worth nothing.`;

const LEAD_SYSTEM_MESSAGE = `You are the lead for a peer exploration: several replicas of the same model explored one question from different angles and posted conclusions to a shared board. You synthesize; you do not re-explore from scratch and you cannot modify files.

Weigh evidence, not votes. Where replicas agree on evidenced claims, state the consensus. Where they disagree, say which side the reported evidence favors and why. Name what none of them verified. Attribute claims to peer-1, peer-2 and so on. The main agent acts on your synthesis, so end with a concrete recommendation and the unknowns that could overturn it.`;

/**
 * A replica is the session's own model under a peer name - the same-model
 * property is the point of the mechanism, so no configured subagent model,
 * roster persona or per-agent override is consulted.
 */
function peerAgentState(
  modelServiceState: ModelServiceState,
  name: string,
  systemMessage: string,
): ModelServiceState | null {
  const inheritFrom = modelServiceState.model;
  if (!inheritFrom) {
    return null;
  }
  const model: ModelConfig = {
    ...inheritFrom,
    name,
    roles: ["subagent"],
    chatOptions: {
      ...inheritFrom.chatOptions,
      baseSystemMessage: systemMessage,
    },
  };
  return {
    llmApi: createLlmApi(model),
    model,
    assistant: modelServiceState.assistant,
  };
}

/**
 * Peer exploration for the main agent: replicas of its own model explore in
 * parallel, synchronize conclusions through the board, and the lead's
 * synthesis returns as one compact tool result.
 *
 * Replicas run through `executeSubAgent`, so depth limits, permission
 * narrowing, child-session persistence and the stop chain are the dispatch
 * chain's, not a second implementation. The parent turn's abort signal is
 * handed to the engine, which fans it out to every replica in flight.
 */
export const peerTool = async (): Promise<Tool> => {
  let modelServiceState: ModelServiceState;
  try {
    modelServiceState = engineServices().model.getState() as ModelServiceState;
  } catch {
    modelServiceState = { llmApi: null, model: null, assistant: null };
  }

  return {
    ...PEER_TOOL_META,
    interruptible: "self",

    preprocess: async (args: any) => {
      const normalized = normalizePeerRequest({
        task: typeof args?.task === "string" ? args.task : "",
        angles: Array.isArray(args?.angles) ? args.angles : undefined,
        replicas: args?.replicas,
        rounds: args?.rounds,
        maxStepsPerReplica: args?.max_steps_per_replica,
        maxTotalCalls: args?.max_total_calls,
      });
      return {
        args,
        preview: [
          {
            type: "text" as const,
            content: normalized.ok
              ? `Peer exploration: ${normalized.request.replicas} replicas x ${normalized.request.rounds} rounds + lead (${normalized.request.plannedCalls} calls)`
              : `Peer exploration refused: ${normalized.error}`,
          },
        ],
      };
    },

    run: async (args: any, context?: ToolRunContext) => {
      const normalized = normalizePeerRequest({
        task: typeof args?.task === "string" ? args.task : "",
        angles: Array.isArray(args?.angles) ? args.angles : undefined,
        replicas: args?.replicas,
        rounds: args?.rounds,
        maxStepsPerReplica: args?.max_steps_per_replica,
        maxTotalCalls: args?.max_total_calls,
      });
      if (!normalized.ok) {
        // Refused before dispatch: the model reads why and can re-plan
        // inside its budget instead of discovering the overrun afterwards.
        return `Peer exploration not run. ${normalized.error}`;
      }
      const { request } = normalized;

      const parentSessionId =
        engineServices().chatHistory.getSessionId?.() ?? "";
      if (!parentSessionId) {
        return `Peer exploration not run. ${t("tools.noActiveSession")}`;
      }
      if (!modelServiceState.model) {
        return "Peer exploration not run. No session model is configured for the replicas to copy.";
      }

      const progress: string[] = [];
      const runner: PeerReplicaRunner = async (call) => {
        const agent = peerAgentState(
          modelServiceState,
          call.role === "lead" ? "peer-lead" : `peer-${call.replica + 1}`,
          call.role === "lead" ? LEAD_SYSTEM_MESSAGE : PEER_SYSTEM_MESSAGE,
        );
        if (!agent) {
          return {
            success: false,
            response: "",
            error: "session model unavailable",
          };
        }
        // The engine's signal is the run-wide stop (parent abort or
        // deadline); each replica gets its own controller chained to it so
        // the executor's abort handling sees a controller it owns.
        const abortController = new AbortController();
        if (call.signal.aborted) {
          abortController.abort();
        } else {
          call.signal.addEventListener("abort", () => abortController.abort(), {
            once: true,
          });
        }
        const result = await executeSubAgent({
          agent,
          prompt: call.prompt,
          parentSessionId,
          abortController,
          maxTurns: call.maxSteps,
          restriction: "no-writes",
          deniedTools: PEER_DENIED_TOOLS,
        });
        return {
          success: result.success,
          response: result.response,
          error: result.error,
        };
      };

      const result = await runPeerExploration({
        request,
        runner,
        signal: context?.signal,
        onProgress: (line) => {
          progress.push(line);
          if (context?.toolCallId) {
            try {
              engineServices().chatHistory.addToolResult(
                context.toolCallId,
                progress.join("\n"),
                "calling",
              );
            } catch {
              // Streaming progress is best-effort; the result is the record.
            }
          }
        },
      });

      return formatPeerResult(result);
    },
  };
};
