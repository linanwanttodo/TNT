import { randomUUID } from "node:crypto";

import { ModelConfig } from "@tnt/config-yaml";
import type { BaseLlmApi } from "@tnt/openai-adapters";
import type { ChatHistoryItem } from "core/index.js";
import {
  resolveDynamicCompactionBudget,
  type DynamicCompactionBudget,
} from "core/util/autoCompaction.js";
import { COMPACTION_PROMPT } from "core/util/compactionPrompt.js";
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

import { compactionSettingsOverrides } from "./contextSettingsRegistry.js";
import {
  type MeasuredRequest,
  measuredInputTokens,
} from "./measuredContext.js";
import { buildSummaryRequest } from "./prefixPreservation.js";
import { compactedResultExcerptCharsForTool } from "./resultExcerptBudget.js";

/**
 * The dynamic compaction budget for a window: trigger at
 * `window - reserve` with reserve a tenth of the window clamped to
 * [16k, 64k], and a keep-recent tail of a tenth clamped to [8k, 30k] (see
 * `resolveDynamicCompactionBudget`). The configured output cap is not
 * subtracted from the trigger: it is a ceiling on one reply, not a
 * reservation, and subtracting a 64k cap from a 200k window compacted at
 * 136k - a third of the window held empty for a reply that rarely comes.
 * The request builder still clamps `max_tokens` to what actually remains.
 *
 * Operators tune the two ends without a code change through the existing
 * environment names: `TNT_COMPACT_CEILING` caps the trigger (compaction
 * fires earlier), `TNT_COMPACT_RETAIN` caps the retained tail. Unset, the
 * window alone decides.
 */
export function compactionBudgetForWindow(
  contextWindow: number,
  env: NodeJS.ProcessEnv = process.env,
): DynamicCompactionBudget {
  // Settings tune the dynamic rule (registered by config/settings when
  // it loads); ceilings only ever tighten the window-derived bounds.
  const effective = compactionSettingsOverrides();
  return resolveDynamicCompactionBudget(contextWindow, {
    reserveTokens:
      effective.reserveTokens ??
      (effective.compactRatio === undefined
        ? undefined
        : Math.round(contextWindow * (1 - effective.compactRatio))),
    keepRecentTokens:
      effective.keepRecentTokens ??
      (effective.retainRatio === undefined
        ? undefined
        : Math.round(contextWindow * effective.retainRatio)),
    ceilingTokens:
      optionalEnvNumber(env.TNT_COMPACT_CEILING) ??
      effective.compactCeilingTokens,
    retainCeilingTokens:
      optionalEnvNumber(env.TNT_COMPACT_RETAIN) ??
      effective.retainCeilingTokens,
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
  /**
   * Tokens the tool definitions occupy. The summary request is planned
   * against the same window the working request uses, tools included, so
   * they are reserved here too: a summary sized as if the tools were free
   * is a request the provider refuses for length after the history was
   * already trimmed to fit it.
   */
  toolDefinitionTokens?: number;
  /** Tool definitions to reserve summary budget for, counted here. */
  tools?: ChatCompletionTool[];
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

// Measured rather than guessed: the prompt shares the window with the history
// it is appended to, and an undercount here is a request that overflows after
// the history was already trimmed to fit.
const COMPACTION_PROMPT_TOKENS = encode(COMPACTION_PROMPT).length;

/** Tokens the prompt actually sent occupies, user instructions included. */
function promptTokenCount(prompt: string): number {
  return prompt === COMPACTION_PROMPT
    ? COMPACTION_PROMPT_TOKENS
    : encode(prompt).length;
}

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

/** A user-role turn boundary; hidden harness reminders are not user turns. */
function isUserTurnStart(item: ChatHistoryItem | undefined): boolean {
  return item?.message.role === "user" && item.hidden !== true;
}

/**
 * Start of the turn ending at `endExclusive`, or -1 when that stretch holds
 * no user message. Hidden harness reminders are user-role rows but not turn
 * starts. A cut must land on a turn boundary: retaining from an assistant or
 * tool-result row would leave a tool result whose call was summarized away,
 * which providers reject and the model cannot interpret.
 */
function findTrailingTurnStart(
  history: ChatHistoryItem[],
  endExclusive: number,
): number {
  let start = endExclusive - 1;
  while (start >= 0 && !isUserTurnStart(history[start])) {
    start--;
  }
  return start;
}

export function splitHistoryAtRetainBudget(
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
    if (turnStart < 0) {
      break;
    }
    const turnTokens = countChatHistoryTokens(
      body.slice(turnStart, start),
      model,
    );
    if (retainedTokens + turnTokens > retainTokens) {
      break;
    }
    retainedTokens += turnTokens;
    start = turnStart;
  }

  if (start === body.length) {
    // Even the newest turn alone exceeds the retain budget - a long tool
    // round, or one huge instruction. Summarizing it whole would leave the
    // compacted history as system + summary with the user's latest
    // instruction paraphrased away, and the next round would answer the
    // summary instead of the request. Keep the newest user message verbatim
    // beside the summary and summarize everything around it; the cut still
    // lands on a user row, never inside a tool result.
    const lastUserIndex = body.reduce(
      (found, item, index) => (isUserTurnStart(item) ? index : found),
      -1,
    );
    if (lastUserIndex >= 0) {
      const summaryBody = [
        ...body.slice(0, lastUserIndex),
        ...body.slice(lastUserIndex + 1),
      ];
      return {
        summaryHistory: leadingSystem
          ? [leadingSystem, ...summaryBody]
          : summaryBody,
        retainedHistory: [body[lastUserIndex]],
      };
    }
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
  while (end < history.length && !isUserTurnStart(history[end])) {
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
      // Halve the history, not the whole request: the prompt is fixed for
      // this compaction, and when it dominates the count a
      // whole-request target sits below the prompt alone, so the first
      // retry drops every turn and a second refusal has nothing left to
      // reduce.
      const promptTokens = promptTokenCount(prompt);
      const historyTokens = Math.max(0, currentTokens - promptTokens);
      const reduced = reduceSummaryHistoryToHalf(
        currentHistory,
        currentRequest,
        promptTokens + Math.floor(historyTokens / 2),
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
    toolDefinitionTokens,
    tools,
    toolResultsCompacted = false,
    summarize,
    instructions,
  } = options || {};
  const prompt = compactionPrompt(instructions);

  const contextLimit = getModelContextLimit(model);
  const historyToUse = toolResultsCompacted
    ? chatHistory
    : compactToolCallOutputs(chatHistory, undefined, {
        maxExcerptCharsForTool: (toolName) =>
          compactedResultExcerptCharsForTool(toolName, contextLimit),
      }).history;
  const maxTokens = getModelMaxTokens(model);
  const contextBudget = compactionBudgetForWindow(contextLimit);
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

  // Account for system message (if not already in history). The compaction
  // prompt is part of historyForCompaction, so it is already counted by the
  // history token count and must not be subtracted here as well.
  const systemMessageReservation = hasSystemMessageInHistory
    ? 0
    : systemMessageTokens;

  const availableForInput =
    contextLimit -
    maxTokens -
    systemMessageReservation -
    Math.max(
      0,
      toolDefinitionTokens ??
        (tools?.length ? countToolDefinitionTokens(tools) : 0),
    );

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
export interface CompactionUsage {
  inputTokens: number;
  compactAtTokens: number;
  contextLimit: number;
}

/**
 * Current input usage against the compaction trigger. Background
 * preparation keys off the same numbers the trigger decision uses, so
 * the two can never disagree about how full the window is.
 */
export function compactionUsage(params: AutoCompactParams): CompactionUsage {
  const { chatHistory, model, systemMessage, tools, measured, prefixKey } =
    params;
  const measuredTokens = measuredInputTokens(measured, {
    historyLength: chatHistory.length,
    prefixKey,
    tailTokens: measured
      ? countChatHistoryTokens(chatHistory.slice(measured.historyLength), model)
      : 0,
  });
  const inputTokens =
    measuredTokens ??
    countTotalInputTokens({ chatHistory, systemMessage, tools, model });
  const contextLimit = getModelContextLimit(model);
  const { compactAtTokens } = compactionBudgetForWindow(contextLimit);
  return { inputTokens, compactAtTokens, contextLimit };
}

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

  const { compactAtTokens, retainTokens, reserveTokens, keepRecentTokens } =
    compactionBudgetForWindow(contextLimit);
  const compactionBuffer = reserveTokens;

  const toolTokens = tools ? countToolDefinitionTokens(tools) : 0;
  const systemTokens = systemMessage ? encode(systemMessage).length : 0;
  const shouldCompact = inputTokens > compactAtTokens;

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
    keepRecentTokens,
    shouldCompact,
  });

  return shouldCompact;
}
