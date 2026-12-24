import { ModelConfig } from "@tnt/config-yaml";
import { BaseLlmApi } from "@tnt/openai-adapters";
import { recordContextUsage } from "../context/contextUsageStore.js";
import type { ChatHistoryItem } from "../index.js";
import { logger } from "../util/log.js";
import type {
  ChatCompletionMessageParam,
  ChatCompletionTool,
} from "openai/resources.mjs";

import type { CachePrefixVerdict } from "../cache/prefixState.js";
import { currentPromptCacheKey } from "../cache/promptCacheKey.js";
import type { RequestHeader } from "../cache/requestHeader.js";
import { engineServices } from "../engine/context.js";
import { LoopDetector, type LoopDetection } from "../loop/loopDetector.js";
import {
  classifyStreamError,
  isRefusalBeforeWork,
  type TerminalStopKind,
} from "../loop/terminalStop.js";
import { noteUnreportedRequest } from "../session/index.js";
import { recordNetworkDebug } from "../telemetry/debugRings.js";
import { telemetryService } from "../telemetry/telemetryService.js";
import { ToolCall } from "../tools/executeToolCall.js";
import {
  chatCompletionStreamWithBackoff,
  withExponentialBackoff,
  type TransportEvent,
} from "../utils/exponentialBackoff.js";
import { getModelContextLimit } from "../utils/tokenizer.js";

import { estimateContentSections } from "./contentSections.js";
import { composeRequestMessages } from "./requestMessages.js";
import { pruneHistoryToContextLimit } from "./requestPreparation.js";
import {
  consumeProviderStream,
  type StreamAccumulator,
} from "./responseChunks.js";
import { recordRoundAccounting } from "./streamChatResponse.helpers.js";
import {
  getDefaultCompletionOptions,
  StreamCallbacks,
} from "./streamChatResponse.types.js";

interface ProcessStreamingResponseOptions {
  chatHistory: ChatHistoryItem[];
  model: ModelConfig;
  llmApi: BaseLlmApi;
  abortController: AbortController;
  callbacks?: StreamCallbacks;
  isHeadless?: boolean;
  tools?: ChatCompletionTool[];
  systemMessage: string;
  systemMessageUpdates?: readonly string[];
  /**
   * The history position each update was produced at, parallel to
   * `systemMessageUpdates`. Missing entries keep the update at the end.
   */
  systemMessageUpdateAnchors?: readonly number[];
  /**
   * The session environment, delivered in the first user message instead of
   * the system field so it cannot rewrite the head of the cached prefix.
   */
  environmentContext?: string;
  /** True when this request is a compaction, whose prefix is not the session's. */
  isCompacting?: boolean;
  /**
   * How this request's prefix relates to the last one the provider saw. Only
   * the caller building the request can tell, so it is passed in rather than
   * recomputed here.
   */
  cachePrefixVerdict?: CachePrefixVerdict;
  /**
   * The prefix this request was compared against and the one it actually sent,
   * so a reported break can show the bytes that moved rather than only the name
   * of the field that changed.
   */
  cachePrefixComparison?: { previous?: RequestHeader; current: RequestHeader };
  /** Row dimensions: the dispatching agent this round belongs to. */
  agentType?: string;
  sessionId?: string;
  /** True when this round rewrote the system prompt and rebilled the prefix. */
  systemPromptRewritten?: boolean;
}

// Process a single streaming response and return whether we need to continue
export async function processStreamingResponse(
  options: ProcessStreamingResponseOptions,
): Promise<{
  content: string;
  finalContent: string; // Added field for final content only
  toolCalls: ToolCall[];
  shouldContinue: boolean;
  usage?: any;
  loopDetection?: LoopDetection;
  /**
   * The reasoning channel's text for this round. Providers that separate it
   * from the answer send it as deltas; it is kept so the transcript can render
   * the thought instead of dropping it.
   */
  reasoning?: string;
  /**
   * How many history items this round actually sent, after pruning. The
   * measurement is keyed to what left the process, not to a caller array that
   * later grows.
   */
  sentHistoryLength?: number;
  /**
   * Set when the round ended because the stream was cut short. The caller
   * decides whether to retry based on its own per-turn budget.
   */
  terminalStop?: TerminalStopKind;
  /**
   * The provider's own words, kept so a refusal the loop cannot recover from is
   * reported as what the vendor said rather than as a generic failure.
   */
  terminalStopMessage?: string;
  /**
   * The provider's finish reason for the round, when it reported one.
   * `length` means the output budget cut the reply off; the caller recovers
   * (continue text, void tool calls) instead of treating it as complete.
   */
  finishReason?: string;
}> {
  const {
    model,
    llmApi,
    abortController,
    callbacks,
    isHeadless,
    tools,
    systemMessage,
    systemMessageUpdates = [],
    systemMessageUpdateAnchors,
    environmentContext,
    isCompacting,
    cachePrefixVerdict,
    cachePrefixComparison,
    agentType,
    sessionId,
    systemPromptRewritten,
  } = options;

  let chatHistory = options.chatHistory;
  // The request header owns the system prompt. A seeded leading system item
  // (serve's session snapshot, or a history reloaded from the live service)
  // would otherwise be sent a second time and counted twice against the window.
  const strippedLeadingSystem = chatHistory[0]?.message.role === "system";
  if (strippedLeadingSystem) {
    chatHistory = chatHistory.slice(1);
  }

  // Prune the oldest turns until the request fits the window, counting the
  // system message, its updates, the environment and the tool list. Still too
  // large throws here. The drop is announced: silently answering without
  // part of the conversation is how a full window looked like a runaway.
  const {
    chatHistory: prunedChatHistory,
    maxTokens,
    prunedTurns,
  } = pruneHistoryToContextLimit({
    chatHistory,
    model,
    systemMessage,
    systemMessageUpdates,
    environmentContext,
    tools,
  });
  chatHistory = prunedChatHistory;
  if (prunedTurns > 0) {
    callbacks?.onSystemMessage?.(
      `Context window full: dropped the ${prunedTurns} oldest turn(s) from this request. The newest instruction was kept.`,
    );
  }

  // Create OpenAI format history with validated system message. In-history
  // updates are placed at the history position they were produced at, and the
  // environment travels in the first user message.
  const openaiChatHistory = composeRequestMessages({
    chatHistory,
    systemMessage,
    updates: systemMessageUpdates.map((text, index) => {
      const anchor =
        systemMessageUpdateAnchors?.[index] ?? Number.MAX_SAFE_INTEGER;
      return {
        text,
        at:
          strippedLeadingSystem &&
          anchor > 0 &&
          anchor < Number.MAX_SAFE_INTEGER
            ? anchor - 1
            : anchor,
      };
    }),
    environmentContext,
  }) as ChatCompletionMessageParam[];
  const requestStartTime = Date.now();
  const promptCacheKey =
    engineServices().session?.promptCacheKey() ?? currentPromptCacheKey();

  // What the retry loop saw, filed under this conversation so the developer
  // panel can show a request that was refused, retried or went silent next to
  // the round it belonged to.
  const reportTransport = (event: TransportEvent): void => {
    recordNetworkDebug(promptCacheKey, {
      statusType:
        event.kind === "stalled"
          ? "model_stream_stalled"
          : event.kind === "retry"
            ? "model_retry_scheduled"
            : "model_request_failed",
      modelId: model.model,
      providerKind: model.provider,
      querySource: agentType ? `agent:${agentType}` : "main",
      attempt: event.attempt,
      maxAttempts: event.maxAttempts,
      retryable: event.retryable,
      errorClass: event.errorClass,
      statusCode: event.statusCode,
      delayMs: event.delayMs,
      idleMs: event.idleMs,
      reason: event.reason,
      message: event.message,
      durationMs: Math.max(0, Date.now() - requestStartTime),
    });
  };

  const streamFactory = async (retryAbortSignal: AbortSignal) => {
    logger.debug("Creating chat completion stream", {
      model,
      messageCount: chatHistory.length,
      toolCount: tools?.length || 0,
    });
    return await chatCompletionStreamWithBackoff(
      llmApi,
      {
        model: model.model,
        messages: openaiChatHistory,
        stream: true,
        tools,
        ...getDefaultCompletionOptions(model.defaultCompletionOptions),
        max_tokens: maxTokens,
        ...(promptCacheKey ? { prompt_cache_key: promptCacheKey } : {}),
      },
      retryAbortSignal,
      { onTransportEvent: reportTransport },
    );
  };

  // One detector per assistant message. A repetition spanning two separate
  // messages is a different problem and is not what this catches.
  const loopDetector = new LoopDetector();
  // The accumulator is mutated by the stream consumer, so a stream that
  // throws mid-way still leaves the partial answer readable to the catch.
  const streamState: StreamAccumulator = {
    aiResponse: "",
    reasoningText: "",
    toolCallsMap: new Map<string, ToolCall>(),
    indexToIdMap: new Map<number, string>(),
    inputTokens: 0,
    outputTokens: 0,
    fullUsage: null,
    firstTokenTime: null,
  };

  try {
    const streamWithBackoff = withExponentialBackoff(
      streamFactory,
      abortController.signal,
      { onTransportEvent: reportTransport },
    );

    const chunkCount = await consumeProviderStream(
      streamWithBackoff,
      streamState,
      {
        abortSignal: abortController.signal,
        callbacks,
        isHeadless,
        model,
        tools,
        requestStartTime,
        loopDetector,
      },
    );

    const responseEndTime = Date.now();
    const contentSections = estimateContentSections({
      systemMessage,
      systemMessageUpdates,
      tools,
      chatHistory,
      environmentContext,
    });
    const { cost, cacheTokens } = recordRoundAccounting({
      requestStartTime,
      responseEndTime,
      inputTokens: streamState.inputTokens,
      outputTokens: streamState.outputTokens,
      model,
      tools,
      fullUsage: streamState.fullUsage,
      isCompacting,
      promptCacheKey,
      cachePrefixVerdict,
      cachePrefixComparison,
      agentType,
      sessionId,
      systemPromptRewritten,
      contentSections,
      firstTokenTime: streamState.firstTokenTime,
    });
    // One snapshot of the request that just ran, shared by the CLI
    // `/context` report and the VS Code context panel. A compaction request
    // carries a prefix of its own, so it does not describe the session.
    if (!isCompacting) {
      recordContextUsage(sessionId ?? promptCacheKey, {
        contextWindow: getModelContextLimit(model),
        systemPrompt: contentSections.system + contentSections.hookNotes,
        tools: contentSections.tools,
        conversation: contentSections.messages,
        messageCount: chatHistory.length,
        measuredPromptTokens: streamState.inputTokens,
        completionTokens: streamState.outputTokens,
        cacheReadTokens: cacheTokens.cacheReadTokens,
        cacheWriteTokens: cacheTokens.cacheWriteTokens,
      });
    }
    const totalDuration = responseEndTime - requestStartTime;

    logger.debug("Stream complete", {
      chunkCount,
      responseLength: streamState.aiResponse.length,
      toolCallsCount: streamState.toolCallsMap.size,
      inputTokens: streamState.inputTokens,
      outputTokens: streamState.outputTokens,
      cacheReadTokens: cacheTokens.cacheReadTokens,
      cacheWriteTokens: cacheTokens.cacheWriteTokens,
      cost,
      duration: totalDuration,
    });
  } catch (error: any) {
    const errorDuration = Date.now() - requestStartTime;

    // The request happened and the provider read the prompt for it; only its
    // usage is missing, because the counts ride the chunk that never arrived.
    // Counting the round is what keeps the session's cache ratio from reading
    // as a complete account of what the session sent. A refusal is not such a
    // round: nothing was read, so nothing is missing.
    if (!isRefusalBeforeWork(error)) {
      noteUnreportedRequest();
    }

    // Log failed API request
    telemetryService.logApiRequest({
      model: model.model,
      durationMs: errorDuration,
      success: false,
      error: error.message || String(error),
    });

    if (error.name === "AbortError" || abortController?.signal.aborted) {
      logger.debug("Stream aborted by user");
      return {
        content: streamState.aiResponse,
        finalContent: streamState.aiResponse,
        toolCalls: [],
        shouldContinue: false,
        usage: streamState.fullUsage,
        reasoning: streamState.reasoningText,
        finishReason: streamState.finishReason,
      };
    }

    // A stream that was cut before its terminal event is not the same as a
    // completed turn. Reported to the caller instead of thrown so the loop can
    // decide whether this kind of fault is still worth retrying.
    const stopKind = classifyStreamError(error);
    if (stopKind !== "ok") {
      logger.warn("Stream ended early", {
        kind: stopKind,
        error: error.message || String(error),
      });
      return {
        content: streamState.aiResponse,
        finalContent: streamState.aiResponse,
        toolCalls: [],
        shouldContinue: false,
        usage: streamState.fullUsage,
        reasoning: streamState.reasoningText,
        terminalStop: stopKind,
        terminalStopMessage: error.message || String(error),
        finishReason: streamState.finishReason,
      };
    }

    throw error;
  }

  const toolCalls = Array.from(streamState.toolCallsMap.values());

  // Validate tool calls have complete arguments
  const validToolCalls = toolCalls.filter((tc) => {
    if (!tc.name) {
      logger.error("Incomplete tool call", {
        id: tc.id,
        name: tc.name,
        hasArguments: !!tc.arguments,
        argumentsStr: tc.argumentsStr,
      });
      return false;
    }
    return true;
  });

  // Always preserve the content - it should be displayed regardless of tool calls
  const finalContent = streamState.aiResponse;

  return {
    content: streamState.aiResponse,
    finalContent: finalContent,
    toolCalls: validToolCalls,
    shouldContinue: validToolCalls.length > 0,
    usage: streamState.fullUsage,
    loopDetection: loopDetector.finish(),
    reasoning: streamState.reasoningText,
    sentHistoryLength: chatHistory.length,
    finishReason: streamState.finishReason,
  };
}

// Main function that handles the conversation loop
