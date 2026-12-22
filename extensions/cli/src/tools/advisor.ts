import type { ModelConfig } from "@tnt/config-yaml";
import type { BaseLlmApi } from "@tnt/openai-adapters";
import { findAdvisorModel, isSameModel } from "core/advisor/advisorModels.js";
import { lastUserTask } from "core/advisor/advisorPrompt.js";
import { runAdvisorReview } from "core/advisor/advisorReview.js";
import {
  deliveredNotes,
  rememberDeliveredNotes,
} from "core/advisor/advisorStore.js";

import { createLlmApi } from "../config/index.js";
import { engineServices } from "../engine/context.js";

import type { Tool, ToolRunContext } from "./types.js";

/**
 * The reviewer the advisor asks.
 *
 * `separate` says whether the answer came from a different model than the one
 * doing the work. A review by the session's own model is still useful - it is
 * a second pass with a reviewer's prompt - but it is not a second opinion, and
 * the tool says which one it was rather than letting the answer imply a
 * stronger reviewer than actually read the work.
 */
export interface AdvisorReviewer {
  llmApi: BaseLlmApi;
  model: ModelConfig;
  /** Whether the reviewer is a different model from the session's own. */
  separate: boolean;
  /** Whether a model is configured for the advisor role. */
  configured: boolean;
}

interface AdvisorModelState {
  llmApi: BaseLlmApi | null;
  model: ModelConfig | null;
  assistant?: { models?: (ModelConfig | null | undefined)[] } | null;
}

/**
 * The reviewer for this session.
 *
 * A model configured for the `advisor` role wins: that is the operator's
 * explicit choice of a stronger pair of eyes. Without one the session's own
 * model reviews its own work, which the result then states plainly.
 */
export function resolveAdvisorReviewer(
  state: AdvisorModelState | null | undefined,
): AdvisorReviewer | null {
  if (!state) return null;

  const sessionModel = state.model ?? undefined;
  const advisorModel = findAdvisorModel(state.assistant?.models ?? []);

  if (advisorModel) {
    if (isSameModel(advisorModel, sessionModel)) {
      if (state.llmApi && sessionModel) {
        return {
          llmApi: state.llmApi,
          model: sessionModel,
          separate: false,
          configured: true,
        };
      }
    } else {
      const llmApi = createLlmApi(advisorModel);
      if (llmApi) {
        return {
          llmApi,
          model: advisorModel,
          separate: true,
          configured: true,
        };
      }
    }
  }

  if (state.llmApi && sessionModel) {
    return {
      llmApi: state.llmApi,
      model: sessionModel,
      separate: false,
      configured: false,
    };
  }
  return null;
}

const NO_REVIEWER =
  "The advisor did not run: no reviewer model is available in this session.";
const NO_USABLE_REVIEW =
  "The advisor did not return a usable review. Carry on without it.";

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
    },
  },
  run: async (
    args: { focus?: string },
    context?: ToolRunContext,
  ): Promise<string> => {
    const engine = engineServices();
    const reviewer = resolveAdvisorReviewer(engine.model.getState());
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

    if (result.reason === "unavailable" || result.reason === "noUsableAnswer") {
      return NO_USABLE_REVIEW;
    }
    if (result.notes.length === 0) {
      if (reviewer.separate) {
        return "The reviewer found nothing worth flagging.";
      }
      return reviewer.configured
        ? "The advisor role points at the session's own model, so the session model reviewed its own work and found nothing worth flagging. Configure a different model with roles: [advisor] for a second opinion."
        : "No advisor model is configured, so the session model reviewed its own work and found nothing worth flagging. Configure a model with roles: [advisor] for a second opinion.";
    }

    rememberDeliveredNotes(sessionId, result.notes);
    const provenance = reviewer.separate
      ? ""
      : "\n\n(No second model was configured for the advisor role, so this review came from the session model itself.)";
    return `${result.text}${provenance}`;
  },
};
