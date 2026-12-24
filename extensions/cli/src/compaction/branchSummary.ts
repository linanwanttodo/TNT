import type { ModelConfig } from "@tnt/config-yaml";
import type { BaseLlmApi } from "@tnt/openai-adapters";
import { t } from "core/i18n/index.js";
import type { ChatHistoryItem } from "core/index.js";
import { COMPACTION_PROMPT } from "core/util/compactionPrompt.js";

import {
  countChatHistoryTokens,
  getModelContextLimit,
  getModelMaxTokens,
} from "core/utils/tokenizer.js";

import { buildSummaryRequest } from "core/compaction/prefixPreservation.js";

import {
  dropOldestHistoryTurn,
  type SummarizeHistory,
} from "core/compaction/index.js";

/**
 * The summary of a branch the conversation left behind.
 *
 * The entries of that branch stay on disk, but once the conversation continues
 * elsewhere they are no longer sent, so whatever was learned there would be
 * lost to the model. This asks the same summarizer a compaction uses, with the
 * same brief structure, and stores the answer as an ordinary history entry at
 * the new position: it is then part of every later request like any other turn.
 */

/** Shown before the brief so the model knows what the text below describes. */
export const BRANCH_SUMMARY_PREAMBLE =
  "The user explored another branch of this session before returning here. " +
  "Summary of that branch:\n\n";

const BRANCH_SUMMARY_INTRO =
  "The conversation is moving to a different entry of the session tree. The " +
  "turns above are a branch it is leaving; that branch stays on disk but will " +
  "no longer be part of the conversation.";

export function branchSummaryPrompt(): string {
  return `${BRANCH_SUMMARY_INTRO}\n\n${COMPACTION_PROMPT}`;
}

export interface BranchSummaryRequest {
  /** The entries of the branch being left, oldest first. */
  items: readonly ChatHistoryItem[];
  model: ModelConfig;
  llmApi: BaseLlmApi;
  summarize: SummarizeHistory;
  abortController?: AbortController;
}

/**
 * The summary text for one abandoned branch.
 *
 * A branch can be longer than the summarizer's window, and the failure a
 * provider returns for that arrives after the whole request was read. The
 * oldest turns are dropped against the same budget a compaction plans with
 * instead, so a long branch costs one request, not two.
 */
export async function summarizeBranch(
  request: BranchSummaryRequest,
): Promise<string> {
  const { model, llmApi, summarize, items } = request;
  const abortController = request.abortController ?? new AbortController();
  const prompt = branchSummaryPrompt();
  const budget = getModelContextLimit(model) - getModelMaxTokens(model);

  let history = [...items];
  let summaryRequest = buildSummaryRequest(history, prompt).history;
  while (countChatHistoryTokens(summaryRequest, model) > budget) {
    const pruned = dropOldestHistoryTurn(history);
    if (pruned.length === history.length) {
      throw new Error(t("compaction.exceedsBudget"));
    }
    history = pruned;
    summaryRequest = buildSummaryRequest(history, prompt).history;
  }

  const content = await summarize({
    history: summaryRequest,
    model,
    llmApi,
    abortController,
    callbacks: {
      onContent: () => {},
      onContentComplete: () => {},
    },
  });
  if (!content.trim()) {
    throw new Error(t("compaction.summaryEmpty"));
  }
  return content;
}

/** The history entry that carries a branch summary at its new position. */
export function branchSummaryItem(content: string): ChatHistoryItem {
  return {
    message: {
      role: "assistant",
      content: `${BRANCH_SUMMARY_PREAMBLE}${content.trim()}`,
    },
    contextItems: [],
  } as ChatHistoryItem;
}

/**
 * Summarize one abandoned branch and hand back the entry that carries it.
 *
 * Compaction and the session tree both need a summary and both take the
 * summarizer as a parameter; only this module knows the prompt, so both call
 * sites get the entry from here instead of the echo of a text callback.
 */
export async function carryBranchSummary(
  request: BranchSummaryRequest,
): Promise<ChatHistoryItem> {
  return branchSummaryItem(await summarizeBranch(request));
}
