import type { ModelConfig } from "@tnt/config-yaml";
import type { BaseLlmApi } from "@tnt/openai-adapters";
import { lastUserTask } from "../advisor/advisorPrompt.js";
import { runAdvisorReview } from "../advisor/advisorReview.js";
import {
  type AdvisorSelection,
  type AdvisorSettings,
  configuredReviewerNames,
  selectAdvisorModel,
} from "../advisor/advisorSelection.js";
import {
  deliveredNotes,
  rememberDeliveredNotes,
} from "../advisor/advisorStore.js";
import type { Tool, ToolRunContext } from "./types.js";

import { throwIfAborted } from "./abort.js";
import { createLlmApi } from "../config/index.js";
import { engineServices } from "../engine/context.js";

/**
 * The reviewer the advisor asks.
 *
 * `separate` says whether the answer came from a different model than the one
 * doing the work. A review by the session's own model is still useful - it is
 * a second pass with a reviewer's prompt - but it is not a second opinion, and
 * the tool says which one it was rather than letting the answer imply a
 * stronger reviewer than actually read the work.
 */
export type AdvisorReviewerFallback =
  NonNullable<AdvisorSelection["fallback"]> | "reviewer-unavailable";

export interface AdvisorReviewer {
  llmApi: BaseLlmApi;
  model: ModelConfig;
  /** Whether the reviewer is a different model from the session's own. */
  separate: boolean;
  /** Whether a model is configured for the advisor role. */
  configured: boolean;
  /** Where the reviewer came from. */
  source: AdvisorSelection["source"];
  /** Why a requested model was not used, when it was not. */
  fallback?: AdvisorReviewerFallback;
  /** The model name the caller asked for, when any. */
  requested?: string;
  /** The advisor mode the settings named, when they named one. */
  mode?: AdvisorSettings["mode"];
  /** The configured model names a caller can ask for, when a name was missed. */
  available?: string[];
}

interface AdvisorModelState {
  llmApi: BaseLlmApi | null;
  model: ModelConfig | null;
  assistant?: { models?: (ModelConfig | null | undefined)[] } | null;
}

export interface AdvisorReviewerOptions {
  /** The advisor section of unified settings. */
  settings?: AdvisorSettings | null;
  /** The reviewer the model doing the work named for this call. */
  agentModel?: string | null;
}

/**
 * The reviewer for this session.
 *
 * Selection follows the advisor settings: `session` always self-reviews,
 * `model` names a configured reviewer, `agent` lets the model doing the work
 * name one per call. With no mode set, a model declaring the advisor role
 * reviews, otherwise the session's own model does. A named model that is not
 * configured falls back to the session model, which the result states plainly.
 */
export function resolveAdvisorReviewer(
  state: AdvisorModelState | null | undefined,
  options: AdvisorReviewerOptions = {},
): AdvisorReviewer | null {
  if (!state) return null;

  const selection = selectAdvisorModel({
    sessionModel: state.model,
    configuredModels: state.assistant?.models ?? [],
    settings: options.settings,
    agentModel: options.agentModel,
  });
  if (!selection) return null;
  const failedToBuild = selection.separate;
  const fallback: AdvisorReviewerFallback | undefined = failedToBuild
    ? "reviewer-unavailable"
    : selection.fallback;
  const requested = failedToBuild
    ? selection.model.name || selection.model.model
    : selection.requested;
  const available = fallback
    ? configuredReviewerNames(state.assistant?.models)
    : undefined;

  if (selection.separate) {
    const llmApi = createLlmApi(selection.model);
    if (llmApi) {
      return {
        llmApi,
        model: selection.model,
        separate: true,
        configured: selection.source !== "session",
        source: selection.source,
        ...(selection.fallback ? { fallback: selection.fallback } : {}),
        ...(selection.requested ? { requested: selection.requested } : {}),
        ...(options.settings?.mode ? { mode: options.settings.mode } : {}),
      };
    }
  }

  if (state.llmApi && state.model) {
    return {
      llmApi: state.llmApi,
      model: state.model,
      separate: false,
      configured: !failedToBuild && selection.source !== "session" && !fallback,
      ...(fallback
        ? { source: "session" as const, fallback }
        : { source: selection.source }),
      ...(requested ? { requested } : {}),
      ...(available ? { available } : {}),
      ...(options.settings?.mode ? { mode: options.settings.mode } : {}),
    };
  }
  return null;
}

const NO_REVIEWER =
  "The advisor did not run: no reviewer model is available in this session.";
const NO_USABLE_REVIEW =
  "The advisor did not return a usable review. Carry on without it.";

function fallbackNotice(reviewer: AdvisorReviewer): string | null {
  const names = reviewer.available ?? [];
  const list =
    names.length > 0
      ? ` Configured models: ${names.join(", ")}.`
      : " No models are configured.";
  if (reviewer.fallback === "agent-model-missing") {
    return reviewer.requested
      ? `The model the advisor call named (${reviewer.requested}) is not configured, so the session model reviewed this work instead.${list}`
      : `The advisor call named no configured model, so the session model reviewed this work instead.${list}`;
  }
  if (reviewer.fallback === "model-missing") {
    return reviewer.requested
      ? `The reviewer model set in settings (${reviewer.requested}) is not configured, so the session model reviewed this work instead.${list}`
      : `No reviewer model is named in settings, so the session model reviewed this work instead.${list}`;
  }
  if (reviewer.fallback === "reviewer-unavailable") {
    return reviewer.requested
      ? `The configured reviewer model (${reviewer.requested}) could not be initialized, so the session model reviewed this work instead.${list}`
      : `The configured reviewer model could not be initialized, so the session model reviewed this work instead.${list}`;
  }
  return null;
}

/** The provenance line after a review, or null for a second model. */
function selfReviewNotice(reviewer: AdvisorReviewer): string | null {
  const fallback = fallbackNotice(reviewer);
  if (fallback) return `\n\n(${fallback})`;
  if (reviewer.separate) return null;
  if (reviewer.mode === "session") {
    return "\n\n(The advisor is set to follow the session model, so this review came from the session model itself.)";
  }
  if (reviewer.mode === "model" || reviewer.mode === "agent") {
    return "\n\n(The chosen reviewer is the session model, so this review came from the session model itself.)";
  }
  return "\n\n(No second model was configured for the advisor role, so this review came from the session model itself.)";
}

/** The result when a reviewer found nothing worth flagging. */
function nothingToSay(reviewer: AdvisorReviewer): string {
  if (reviewer.separate) {
    return "The reviewer found nothing worth flagging.";
  }
  const fallback = fallbackNotice(reviewer);
  if (fallback) return `${fallback} It found nothing worth flagging.`;
  if (reviewer.mode === "session") {
    return "The advisor is set to follow the session model, so the session model reviewed its own work and found nothing worth flagging.";
  }
  if (reviewer.mode === "model" || reviewer.mode === "agent") {
    return "The chosen reviewer is the session model, so the session model reviewed its own work and found nothing worth flagging.";
  }
  return reviewer.configured
    ? "The advisor role points at the session's own model, so the session model reviewed its own work and found nothing worth flagging. Configure a different model with roles: [advisor] for a second opinion."
    : "No advisor model is configured, so the session model reviewed its own work and found nothing worth flagging. Configure a model with roles: [advisor] for a second opinion.";
}

export const advisorTool: Tool = {
  name: "Advisor",
  displayName: "Advisor",
  description:
    "Ask a reviewer model to read the conversation so far and tell you what it sees: a wrong code path, a missing constraint, a check that was claimed but never run, or an approach worth changing before it is finished. Use it before you call the work done, and before you commit to a direction you have not verified. The reviewer cannot change anything; its answer is advice to weigh, not orders. An empty answer means the reviewer found nothing worth saying, not that it failed.",
  readonly: true,
  isBuiltIn: true,
  interruptible: "signal",
  parameters: {
    type: "object",
    properties: {
      focus: {
        type: "string",
        description:
          "What to look at, in your own words. Optional: without it the reviewer reads the whole conversation and picks what matters.",
      },
      model: {
        type: "string",
        description:
          "The reviewer model to use by its configured name. Optional and only used when the advisor settings let this agent pick the reviewer; an unknown name falls back to the session model and the result lists the configured models.",
      },
    },
  },
  run: async (
    args: { focus?: string; model?: string },
    context?: ToolRunContext,
  ): Promise<string> => {
    const engine = engineServices();
    const settings = engine.advisorSettings?.();
    const reviewer = resolveAdvisorReviewer(engine.model.getState(), {
      settings,
      agentModel: args?.model,
    });
    if (!reviewer) {
      return NO_REVIEWER;
    }

    const history = engine.chatHistory.getHistory();
    const focus = args?.focus?.trim();
    const task = focus || lastUserTask(history);
    const sessionId = engine.session?.sessionId;

    const result = await runAdvisorReview({
      llmApi: reviewer.llmApi,
      model: reviewer.model.model,
      history,
      ...(task ? { task } : {}),
      delivered: deliveredNotes(sessionId),
      ...(context?.signal ? { signal: context.signal } : {}),
    });
    // A review cancelled by the turn's interrupt must cancel the tool call,
    // not come back as a normal "no usable review" result.
    throwIfAborted(context?.signal);

    if (result.reason === "unavailable" || result.reason === "noUsableAnswer") {
      return NO_USABLE_REVIEW;
    }
    if (result.notes.length === 0) {
      return nothingToSay(reviewer);
    }

    rememberDeliveredNotes(sessionId, result.notes);
    return `${result.text}${selfReviewNotice(reviewer) ?? ""}`;
  },
};
