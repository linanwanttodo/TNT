import { ModelConfig } from "@tnt/config-yaml";
import { BaseLlmApi } from "@tnt/openai-adapters";
import { t } from "../i18n/index.js";
import type { ChatHistoryItem } from "../index.js";
import { logger } from "../util/log.js";
import type { ChatCompletionTool } from "openai/resources/chat/completions.mjs";

import {
  cacheGapMs,
  isCacheCold,
  microCompactHistory,
} from "../compaction/microCompact.js";
import { engineServices } from "../engine/context.js";
import { ToolCall } from "../tools/executeToolCall.js";
import { validateContextLength } from "../utils/tokenizer.js";

import { handleAutoCompaction } from "./streamChatResponse.autoCompaction.js";
import { StreamCallbacks } from "./streamChatResponse.types.js";

export interface CompactionHelperOptions {
  model: ModelConfig;
  llmApi: BaseLlmApi;
  isCompacting: boolean;
  isHeadless: boolean;
  callbacks?: StreamCallbacks;
  systemMessage: string;
  tools?: ChatCompletionTool[];
  /**
   * Compact without waiting for the estimate to agree. Used when something
   * outside the estimate proved the history does not fit - the provider's own
   * refusal, or a tool result that pushed past the local limit.
   */
  force?: boolean;
  /** The turn's abort handle: a stop cancels the summary call too. */
  abortController?: AbortController;
}

/**
 * Result of a compaction attempt.
 *
 * `reductionRatio` is the fraction of history entries the compaction removed,
 * measured where the compaction actually happened rather than inferred later.
 * A compaction that ran but removed almost nothing still spent a summarization
 * call, so the caller needs the ratio to decide whether to keep going.
 */
export interface CompactionHelperResult {
  chatHistory: ChatHistoryItem[];
  wasCompacted: boolean;
  /**
   * Whether a summarization call actually ran. In-place tool-result trimming
   * rewrites the history too, but it spends no model call and must not count
   * against the per-turn compaction circuit.
   */
  summarized?: boolean;
  /** Fraction of history entries removed, present only when compaction ran. */
  reductionRatio?: number;
  /**
   * The summarization ran but did not shrink the history, so the original
   * transcript was kept. The caller treats this as an ordinary no-compaction
   * round: the circuit is not charged and no error is reported.
   */
  abandoned?: boolean;
}

/**
 * Fraction of history entries a compaction removed, or undefined when the
 * history did not shrink. Compared on entry counts rather than tokens because
 * this runs on every compaction and a token count would cost a tokenizer pass.
 */
function measureReduction(
  before: ChatHistoryItem[],
  after: ChatHistoryItem[],
): number | undefined {
  if (after.length >= before.length || before.length === 0) {
    return undefined;
  }
  return (before.length - after.length) / before.length;
}

/**
 * Handle pre-API auto-compaction if needed
 */
export async function handlePreApiCompaction(
  chatHistory: ChatHistoryItem[],
  options: CompactionHelperOptions,
): Promise<CompactionHelperResult> {
  const {
    model,
    llmApi,
    isCompacting,
    isHeadless,
    callbacks,
    systemMessage,
    tools,
    force,
    abortController,
  } = options;

  if (isCompacting) {
    return { chatHistory, wasCompacted: false };
  }

  // Before anything token-shaped is considered: a request that arrives after the
  // provider's cache has expired is paying full price for old tool results, so
  // their bulk goes first. It is the cheapest reduction available and it leaves the
  // conversation's shape alone.
  if (isCacheCold(Date.now(), model.provider, model.model)) {
    const micro = microCompactHistory(chatHistory);
    if (micro.clearedResults > 0) {
      logger.info("Micro-compacted after a cache gap", {
        clearedResults: micro.clearedResults,
        droppedChars: micro.droppedChars,
        gapMs: cacheGapMs(model.provider, model.model),
      });
      const svc = engineServices().chatHistory;
      if (typeof svc?.isReady === "function" && svc.isReady()) {
        svc.setHistory(micro.history);
        chatHistory = svc.getHistory();
      } else {
        chatHistory = micro.history;
      }
    }
  }

  const {
    wasCompacted,
    summarized,
    abandoned,
    chatHistory: preCompactHistory,
  } = await handleAutoCompaction(chatHistory, model, llmApi, {
    isHeadless,
    callbacks: {
      onSystemMessage: callbacks?.onSystemMessage,
    },
    systemMessage,
    tools,
    force,
    abortController,
  });

  if (wasCompacted) {
    logger.debug("Pre-API compaction occurred, updating chat history");
    const reductionRatio = measureReduction(chatHistory, preCompactHistory);
    const chatHistorySvc = engineServices().chatHistory;
    if (
      typeof chatHistorySvc?.isReady === "function" &&
      chatHistorySvc.isReady()
    ) {
      chatHistorySvc.setHistory(preCompactHistory);
      return {
        chatHistory: chatHistorySvc.getHistory(),
        wasCompacted: true,
        summarized,
        reductionRatio,
        ...(abandoned ? { abandoned: true } : {}),
      };
    }
    return {
      chatHistory: [...preCompactHistory],
      wasCompacted: true,
      summarized,
      reductionRatio,
      ...(abandoned ? { abandoned: true } : {}),
    };
  }

  return {
    chatHistory,
    wasCompacted: false,
    summarized: false,
    ...(abandoned ? { abandoned: true } : {}),
  };
}

/**
 * Validate and handle context overflow after tool execution
 */
export async function handlePostToolValidation(
  toolCalls: ToolCall[],
  chatHistory: ChatHistoryItem[],
  options: CompactionHelperOptions,
): Promise<CompactionHelperResult> {
  const {
    model,
    llmApi,
    isHeadless,
    callbacks,
    systemMessage,
    tools,
    abortController,
  } = options;

  if (toolCalls.length === 0) {
    return { chatHistory, wasCompacted: false };
  }

  // Get updated history after tool execution
  const chatHistorySvc = engineServices().chatHistory;
  if (
    typeof chatHistorySvc?.isReady === "function" &&
    chatHistorySvc.isReady()
  ) {
    chatHistory = chatHistorySvc.getHistory();
  }

  const SAFETY_BUFFER = 100;
  const postToolValidation = validateContextLength({
    chatHistory,
    model,
    safetyBuffer: SAFETY_BUFFER,
    systemMessage,
    tools,
  });

  // If tool results pushed us over limit, force compaction regardless of threshold
  if (!postToolValidation.isValid) {
    logger.warn("Tool execution caused context overflow, forcing compaction", {
      inputTokens: postToolValidation.inputTokens,
      contextLimit: postToolValidation.contextLimit,
    });

    // Force compaction (compaction now accounts for system message during pruning)
    const {
      wasCompacted,
      summarized,
      abandoned,
      chatHistory: compactedHistory,
    } = await handleAutoCompaction(chatHistory, model, llmApi, {
      isHeadless,
      callbacks: {
        onSystemMessage: callbacks?.onSystemMessage,
      },
      systemMessage,
      tools,
      force: true,
      abortController,
    });

    if (wasCompacted) {
      const reductionRatio = measureReduction(chatHistory, compactedHistory);
      // Use the service to update history if available, otherwise use local copy
      if (chatHistorySvc && typeof chatHistorySvc.setHistory === "function") {
        chatHistorySvc.setHistory(compactedHistory);
        chatHistory = chatHistorySvc.getHistory();
      } else {
        // Fallback: use the compacted history directly when service unavailable
        chatHistory = compactedHistory;
      }

      // Verify compaction brought us under the limit
      const postCompactionValidation = validateContextLength({
        chatHistory,
        model,
        safetyBuffer: SAFETY_BUFFER,
        systemMessage,
        tools,
      });

      if (!postCompactionValidation.isValid) {
        logger.error(
          "Compaction failed to bring context under limit, stopping execution",
          {
            inputTokens: postCompactionValidation.inputTokens,
            contextLimit: postCompactionValidation.contextLimit,
          },
        );
        throw new Error(
          t("stream.contextLimitAfterCompaction", {
            error: String(postCompactionValidation.error),
          }),
        );
      }

      logger.info("Successfully compacted after tool overflow", {
        inputTokens: postCompactionValidation.inputTokens,
        contextLimit: postCompactionValidation.contextLimit,
      });
      return {
        chatHistory,
        wasCompacted: true,
        summarized,
        reductionRatio,
        ...(abandoned ? { abandoned: true } : {}),
      };
    } else {
      // Compaction failed, cannot continue
      logger.error("Failed to compact history after tool execution overflow");
      throw new Error(t("stream.contextLimitCompactionFailed"));
    }
  }

  return { chatHistory, wasCompacted: false, summarized: false };
}

/**
 * Handle normal auto-compaction check at 80% threshold
 */
export async function handleNormalAutoCompaction(
  chatHistory: ChatHistoryItem[],
  shouldContinue: boolean,
  options: CompactionHelperOptions,
): Promise<CompactionHelperResult> {
  const {
    model,
    llmApi,
    isHeadless,
    callbacks,
    systemMessage,
    tools,
    abortController,
  } = options;

  if (!shouldContinue) {
    return { chatHistory, wasCompacted: false };
  }

  const chatHistorySvc = engineServices().chatHistory;
  if (
    typeof chatHistorySvc?.isReady === "function" &&
    chatHistorySvc.isReady()
  ) {
    chatHistory = chatHistorySvc.getHistory();
  }

  const {
    wasCompacted,
    summarized,
    abandoned,
    chatHistory: updatedChatHistory,
  } = await handleAutoCompaction(chatHistory, model, llmApi, {
    isHeadless,
    callbacks: {
      onSystemMessage: callbacks?.onSystemMessage,
    },
    systemMessage,
    tools,
    abortController,
  });

  if (wasCompacted) {
    const reductionRatio = measureReduction(chatHistory, updatedChatHistory);
    // Use the service to update history if available, otherwise use local copy
    if (chatHistorySvc && typeof chatHistorySvc.setHistory === "function") {
      chatHistorySvc.setHistory(updatedChatHistory);
      return {
        chatHistory: chatHistorySvc.getHistory(),
        wasCompacted: true,
        summarized,
        reductionRatio,
        ...(abandoned ? { abandoned: true } : {}),
      };
    }
    // Fallback: return the compacted history directly when service unavailable
    return {
      chatHistory: updatedChatHistory,
      wasCompacted: true,
      summarized,
      reductionRatio,
      ...(abandoned ? { abandoned: true } : {}),
    };
  }

  return {
    chatHistory,
    wasCompacted: false,
    summarized: false,
    ...(abandoned ? { abandoned: true } : {}),
  };
}
