import { ModelConfig } from "@tnt/config-yaml";
import { BaseLlmApi } from "@tnt/openai-adapters";
import type { ChatHistoryItem, Session } from "core/index.js";
import {
  canForceCompactPastBreaker,
  createAutoCompactionState,
  isCompactionBreakerTripped,
  recordCompactionFailure,
  recordCompactionNoProgress,
  recordCompactionSuccess,
  recordForceBypassUsed,
  type AutoCompactionState,
} from "core/util/autoCompaction.js";
import { compactToolCallOutputs } from "core/util/toolResultCompaction.js";
import type { ChatCompletionTool } from "openai/resources/chat/completions.mjs";

import { currentPromptCacheKey } from "../cache/promptCacheKey.js";
import {
  compactChatHistory,
  findCompactionIndex,
  getAutoCompactMessage,
  shouldAutoCompact,
} from "../compaction/index.js";
import { measuredRequestFor } from "../compaction/measuredContext.js";
import type { OutputFormat } from "../config/outputFormat.js";
import { engineServices } from "../engine/context.js";
import { firePreCompact } from "../hooks/fireHook.js";
import {
  getCurrentSession,
  getSessionHistoryGeneration,
  replaceSessionHistoryIfGeneration,
} from "../session/index.js";
import { formatError } from "../utils/formatError.js";
import { logger } from "../utils/logger.js";

import { summarizeWithEngine } from "./summarizeWithEngine.js";

const compactionStateBySession = new WeakMap<Session, AutoCompactionState>();

function currentEngineSession(): Session {
  return (
    (engineServices().session?.current() as unknown as Session) ??
    getCurrentSession()
  );
}

function engineHistoryGeneration(): number {
  return (
    engineServices().session?.historyGeneration() ??
    getSessionHistoryGeneration()
  );
}

function replaceEngineHistoryIfGeneration(
  generation: number,
  history: ChatHistoryItem[],
): boolean {
  return (
    engineServices().session?.replaceHistoryIfGeneration(generation, history) ??
    replaceSessionHistoryIfGeneration(generation, history)
  );
}

function enginePromptCacheKey(): string | undefined {
  return engineServices().session?.promptCacheKey() ?? currentPromptCacheKey();
}

function getCompactionState(session: Session): AutoCompactionState {
  let state = compactionStateBySession.get(session);
  if (!state) {
    state = createAutoCompactionState();
    compactionStateBySession.set(session, state);
  }
  return state;
}

function setCompactionState(
  session: Session,
  state: AutoCompactionState,
): void {
  compactionStateBySession.set(session, state);
}

type StateUpdater<T> = (updater: T | ((previous: T) => T)) => void;

interface AutoCompactionCallbacks {
  // For streaming mode
  onSystemMessage?: (message: string) => void;
  // NOTE: there is deliberately no summary-content callback here. The
  // compaction summary is model context; routing it through the assistant's
  // content channel printed it into the conversation.

  // For TUI mode
  setMessages?: StateUpdater<ChatHistoryItem[]>;
  setChatHistory?: StateUpdater<ChatHistoryItem[]>;
  setCompactionIndex?: StateUpdater<number | null>;

  // For headless mode - no callbacks needed, just return values
}

interface AutoCompactionOptions {
  isHeadless?: boolean;
  format?: OutputFormat;
  callbacks?: AutoCompactionCallbacks;
  systemMessage?: string;
  tools?: ChatCompletionTool[];
  /**
   * Summarize without asking the threshold. The caller uses it when evidence
   * from outside the local estimate says the history does not fit, most often
   * the provider's own refusal for length.
   */
  force?: boolean;
  /**
   * The caller's interrupt: a summary call runs for tens of seconds, and a
   * user who pressed ESC must not have it finish behind their back and swap
   * the history out underneath them. Passing it through lets the summarizer's
   * own request be cancelled, not just forgotten.
   */
  abortController?: AbortController;
}

/**
 * Notify user about compaction start
 */
function notifyCompactionStart(
  message: string,
  isHeadless: boolean,
  callbacks?: AutoCompactionCallbacks,
) {
  if (isHeadless) return;

  if (callbacks?.onSystemMessage) {
    callbacks.onSystemMessage(message);
  } else if (callbacks?.setMessages) {
    // TUI mode - handled by caller
  }
}

/**
 * Handle successful compaction state updates
 */
function handleCompactionSuccess(
  result: any,
  isHeadless: boolean,
  callbacks?: AutoCompactionCallbacks,
) {
  if (isHeadless) return;

  const successMessage = "Chat history auto-compacted successfully.";

  if (callbacks?.onSystemMessage) {
    callbacks.onSystemMessage(successMessage);
  } else if (
    callbacks?.setMessages &&
    callbacks?.setChatHistory &&
    callbacks?.setCompactionIndex
  ) {
    callbacks.setChatHistory(result.compactedHistory);
    callbacks.setCompactionIndex(result.compactionIndex);
    callbacks.setMessages((prev: ChatHistoryItem[]) => [
      ...prev,
      {
        message: {
          role: "system",
          content: successMessage,
        },
        contextItems: [],
      },
    ]);
  }
}

/**
 * Handle compaction error notification
 */
function handleCompactionError(
  error: any,
  isHeadless: boolean,
  callbacks?: AutoCompactionCallbacks,
) {
  const errorMessage = `Auto-compaction error: ${formatError(error)}`;
  logger.error(errorMessage);

  if (isHeadless) return;

  const warningMessage = `Warning: ${errorMessage}. Continuing without compaction...`;

  if (callbacks?.onSystemMessage) {
    callbacks.onSystemMessage(warningMessage);
  } else if (callbacks?.setMessages) {
    callbacks.setMessages((prev: ChatHistoryItem[]) => [
      ...prev,
      {
        message: {
          role: "system",
          content: warningMessage,
        },
        contextItems: [],
      },
    ]);
  }
}

/**
 * Unified auto-compaction handler for all modes (streaming, TUI, headless)
 * @param chatHistory Current chat history
 * @param model Model configuration
 * @param llmApi LLM API instance
 * @param options Configuration options for different usage contexts
 * @returns Updated chat history and compaction index, or original if no compaction needed
 */
export async function handleAutoCompaction(
  chatHistory: ChatHistoryItem[],
  model: ModelConfig,
  llmApi: BaseLlmApi,
  options: AutoCompactionOptions = {},
): Promise<{
  chatHistory: ChatHistoryItem[];
  compactionIndex: number | null;
  wasCompacted: boolean;
  /**
   * Whether a summarization call actually ran. In-place tool-result trimming
   * also rewrites the history but costs no model call, so callers must not
   * count it against the compaction circuit.
   */
  summarized: boolean;
  /**
   * The summarization ran but did not shrink the history, so the original was
   * kept. Present only on that path: the caller handles it as an ordinary
   * no-compaction round, without charging the failure breaker or raising an
   * error.
   */
  abandoned?: boolean;
}> {
  const {
    isHeadless = false,
    callbacks,
    systemMessage: providedSystemMessage,
    tools,
    force,
    abortController,
  } = options;

  if (!model) {
    return {
      chatHistory,
      compactionIndex: null,
      wasCompacted: false,
      summarized: false,
    };
  }

  // An interrupt that arrived before this call is a decision, not an error:
  // the caller stopped the turn and the history must stay exactly as it is.
  if (abortController?.signal.aborted) {
    return {
      chatHistory,
      compactionIndex: findCompactionIndex(chatHistory),
      wasCompacted: false,
      summarized: false,
    };
  }

  const session = currentEngineSession();
  const initialGeneration = engineHistoryGeneration();
  let compactionState = getCompactionState(session);
  if (compactionState.inFlight) {
    return {
      chatHistory: session.history,
      compactionIndex: findCompactionIndex(session.history),
      wasCompacted: false,
      summarized: false,
    };
  }

  const prefixKey = enginePromptCacheKey();
  const breakerTripped = isCompactionBreakerTripped(compactionState);
  // A force is evidence from outside the estimate - the provider refused
  // the request for length - so it earns exactly one attempt past a tripped
  // breaker. The bypass is spent when the summarization actually starts
  // (below), not here, so a hook refusal or an interrupt does not burn it.
  const forceBypass =
    force === true && canForceCompactPastBreaker(compactionState);
  const breakerOpen = breakerTripped && !forceBypass;
  if (forceBypass) {
    logger.warn(
      "Forcing one compaction past the tripped breaker; further forces are refused until a compaction succeeds",
    );
  }
  // The first decision is taken on the history as it stands, and it gates the
  // in-place trim too. Trimming every round would rewrite rows the provider has
  // already cached, which invalidates the prompt prefix and costs far more than
  // the tokens it saves. A conversation nowhere near its window has nothing to
  // trim for.
  const overThreshold =
    !breakerOpen &&
    (force === true ||
      shouldAutoCompact({
        chatHistory,
        model,
        systemMessage: providedSystemMessage,
        tools,
        // The provider's own number for the request sent under this same prefix,
        // refused by `shouldAutoCompact` itself if the history has since shrunk.
        measured: measuredRequestFor(prefixKey),
        prefixKey,
      }));

  if (!overThreshold && !breakerOpen) {
    return {
      chatHistory,
      compactionIndex: null,
      wasCompacted: false,
      summarized: false,
    };
  }

  const toolResultCompaction = compactToolCallOutputs(chatHistory);
  const historyAfterToolResultCompaction = toolResultCompaction.history;
  const compactionIndex = findCompactionIndex(historyAfterToolResultCompaction);
  let expectedGeneration = initialGeneration;

  if (toolResultCompaction.truncatedCount > 0) {
    const persisted = replaceEngineHistoryIfGeneration(
      expectedGeneration,
      historyAfterToolResultCompaction,
    );
    if (!persisted) {
      const latestHistory = currentEngineSession().history;
      return {
        chatHistory: latestHistory,
        compactionIndex: findCompactionIndex(latestHistory),
        wasCompacted: false,
        summarized: false,
      };
    }
    expectedGeneration = engineHistoryGeneration();
    callbacks?.setChatHistory?.(historyAfterToolResultCompaction);
    callbacks?.setCompactionIndex?.(compactionIndex);
  }

  // Trimming may already have brought the history under the threshold. The
  // provider's last measurement describes the untrimmed request, so it is not
  // consulted here.
  const shouldSummarize =
    !breakerOpen &&
    (force === true ||
      shouldAutoCompact({
        chatHistory: historyAfterToolResultCompaction,
        model,
        systemMessage: providedSystemMessage,
        tools,
        measured: undefined,
        prefixKey,
      }));
  if (!shouldSummarize) {
    if (toolResultCompaction.truncatedCount === 0) {
      return {
        chatHistory,
        compactionIndex: null,
        wasCompacted: false,
        summarized: false,
      };
    }

    return {
      chatHistory: historyAfterToolResultCompaction,
      compactionIndex,
      wasCompacted: true,
      summarized: false,
    };
  }

  logger.info(
    `Auto-compaction triggered${isHeadless ? " in headless mode" : ""}`,
  );

  // PreCompact has to run before the history is summarized, and in every surface
  // that compacts: it is the hook an operator uses to keep a full transcript, and
  // the reference lets it refuse. A refusal is obeyed - the run continues with
  // what it has, so an oversized request is reported rather than compacted behind
  // the hook's back.
  const preCompact = await firePreCompact(
    "auto",
    null,
    abortController?.signal,
  );
  if (preCompact.blocked) {
    logger.info("PreCompact hook refused the summarization; continuing as-is");
    return {
      chatHistory: historyAfterToolResultCompaction,
      compactionIndex,
      wasCompacted: toolResultCompaction.truncatedCount > 0,
      summarized: false,
    };
  }

  compactionState = {
    ...(forceBypass ? recordForceBypassUsed(compactionState) : compactionState),
    inFlight: true,
  };
  setCompactionState(session, compactionState);

  // Notify about compaction start
  notifyCompactionStart(getAutoCompactMessage(model), isHeadless, callbacks);

  try {
    // Get system message to calculate its token count for compaction pruning
    // Use provided message if available, otherwise fetch it (for backward compatibility)
    const systemMessage =
      providedSystemMessage ??
      (async () => {
        return engineServices().systemMessage.getSystemMessage(
          engineServices().toolPermissions.getState().currentMode,
        );
      })();
    const resolvedSystemMessage =
      typeof systemMessage === "string" ? systemMessage : await systemMessage;

    const { countChatHistoryItemTokens } =
      await import("../utils/tokenizer.js");
    const systemMessageTokens = countChatHistoryItemTokens(
      {
        message: {
          role: "system",
          content: resolvedSystemMessage,
        },
        contextItems: [],
      },
      model,
    );

    // Compact the history. The summary is model context, not chat output, so
    // it is deliberately not wired into the stream callbacks: forwarding the
    // summarizer's deltas to `onContent` printed the whole brief into the
    // conversation as if the assistant had written it. Progress is the
    // "compacting" status and the boundary marker, nothing more.
    const result = await compactChatHistory(
      historyAfterToolResultCompaction,
      model,
      llmApi,
      {
        abortController,
        systemMessageTokens,
        tools,
        toolResultsCompacted: true,
        summarize: summarizeWithEngine,
      },
    );

    // The caller interrupted while the summary was running: the transcript
    // stays as it was, the result is dropped, and no breaker is charged - a
    // cancellation is the user's decision, not a compaction failure.
    if (abortController?.signal.aborted) {
      logger.info("Compaction cancelled by interrupt; keeping the history");
      setCompactionState(session, {
        ...compactionState,
        inFlight: false,
        consecutiveFailures: 0,
        consecutiveNoProgress: 0,
        forceBypassUsed: false,
      });
      return {
        chatHistory,
        compactionIndex: findCompactionIndex(chatHistory),
        wasCompacted: false,
        summarized: false,
      };
    }

    // The summary ran but bought nothing: keep the original transcript and
    // carry on. This is a normal no-compaction outcome, not a failure - but it
    // has to be counted, because a trigger the history cannot get under would
    // otherwise summarize on every round forever, paying a model call each time.
    if (result.abandoned) {
      logger.info(
        "Compaction abandoned: the summary did not reduce the history; continuing with the original",
      );
      compactionState = recordCompactionNoProgress(compactionState);
      setCompactionState(session, compactionState);
      if (toolResultCompaction.truncatedCount > 0) {
        return {
          chatHistory: historyAfterToolResultCompaction,
          compactionIndex,
          wasCompacted: true,
          summarized: false,
          abandoned: true,
        };
      }
      return {
        chatHistory,
        compactionIndex: null,
        wasCompacted: false,
        summarized: false,
        abandoned: true,
      };
    }

    const persisted = replaceEngineHistoryIfGeneration(
      expectedGeneration,
      result.compactedHistory,
    );
    if (!persisted) {
      setCompactionState(session, { ...compactionState, inFlight: false });
      const latestHistory = currentEngineSession().history;
      return {
        chatHistory: latestHistory,
        compactionIndex: findCompactionIndex(latestHistory),
        wasCompacted: false,
        summarized: false,
      };
    }

    // A compaction that lands above the trigger bought nothing: the fixed
    // prefix (system message + tool schemas) plus the summary already fill the
    // budget, so the next round would summarize again. That has to count as no
    // progress rather than success, or the breaker never trips and the session
    // pays a summarization call every round.
    const stillOverTrigger = shouldAutoCompact({
      chatHistory: result.compactedHistory,
      model,
      systemMessage: providedSystemMessage,
      tools,
      measured: undefined,
      prefixKey,
    });
    compactionState = stillOverTrigger
      ? recordCompactionNoProgress(compactionState)
      : recordCompactionSuccess(compactionState);
    if (stillOverTrigger) {
      logger.warn(
        "Compaction completed but the history is still at the trigger; counting as no progress",
      );
    }
    setCompactionState(session, compactionState);

    // Handle success notification
    handleCompactionSuccess(result, isHeadless, callbacks);

    return {
      chatHistory: result.compactedHistory,
      compactionIndex: result.compactionIndex,
      wasCompacted: true,
      summarized: true,
    };
  } catch (error: any) {
    // A cancelled summary surfaces here as an error from the aborted request.
    // It is not a compaction failure: nothing is reported and the breaker is
    // left alone, or one ESC press would spend a third of the retry budget.
    if (abortController?.signal.aborted) {
      logger.info("Compaction cancelled by interrupt; keeping the history");
      setCompactionState(session, {
        ...compactionState,
        inFlight: false,
        consecutiveFailures: 0,
        consecutiveNoProgress: 0,
        forceBypassUsed: false,
      });
      return {
        chatHistory,
        compactionIndex: findCompactionIndex(chatHistory),
        wasCompacted: false,
        summarized: false,
      };
    }
    // Handle error notification
    handleCompactionError(error, isHeadless, callbacks);
    compactionState =
      toolResultCompaction.truncatedCount > 0
        ? { ...compactionState, inFlight: false }
        : recordCompactionFailure(compactionState);
    setCompactionState(session, compactionState);

    if (toolResultCompaction.truncatedCount > 0) {
      return {
        chatHistory: historyAfterToolResultCompaction,
        compactionIndex,
        wasCompacted: true,
        summarized: false,
      };
    }

    // Continue without compaction on error
    return {
      chatHistory,
      compactionIndex: null,
      wasCompacted: false,
      summarized: false,
    };
  }
}
