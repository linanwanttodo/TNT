import { randomUUID } from "node:crypto";

import { ModelConfig } from "@tnt/config-yaml";
import { BaseLlmApi } from "@tnt/openai-adapters";
import type { ChatHistoryItem } from "core/index.js";
import {
  calculateContextBudget,
  CONTEXT_POLICY_REGISTRY,
} from "core/util/contextPolicy.js";
import { compactToolCallOutputs } from "core/util/toolResultCompaction.js";
import { encode } from "gpt-tokenizer";
import { ChatCompletionTool } from "openai/resources.mjs";

import { t } from "../i18n/index.js";
import { buildTodoCarryContextItem, readTodoState } from "../tools/todo.js";
import { isContextLengthError } from "../utils/contextLength.js";
import { logger } from "../utils/logger.js";
import {
  countChatHistoryTokens,
  countToolDefinitionTokens,
  countTotalInputTokens,
  getModelContextLimit,
  getModelMaxTokens,
} from "../utils/tokenizer.js";

import {
  type MeasuredRequest,
  measuredInputTokens,
} from "./measuredContext.js";
import { buildSummaryRequest } from "./prefixPreservation.js";

/**
 * The compaction ceilings an operator can tune without a code change: a
 * smaller ceiling makes compaction fire earlier, a larger one lets the
 * working set grow (up to the ratio bound). Unset means the ratio alone
 * decides - the model's declared window is the budget, not an assumed one.
 */
function tunedContextBudget(
  contextWindow: number,
  reservedOutputTokens: number,
): ReturnType<typeof calculateContextBudget> {
  const ceiling = optionalEnvNumber(process.env.TNT_COMPACT_CEILING);
  const retain = optionalEnvNumber(process.env.TNT_COMPACT_RETAIN);
  return calculateContextBudget(contextWindow, reservedOutputTokens, {
    ...CONTEXT_POLICY_REGISTRY.default,
    ...(ceiling === undefined ? {} : { compactCeilingTokens: ceiling }),
    ...(retain === undefined ? {} : { retainCeilingTokens: retain }),
  });
}

/** Only an explicit, positive value counts; anything else leaves the bound off. */
function optionalEnvNumber(value: string | undefined): number | undefined {
  if (value === undefined || value.trim() === "") {
    return undefined;
  }
  const parsed = Number.parseInt(value, 10);
  return Number.isFinite(parsed) && parsed > 0 ? parsed : undefined;
}

export interface CompactionResult {
  compactedHistory: ChatHistoryItem[];
  compactionIndex: number;
  compactionContent: string;
  /**
   * The summary ran but did not shrink the history, so the original transcript
   * is kept instead. This is a normal outcome the caller handles as "no
   * compaction happened", not a failure: the session breaker is not charged and
   * no error is raised.
   */
  abandoned?: boolean;
}

export interface CompactionCallbacks {
  onStreamContent?: (content: string) => void;
  onStreamComplete?: () => void;
  onError?: (error: Error) => void;
}

/**
 * What the summarizer needs, and the callbacks it streams through. Declared here
 * instead of taken from the engine, because compaction is the lower layer: the
 * caller hands the function down rather than this module reaching back up, which
 * is what made the two groups import each other and forced a compaction unit
 * test to boot the service container.
 */
export interface SummaryCallbacks {
  onContent: (chunk: string) => void;
  onContentComplete: () => void;
}

export interface SummaryRequest {
  history: ChatHistoryItem[];
  model: ModelConfig;
  llmApi: BaseLlmApi;
  abortController: AbortController;
  callbacks: SummaryCallbacks;
}

export type SummarizeHistory = (request: SummaryRequest) => Promise<string>;

export interface CompactionOptions {
  callbacks?: CompactionCallbacks;
  abortController?: AbortController;
  systemMessageTokens?: number;
  toolResultsCompacted?: boolean;
  /** Required whenever the history is long enough to need a summary. */
  summarize?: SummarizeHistory;
  /**
   * User instructions for this compaction (`/compact <instructions>`),
   * appended to the summarizer prompt. Surfaces that accept the
   * argument must pass it here; accepting and dropping it would make
   * the argument a silent no-op.
   */
  instructions?: string;
}

const COMPACTION_PROMPT = `Write a handoff brief that lets a fresh assistant continue this work without rereading the conversation. This brief replaces the transcript above it, so anything you leave out is lost.

Cover these parts in order, and skip one only when it is genuinely empty:
1. Goal: what the user is trying to accomplish overall, weighted toward the latest request, including any constraints or success criteria they stated.
2. User asks: every non-tool user message in order, one line each. Keep corrections, rejections and changes of direction; quote wording that matters and do not merge two turns into one.
3. Work in progress: the task active immediately before this point. Name the files and functions, describe the exact change being attempted, and paste any unfinished snippet verbatim.
4. Pending: work the user asked for that is not finished, one bullet per item in the order raised, omitting anything they dropped. Say "None" when nothing is queued.
5. Files: every file read or changed, with its path, what changed or was learned, and the snippet that matters.
6. Decisions: choices already settled and the reasoning behind them, so they are not reopened, plus user preferences and things to avoid.
7. Errors: failures hit, what fixed them, and any correction the user gave, in their own words.
8. Resume point: the single next action when the current task has an obvious continuation, quoting the user's most recent instruction verbatim. If the task is finished, say so instead of inventing follow-up work.

Write the brief as plain text. No preamble and no closing commentary.`;

// Measured rather than guessed: the prompt shares the window with the history
// it is appended to, and an undercount here is a request that overflows after
// the history was already trimmed to fit.
const COMPACTION_PROMPT_TOKENS = encode(COMPACTION_PROMPT).length;

/**
 * The summarizer prompt for one compaction: the fixed brief structure,
 * plus the user's own instructions when they gave any
 * (`/compact <instructions>`). The structure stays authoritative —
 * instructions steer emphasis, they do not replace the handoff format
 * the next assistant relies on.
 */
function compactionPrompt(instructions?: string): string {
  const trimmed = instructions?.trim();
  if (!trimmed) {
    return COMPACTION_PROMPT;
  }
  return (
    `${COMPACTION_PROMPT}\n\n` +
    "The user gave these instructions for this compaction. Follow them " +
    "where they do not conflict with the structure above:\n" +
    trimmed
  );
}

function messageRole(item: ChatHistoryItem | undefined): string | undefined {
  return item?.message.role;
}

function findTrailingTurnStart(
  history: ChatHistoryItem[],
  endExclusive: number,
): number {
  let start = endExclusive - 1;
  while (start > 0 && messageRole(history[start]) !== "user") {
    start--;
  }
  return messageRole(history[start]) === "user" ? start : endExclusive - 1;
}

function splitHistoryAtRetainBudget(
  history: ChatHistoryItem[],
  retainTokens: number,
  model: ModelConfig,
): { summaryHistory: ChatHistoryItem[]; retainedHistory: ChatHistoryItem[] } {
  const hasLeadingSystem = messageRole(history[0]) === "system";
  const leadingSystem = hasLeadingSystem ? history[0] : undefined;
  const body = hasLeadingSystem ? history.slice(1) : history;
  const totalBodyTokens = countChatHistoryTokens(body, model);

  if (totalBodyTokens <= retainTokens) {
    return { summaryHistory: history, retainedHistory: [] };
  }

  let start = body.length;
  let retainedTokens = 0;
  while (start > 0) {
    const turnStart = findTrailingTurnStart(body, start);
    const turnTokens = countChatHistoryTokens(
      body.slice(turnStart, start),
      model,
    );
    if (retainedTokens > 0 && retainedTokens + turnTokens > retainTokens) {
      break;
    }
    if (retainedTokens === 0 && turnTokens > retainTokens) {
      break;
    }
    retainedTokens += turnTokens;
    start = turnStart;
  }

  const summaryBody = body.slice(0, start);
  return {
    summaryHistory: leadingSystem
      ? [leadingSystem, ...summaryBody]
      : summaryBody,
    retainedHistory: body.slice(start),
  };
}

export function dropOldestHistoryTurn(
  history: ChatHistoryItem[],
): ChatHistoryItem[] {
  const firstBodyIndex = messageRole(history[0]) === "system" ? 1 : 0;
  if (firstBodyIndex >= history.length) {
    return history;
  }

  // A prior compaction summary is the only surviving record of early turns.
  // Trimming it to fit a summary budget would silently erase decisions made
  // long before this compaction, so skip over those rows and drop the oldest
  // ordinary turn instead. This keeps the summary layered and reversible.
  let start = firstBodyIndex;
  while (
    start < history.length &&
    history[start].conversationSummary !== undefined
  ) {
    start++;
  }
  if (start >= history.length) {
    return history;
  }

  let end = start + 1;
  while (end < history.length && messageRole(history[end]) !== "user") {
    end++;
  }

  return [...history.slice(0, start), ...history.slice(end)];
}

interface SummaryGenerationResult {
  content: string;
  summarizedHistory: ChatHistoryItem[];
}

function reduceSummaryHistoryToHalf(
  summarizedHistory: ChatHistoryItem[],
  requestHistory: ChatHistoryItem[],
  targetTokens: number,
  model: ModelConfig,
  prompt: string,
): { summarizedHistory: ChatHistoryItem[]; requestHistory: ChatHistoryItem[] } {
  let reducedHistory = summarizedHistory;
  let reducedRequest = requestHistory;
  while (countChatHistoryTokens(reducedRequest, model) > targetTokens) {
    const nextHistory = dropOldestHistoryTurn(reducedHistory);
    if (nextHistory.length === reducedHistory.length) {
      break;
    }
    reducedHistory = nextHistory;
    reducedRequest = buildSummaryRequest(reducedHistory, prompt).history;
  }
  return { summarizedHistory: reducedHistory, requestHistory: reducedRequest };
}

async function generateCompactionSummary(
  summarizedHistory: ChatHistoryItem[],
  requestHistory: ChatHistoryItem[],
  model: ModelConfig,
  llmApi: BaseLlmApi,
  controller: AbortController,
  callbacks: CompactionCallbacks | undefined,
  summarize: SummarizeHistory,
  prompt: string,
): Promise<SummaryGenerationResult> {
  let currentHistory = summarizedHistory;
  let currentRequest = requestHistory;
  let content = "";
  const streamCallbacks: SummaryCallbacks = {
    onContent: (chunk: string) => {
      content += chunk;
      callbacks?.onStreamContent?.(chunk);
    },
    onContentComplete: () => callbacks?.onStreamComplete?.(),
  };

  for (let attempt = 0; attempt < 3; attempt++) {
    content = "";
    try {
      const response = await summarize({
        history: currentRequest,
        model,
        llmApi,
        abortController: controller,
        callbacks: streamCallbacks,
      });
      if (!content && typeof response === "string") {
        content = response;
      }
      break;
    } catch (error) {
      if (!isContextLengthError(error) || attempt === 2) {
        throw error;
      }
      const currentTokens = countChatHistoryTokens(currentRequest, model);
      const reduced = reduceSummaryHistoryToHalf(
        currentHistory,
        currentRequest,
        Math.floor(currentTokens / 2),
        model,
        prompt,
      );
      if (
        reduced.summarizedHistory.length === currentHistory.length ||
        countChatHistoryTokens(reduced.requestHistory, model) >= currentTokens
      ) {
        throw error;
      }
      currentHistory = reduced.summarizedHistory;
      currentRequest = reduced.requestHistory;
    }
  }

  if (!content.trim()) {
    throw new Error(t("compaction.summaryEmpty"));
  }
  return { content, summarizedHistory: currentHistory };
}

/**
 * Compacts a chat history into a summarized form
 * @param chatHistory The current chat history to compact
 * @param model The model configuration
 * @param llmApi The LLM API instance
 * @param options Optional configuration including callbacks, abort controller, and system message tokens
 * @returns The compacted history with compaction index
 */
export async function compactChatHistory(
  chatHistory: ChatHistoryItem[],
  model: ModelConfig,
  llmApi: BaseLlmApi,
  options?: CompactionOptions,
): Promise<CompactionResult> {
  const {
    callbacks,
    abortController,
    systemMessageTokens = 0,
    toolResultsCompacted = false,
    summarize,
    instructions,
  } = options || {};
  const prompt = compactionPrompt(instructions);

  const historyToUse = toolResultsCompacted
    ? chatHistory
    : compactToolCallOutputs(chatHistory).history;
  const contextLimit = getModelContextLimit(model);
  const maxTokens = getModelMaxTokens(model);
  const contextBudget = tunedContextBudget(contextLimit, maxTokens);
  const { summaryHistory, retainedHistory } = splitHistoryAtRetainBudget(
    historyToUse,
    contextBudget.retainTokens,
    model,
  );
  let historyToSummarize = summaryHistory;
  let historyForCompaction = buildSummaryRequest(
    historyToSummarize,
    prompt,
  ).history;

  // Check if system message is already in the history to avoid double-counting
  const hasSystemMessageInHistory = chatHistory.some(
    (item) => item.message.role === "system",
  );

  // Account for system message (if not already in history) AND compaction prompt
  const systemMessageReservation = hasSystemMessageInHistory
    ? 0
    : systemMessageTokens;

  const availableForInput =
    contextLimit -
    maxTokens -
    systemMessageReservation -
    // The prompt actually sent, instructions included: reserving only
    // the fixed prompt's tokens would overflow by the instructions.
    (prompt === COMPACTION_PROMPT
      ? COMPACTION_PROMPT_TOKENS
      : encode(prompt).length);

  while (
    countChatHistoryTokens(historyForCompaction, model) > availableForInput &&
    historyToSummarize.length > 0
  ) {
    logger.debug("Compaction history too long, pruning oldest turn", {
      tokenCount: countChatHistoryTokens(historyForCompaction, model),
      availableForInput,
      historyLength: historyToSummarize.length,
    });
    const prunedHistory = dropOldestHistoryTurn(historyToSummarize);

    if (prunedHistory.length === historyToSummarize.length) {
      logger.warn(
        "Cannot prune history further while maintaining valid conversation structure",
      );
      break;
    }

    historyToSummarize = prunedHistory;
    historyForCompaction = buildSummaryRequest(
      historyToSummarize,
      prompt,
    ).history;
  }

  if (countChatHistoryTokens(historyForCompaction, model) > availableForInput) {
    throw new Error(t("compaction.exceedsBudget"));
  }

  const controller = abortController || new AbortController();

  if (!summarize) {
    throw new Error(t("compaction.noSummarizer"));
  }

  try {
    const summary = await generateCompactionSummary(
      historyToSummarize,
      historyForCompaction,
      model,
      llmApi,
      controller,
      callbacks,
      summarize,
      prompt,
    );
    const compactionContent = summary.content;

    const systemMessage = historyToUse.find(
      (item) => item.message.role === "system",
    );
    // The todo list is replayed from the Todo results in the history, so the
    // summary has to carry the list forward or a later `Todo list` call
    // reconstructs nothing.
    const todoState = readTodoState(historyToUse);
    const todoCarry = buildTodoCarryContextItem(
      todoState.todos,
      todoState.nextId,
    );
    const compactionMessage: ChatHistoryItem = {
      message: {
        role: "assistant",
        content: compactionContent,
      },
      contextItems: todoCarry ? [todoCarry] : [],
      conversationSummary: compactionContent,
      compactionCheckpoint: {
        kind: "compact-checkpoint",
        compactionId: randomUUID(),
      },
    };

    const compactedHistory: ChatHistoryItem[] = systemMessage
      ? [systemMessage, compactionMessage, ...retainedHistory]
      : [compactionMessage, ...retainedHistory];

    const originalTokens = countChatHistoryTokens(historyToUse, model);
    const compactedTokens = countChatHistoryTokens(compactedHistory, model);
    if (compactedTokens >= originalTokens) {
      // The summary cost a model call but bought nothing. Abandoning is the
      // honest outcome: keep the original transcript, hand back what was
      // produced, and let the caller carry on without compaction rather than
      // charging the failure breaker or raising an error.
      logger.info("Summary did not shrink the history; keeping the original", {
        originalTokens,
        compactedTokens,
      });
      return {
        compactedHistory: historyToUse,
        compactionContent,
        compactionIndex: findCompactionIndex(historyToUse) ?? 0,
        abandoned: true,
      };
    }

    return {
      compactedHistory,
      compactionContent,
      compactionIndex: systemMessage ? 1 : 0,
    };
  } catch (error) {
    logger.error("Compaction failed", error);
    callbacks?.onError?.(error as Error);
    throw error;
  }
}

/**
 * Finds the compaction index in a chat history
 * @param chatHistory The chat history to search
 * @returns The index of the compaction message, or null if not found
 */
export function findCompactionIndex(
  chatHistory: ChatHistoryItem[],
): number | null {
  const compactedIndex = chatHistory.findIndex(
    (item) =>
      item.conversationSummary !== undefined ||
      item.compactionCheckpoint?.kind === "compact-checkpoint",
  );
  return compactedIndex === -1 ? null : compactedIndex;
}

/**
 * Gets the history to send to the LLM, taking compaction into account
 * @param fullHistory The complete chat history
 * @param compactionIndex The index of the compaction message, if any
 * @returns The history to send to the LLM
 */
/**
 * Prunes chat history by removing messages from the end while ensuring
 * the history ends with either an assistant message or a tool result message
 * @param chatHistory The chat history to prune
 * @returns The pruned chat history ending with assistant or tool message
 */
export function pruneLastMessage(
  chatHistory: ChatHistoryItem[],
): ChatHistoryItem[] {
  if (chatHistory.length === 0) {
    return chatHistory;
  }

  if (chatHistory.length === 1) {
    // Only one message - always return empty array
    return [];
  }

  const secondToLastIndex = chatHistory.length - 2;
  const secondToLastItem = chatHistory[secondToLastIndex];

  if (
    secondToLastItem.message.role === "assistant" &&
    (secondToLastItem.message as any).toolCalls?.length > 0
  ) {
    return chatHistory.slice(0, -2);
  } else if (secondToLastItem.message.role === "user") {
    return chatHistory.slice(0, -2);
  }

  return chatHistory.slice(0, -1);
}

export function getHistoryForLLM(
  fullHistory: ChatHistoryItem[],
  compactionIndex: number | null,
): ChatHistoryItem[] {
  if (compactionIndex === null || compactionIndex >= fullHistory.length) {
    return fullHistory;
  }

  // Include system message (if at index 0) and everything from compaction index forward
  const systemMessage =
    fullHistory[0]?.message?.role === "system" ? fullHistory[0] : null;
  const messagesFromCompaction = fullHistory.slice(compactionIndex);

  return systemMessage && compactionIndex > 0
    ? [systemMessage, ...messagesFromCompaction]
    : messagesFromCompaction;
}

/**
 * Parameters for auto-compaction check
 */
export interface AutoCompactParams {
  chatHistory: ChatHistoryItem[];
  model: ModelConfig;
  systemMessage?: string;
  tools?: ChatCompletionTool[];
  /**
   * What the provider reported for the last request this session sent, and the
   * prefix it was sent under. A measured count beats a local one, which has to
   * re-encode the entire history to guess what already happened.
   */
  measured?: MeasuredRequest;
  prefixKey?: string;
}

/**
 * Get a descriptive message for auto-compaction that shows the context limit
 * @param model The model configuration
 * @returns A descriptive message explaining why compaction is needed
 */
export function getAutoCompactMessage(model: ModelConfig): string {
  const limit = getModelContextLimit(model);
  return `Approaching context limit (${(limit / 1000).toFixed(0)}K tokens). Auto-compacting chat history...`;
}

/**
 * Check if the chat history exceeds the auto-compact threshold.
 * Accounts for system message and tool definitions in the calculation.
 * @param params Object containing chatHistory, model, optional systemMessage, and optional tools
 * @returns Whether auto-compacting should be triggered
 */
export function shouldAutoCompact(params: AutoCompactParams): boolean {
  const { chatHistory, model, systemMessage, tools, measured, prefixKey } =
    params;

  // Only the items that arrived since the measurement are counted; everything
  // before them is a number the provider already gave.
  const measuredTokens = measuredInputTokens(measured, {
    historyLength: chatHistory.length,
    prefixKey,
    tailTokens: measured
      ? countChatHistoryTokens(chatHistory.slice(measured.historyLength), model)
      : 0,
  });
  const inputTokens =
    measuredTokens ??
    countTotalInputTokens({
      chatHistory,
      systemMessage,
      tools,
      model,
    });
  const contextLimit = getModelContextLimit(model);
  const maxTokens = getModelMaxTokens(model);

  const { compactAtTokens, retainTokens } = tunedContextBudget(
    contextLimit,
    maxTokens,
  );
  const compactionBuffer = contextLimit - maxTokens - compactAtTokens;

  const toolTokens = tools ? countToolDefinitionTokens(tools) : 0;
  const systemTokens = systemMessage ? encode(systemMessage).length : 0;
  const shouldCompact = inputTokens >= compactAtTokens;

  logger.debug("Context usage check", {
    inputTokens,
    fromMeasurement: measuredTokens !== undefined,
    systemTokens,
    toolTokens,
    contextLimit,
    maxTokens,
    reservedForOutput: maxTokens,
    compactionBuffer,
    compactionThreshold: compactAtTokens,
    retainTokens,
    shouldCompact,
  });

  return shouldCompact;
}
