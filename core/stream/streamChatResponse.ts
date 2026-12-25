import { ModelConfig } from "@tnt/config-yaml";
import { BaseLlmApi } from "@tnt/openai-adapters";
import { t } from "../i18n/index.js";
import type { ChatHistoryItem } from "../index.js";
import { resolveDynamicCompactionBudget } from "../util/autoCompaction.js";
import { cancelAsyncCompaction } from "./streamChatResponse.autoCompaction.js";
import { logger } from "../util/log.js";
import { TurnTimeInjector } from "../util/timeContext.js";

import { withUserBrief } from "../agent/userBrief.js";
import { getUserBriefEnabled } from "../agent/userBriefSettings.js";
import { currentPromptCacheKey } from "../cache/promptCacheKey.js";
import { type RequestHeader } from "../cache/requestHeader.js";
import { noteMeasuredRequest } from "../compaction/measuredContext.js";
import { noteRequestSent } from "../compaction/microCompact.js";
import { engineServices } from "../engine/context.js";
// Side effect: loads the project .env with telemetry keys filtered out.
import "../util/env.js";
import { OVERFLOW_RECOVERIES } from "../loop/terminalStop.js";
import { currentPlanStepReminder } from "../plans/planFile.js";
import {
  REQUEST_TIMEOUT_ABORT,
  describeTermination,
  type TerminationReason,
} from "../loop/termination.js";
import { type TurnBudgetLimits } from "../loop/turnBudget.js";
import { trackCompactionReduction } from "../session/index.js";
import { applyChatCompletionToolOverrides } from "../tools/applyToolOverrides.js";
import { advanceCurrentSessionToolResultCache } from "../tools/toolResultCache.js";
import { readTodoState } from "../tools/todo.js";
import { getModelContextLimit } from "../utils/tokenizer.js";

import {
  classifyEmptyResponse,
  emptyResponseNudge,
  emptyResponseRetryNotice,
  emptyResponseTerminalNotice,
  MAX_EMPTY_RESPONSE_RETRIES,
} from "./emptyResponse.js";
import { getRequestTools, handleToolCalls } from "./handleToolCalls.js";
import {
  appendLengthContinuation,
  classifyLengthFinish,
  lengthContinuationNotice,
  lengthToolRetryNotice,
  lengthTruncationNotice,
  voidTruncatedToolCalls,
} from "./lengthRecovery.js";
import { processStreamingResponse } from "./processStreamingResponse.js";
import { formatTailReminder } from "./requestMessages.js";
import { prepareRoundRequest } from "./requestPreparation.js";
import {
  handleAutoContinuation,
  handleContentDisplay,
  refreshChatHistoryFromService,
  updateFinalResponse,
} from "./responseChunks.js";
import { classifyRoundOutcome } from "./roundOutcome.js";
import {
  handleNormalAutoCompaction,
  handlePostToolValidation,
} from "./streamChatResponse.compactionHelpers.js";
import {
  StreamCallbacks,
  StreamRunOverrides,
} from "./streamChatResponse.types.js";
import {
  clearSectionBaselines,
  createSectionBaselines,
  hashSectionText,
  planSectionReinjection,
} from "./systemMessageReinjection.js";
import {
  advanceSystemPrompt,
  appendSystemPromptUpdates,
  reanchorSystemPromptUpdates,
} from "./systemPromptRound.js";
import {
  createTurnState,
  noteCompaction,
  noteOverflowRecovery,
  noteRequestCompleted,
  takeForcedCompaction,
  type TurnState,
} from "./turnState.js";
import { VerificationPhase } from "./verificationPhase.js";

/**
 * Compaction re-prices the cached prefix, so keeping the section baselines
 * would only postpone the reinjection: the next round rebuilds every section
 * into the prefix at no extra cache cost, and the appended-update list stops
 * growing. The updates themselves are re-pointed at the new tail: their old
 * offsets described a history that no longer exists, and compaction is already
 * the one accepted cache miss, so the next round is free to place them at its
 * end. Idempotent - the baselines may not exist yet on a turn that compacted
 * before its first planned round.
 */
function resetSectionBaselinesAfterCompaction(
  state: TurnState,
  historyLength: number,
): void {
  if (state.systemPrompt.sections) {
    clearSectionBaselines(state.systemPrompt.sections);
  }
  reanchorSystemPromptUpdates(state.systemPrompt, historyLength);
}

/**
 * Makes the brief visible in the session transcript, not only in the request.
 * The service may not be ready (a unit test, a bare loop), and a transcript
 * that is not written is not an error: the request still carries the brief.
 */
function persistUserBriefToSession(): void {
  const chatHistorySvc = engineServices().chatHistory;
  if (
    typeof chatHistorySvc?.isReady !== "function" ||
    !chatHistorySvc.isReady()
  ) {
    return;
  }
  try {
    const current = chatHistorySvc.getHistory();
    const briefed = withUserBrief(current, { enabled: true });
    if (briefed.item) {
      chatHistorySvc.setHistory(briefed.history);
    }
  } catch (error) {
    logger.debug("User brief was not persisted to the transcript", { error });
  }
}

/**
 * Appends a model-only history item through the session service when it is
 * live, so the item lands in the append-only transcript and survives later
 * turns and resumes. Bare loops and tests without a service keep it locally.
 */
function appendHiddenHistoryItem(
  chatHistory: ChatHistoryItem[],
  item: ChatHistoryItem,
): ChatHistoryItem[] {
  const chatHistorySvc = engineServices().chatHistory;
  if (
    typeof chatHistorySvc?.isReady === "function" &&
    chatHistorySvc.isReady() &&
    typeof chatHistorySvc.addHistoryItem === "function"
  ) {
    try {
      chatHistorySvc.addHistoryItem(item);
      return chatHistorySvc.getHistory();
    } catch (error) {
      logger.debug("Hidden history item was not persisted to the session", {
        error,
      });
    }
  }
  return [...chatHistory, item];
}

// Re-exported because the per-request seam is tested through this module.
export { processStreamingResponse };

export async function streamChatResponse(
  chatHistory: ChatHistoryItem[],
  model: ModelConfig,
  llmApi: BaseLlmApi,
  abortController: AbortController,
  callbacks?: StreamCallbacks,
  isCompacting = false,
  turnBudgetLimits?: Partial<TurnBudgetLimits>,
  /**
   * Overrides for a delegated run. Left unset, every value falls back to the
   * process-wide services, so a top-level turn is unaffected.
   */
  runOverrides?: StreamRunOverrides,
) {
  // A compaction request summarizes its own prefix; it is not the agent turn
  // the time reminder describes, and must never carry one.
  const turnTimeInjector = isCompacting
    ? undefined
    : (runOverrides?.turnTimeInjector ?? new TurnTimeInjector());
  turnTimeInjector?.startTurn();
  try {
    return await runStreamChatResponse(
      chatHistory,
      model,
      llmApi,
      abortController,
      callbacks,
      isCompacting,
      turnBudgetLimits,
      runOverrides,
      turnTimeInjector,
    );
  } finally {
    turnTimeInjector?.endTurn();
  }
}

async function runStreamChatResponse(
  chatHistory: ChatHistoryItem[],
  model: ModelConfig,
  llmApi: BaseLlmApi,
  abortController: AbortController,
  callbacks: StreamCallbacks | undefined,
  isCompacting: boolean,
  turnBudgetLimits: Partial<TurnBudgetLimits> | undefined,
  runOverrides: StreamRunOverrides | undefined,
  turnTimeInjector: TurnTimeInjector | undefined,
) {
  logger.debug("streamChatResponse called", {
    model,
    historyLength: chatHistory.length,
    hasCallbacks: !!callbacks,
  });

  const isHeadless =
    runOverrides?.isHeadless ?? engineServices().toolPermissions.isHeadless();
  // Frozen for the whole turn: a mode switch between rounds must not rewrite
  // the prompt or the request header under the cached prefix.
  const mode =
    runOverrides?.mode ??
    engineServices().toolPermissions.getState().currentMode;

  let fullResponse = "";
  let finalResponse = "";
  /** A length-truncated answer was continued; its segments are one reply. */
  let continuedLengthText = false;
  /** The cache slot this turn's requests share, and the scope of the prefix memory. */
  const promptCacheKey =
    engineServices().session?.promptCacheKey() ?? currentPromptCacheKey();
  // Counters and flags for this user turn, in one owner. The budget's limits
  // come from configuration and the system prompt series is borrowed from the
  // session-scoped registry (so a new turn does not rewrite the cached head);
  // everything else resets with the next prompt.
  const state = createTurnState(
    turnBudgetLimits,
    promptCacheKey,
    runOverrides?.systemMessage,
  );
  // Compaction summarizes a prefix; it is not a turn that owes the project's
  // checks. Every other turn observes its own edits and check runs.
  const verification = isCompacting ? undefined : new VerificationPhase();
  let toolBatch = 0;

  // The tool array is part of the cached prefix, so it is pinned for the whole
  // turn and rebuilt only when the turn itself starts again. A mid-turn mode
  // switch cannot reach this request anyway: the mode above is frozen for the
  // same reason, and a tool list that changed under the cached bytes would
  // rewrite the prefix while the prompt field stayed identical.
  const rawTools = await getRequestTools(
    isHeadless,
    runOverrides?.permissions,
    runOverrides?.canDelegate,
    runOverrides?.advertise,
  );
  const tools = applyChatCompletionToolOverrides(
    rawTools,
    model.chatOptions?.toolOverrides,
  );

  /**
   * End the turn, tell the caller why, and return the text produced so far.
   * Every exit from the loop goes through here so no path can end silently.
   */
  const finish = (reason: TerminationReason): string => {
    callbacks?.onTurnTerminated?.(reason, {
      maxSteps: state.budget.limits.maxSteps,
      notice: describeTermination(reason, {
        maxSteps: state.budget.limits.maxSteps,
      }),
    });
    logger.debug("streamChatResponse terminated", {
      reason,
      steps: state.budget.stepsDone,
      totalResponseLength: fullResponse.length,
      totalMessages: chatHistory.length,
    });
    return isHeadless ? finalResponse : fullResponse;
  };

  // Execution against a written plan: one small reminder of the current step
  // rides the first request of the turn. It is not in the cached prefix and
  // never repeats the whole plan, and while plan mode is still on the plan is
  // being authored rather than carried out.
  const planStepReminder =
    isCompacting || mode === "plan" ? undefined : currentPlanStepReminder();

  // The brief belongs to the user's turn, so a delegated run (which has its
  // own system message and its own brief shape) and a compaction call do not
  // get one. Off means the history is untouched and the request is unchanged.
  if (!runOverrides && !isCompacting && getUserBriefEnabled()) {
    const briefed = withUserBrief(chatHistory, { enabled: true });
    if (briefed.item) {
      chatHistory = briefed.history;
      persistUserBriefToSession();
    }
  }

  while (true) {
    // The abort signal used to be ignored here, so a cancelled turn kept
    // requesting models until one of them happened to return no tool calls.
    if (abortController?.signal.aborted) {
      return finish(
        abortController.signal.reason === REQUEST_TIMEOUT_ABORT
          ? "request_timeout"
          : "user_abort",
      );
    }

    // Checked before the round rather than after, so a turn that is already
    // over budget stops instead of spending one more round to find that out.
    if (state.budget.stepsExhausted) {
      return finish("max_steps");
    }

    // One round is one cache iteration: a spilled tool result nobody has
    // referenced for a few rounds is evicted here, while a result the model
    // read again has had its idle clock restarted and survives.
    if (!isCompacting) {
      advanceCurrentSessionToolResultCache();
    }

    // If ChatHistoryService is available, refresh local chatHistory view
    chatHistory = refreshChatHistoryFromService(chatHistory, isCompacting);
    // Reduction ratios reported by this round's three compaction checkpoints are
    // declared where they are measured, then read together below.
    logger.debug("Starting conversation iteration");

    // Get system message once per iteration (can change based on tool permissions mode)
    const nextSystemMessage =
      runOverrides?.systemMessage ??
      (await engineServices().systemMessage.getSystemMessage(mode));
    // Section-level reinjection: a section the model already knows keeps its
    // prefix bytes and restates its change in-history, so a mid-session edit
    // to a rule file or an output style does not rebill the cached prefix.
    // Overridden system messages have no sections to plan with, and a test
    // double of the service may not build sections at all - both skip it.
    let prefixNext = nextSystemMessage;
    let sectionAppends: readonly string[] = [];
    // The environment is delivered in the first user message, not the system
    // field, so a changed snapshot cannot rewrite the head of the prefix.
    let environmentContext: string | undefined;
    let plannedSections: readonly { id: string; text: string }[] = [];
    const sectionSource = engineServices().systemMessage as
      | {
          getSystemMessageSections?: (
            mode: string,
          ) => Promise<{ name: string; text: string }[]>;
        }
      | undefined;
    const sectionBuilder =
      sectionSource?.getSystemMessageSections?.bind(sectionSource);
    if (!runOverrides?.systemMessage && sectionBuilder) {
      const sections = await sectionBuilder(mode);
      environmentContext = sections.find(
        (section) => section.name === "environment",
      )?.text;
      plannedSections = sections
        .filter((section) => section.name !== "environment")
        .map((section) => ({
          id: section.name,
          text: section.text,
        }));
      state.systemPrompt.sections ??= createSectionBaselines();
      // A seeded leading system item is not on the wire (the header carries
      // the prompt), so it cannot keep an appended section update retained.
      const retainedHistory = chatHistory
        .slice(chatHistory[0]?.message.role === "system" ? 1 : 0)
        .map((item) => {
          const content = item.message.content;
          if (typeof content === "string") return content;
          if (Array.isArray(content)) {
            return content
              .map((part) => (part.type === "text" ? part.text : ""))
              .join("");
          }
          return "";
        })
        .join("\n");
      const plan = planSectionReinjection({
        sections: plannedSections,
        baselines: state.systemPrompt.sections,
        retainedHistory,
        existingUpdates: state.systemPrompt.updates,
        carriesInHistory:
          llmApi.carriesInHistorySystemMessages?.(model.model) === true,
      });
      prefixNext = plan.prefixText;
      sectionAppends = plan.appends;
      for (const verdict of plan.perSection) {
        logger.debug(`System section ${verdict.id}: ${verdict.action}`);
      }
    }
    // The round advances the prompt state in place; the loop only reads what
    // this request sends. The history length is the position a new update is
    // produced at, so its bytes stay there instead of following the tail.
    const advancedPrompt = advanceSystemPrompt({
      state: state.systemPrompt,
      next: prefixNext,
      modelName: model.model,
      historyLength: chatHistory.length,
      supportsInHistoryUpdate:
        model.chatOptions?.supportsInHistorySystemUpdates,
      carriesInHistory:
        llmApi.carriesInHistorySystemMessages?.(model.model) === true,
    });
    if (advancedPrompt.action === "rewrite") {
      // A rewritten prefix carries every section's current bytes, so the
      // per-section facts restart from this build.
      if (state.systemPrompt.sections) {
        clearSectionBaselines(state.systemPrompt.sections);
        for (const section of plannedSections) {
          const snapshot = {
            id: section.id,
            hash: hashSectionText(section.text),
            text: section.text,
          };
          state.systemPrompt.sections.byId.set(section.id, {
            prefix: { snapshot },
            told: { snapshot, via: "prefix" },
          });
        }
      }
    } else if (sectionAppends.length > 0) {
      appendSystemPromptUpdates(
        state.systemPrompt,
        sectionAppends,
        chatHistory.length,
      );
    }
    for (const warning of advancedPrompt.warnings) {
      logger.warn(warning);
    }
    const systemMessage = advancedPrompt.systemMessage;

    const requestHeader: RequestHeader = {
      model: model.model,
      systemMessage,
      systemMessageUpdates: state.systemPrompt.updates,
      tools,
      temperature: model.defaultCompletionOptions?.temperature,
      maxTokens: model.defaultCompletionOptions?.maxTokens,
      mode,
    };

    // Pre-API auto-compaction checkpoint (now includes tools)
    const forcingCompaction = takeForcedCompaction(state);
    const prepared = await prepareRoundRequest({
      chatHistory,
      requestHeader,
      promptCacheKey,
      // The client-side prefix memory follows the sender, not the provider
      // routing key: a delegated run compares against its own previous request
      // instead of the parent's, whose header it would otherwise clobber.
      prefixScope: runOverrides?.prefixScope,
      isCompacting,
      coldTurn: state.coldTurn,
      historyRewritten: state.historyRewritten,
      forceCompaction: forcingCompaction,
      compaction: {
        model,
        llmApi,
        isHeadless,
        callbacks,
        systemMessage,
        tools,
        abortController,
      },
    });
    chatHistory = prepared.chatHistory;
    if (prepared.compacted) {
      noteCompaction(state);
      resetSectionBaselinesAfterCompaction(state, chatHistory.length);
    }
    const preApiReductionRatio = prepared.reductionRatio;
    const preApiSummarized = prepared.summarized === true;
    const previousRequestHeader = prepared.previousHeader;
    const cachePrefixVerdict = prepared.verdict;

    logger.debug("Tools prepared", {
      toolCount: tools.length,
      toolNames: tools.map((t) => ("function" in t ? t.function.name : t.type)),
    });

    if (state.coldTurn && planStepReminder) {
      const content = formatTailReminder(planStepReminder);
      if (content !== "") {
        chatHistory = appendHiddenHistoryItem(chatHistory, {
          message: { role: "user", content },
          contextItems: [],
          hidden: true,
        });
      }
    }

    // The time/runtime reminder joins the history at the tail, never by
    // rewriting earlier rows. Keeping it in the append-only history is what
    // makes every later request start with the previous request's exact bytes.
    const timeReminder = turnTimeInjector?.due();
    if (timeReminder) {
      const content = formatTailReminder(timeReminder.text);
      if (content !== "") {
        chatHistory = appendHiddenHistoryItem(chatHistory, {
          message: { role: "user", content },
          contextItems: [],
          hidden: true,
        });
      }
    }

    // The request is about to go out, which is what the next turn's cache gap is
    // measured from.
    noteRequestSent();

    // Get response from LLM
    const {
      content,
      toolCalls,
      shouldContinue,
      usage,
      loopDetection,
      terminalStop,
      terminalStopMessage,
      reasoning,
      sentHistoryLength,
      finishReason,
    } = await processStreamingResponse({
      isHeadless,
      chatHistory,
      model,
      llmApi,
      abortController,
      callbacks,
      tools,
      systemMessage,
      systemMessageUpdates: state.systemPrompt.updates,
      systemMessageUpdateAnchors: state.systemPrompt.updateAnchors,
      environmentContext,
      isCompacting,
      cachePrefixVerdict,
      cachePrefixComparison: {
        previous: previousRequestHeader,
        current: requestHeader,
      },
      agentType: runOverrides?.agentType,
      sessionId: runOverrides?.sessionId,
      systemPromptRewritten: advancedPrompt.action === "rewrite",
    });
    noteRequestCompleted(state);
    // What the provider measured for this request is the honest fullness of the
    // window; a local count of the whole history is neither measured nor cheap.
    state.contextBudget.recordRequest(
      usage?.promptTokens ?? usage?.prompt_tokens,
    );
    // Providers report snake_case usage (prompt_tokens); the record is keyed
    // camelCase, so the raw payload has to be normalized here or the readout
    // below never sees a measurement.
    noteMeasuredRequest(
      promptCacheKey,
      { promptTokens: usage?.promptTokens ?? usage?.prompt_tokens },
      {
        historyLength: sentHistoryLength ?? chatHistory.length,
      },
    );

    const outcome = classifyRoundOutcome({
      aborted: abortController?.signal.aborted === true,
      abortReason: abortController?.signal.reason,
      terminalStop,
      loopDetection,
      overflowRecoveries: state.overflowRecoveries,
      maxOverflowRecoveries: OVERFLOW_RECOVERIES,
    });

    if (outcome.kind === "abort") {
      // The user stopped the turn; a background summary that is still
      // preparing would keep spending tokens for up to its preparation
      // timeout with nobody left to use the result.
      try {
        cancelAsyncCompaction();
      } catch {
        // No engine session to look the summary up on (headless, tests).
      }
      fullResponse += content;
      finalResponse = updateFinalResponse(
        content,
        false,
        isHeadless,
        finalResponse,
      );
      handleContentDisplay(content, callbacks, isHeadless);
      await handleToolCalls({
        toolCalls: [],
        chatHistory,
        content,
        callbacks,
        isHeadless,
        isCompacting,
        usage,
        reasoning,
      });
      return finish(outcome.reason);
    }

    // A refusal for length is the one fault the agent can fix by changing what
    // it sends: compact, then spend the same round again. Retrying without
    // shrinking is what the old path did by throwing, which is why an oversized
    // history ended the turn instead of recovering.
    if (outcome.kind === "overflow") {
      if (outcome.exhausted) {
        throw new Error(
          t("stream.contextLengthExceededAfterCompactions", {
            count: state.overflowRecoveries,
            reason: terminalStopMessage ?? t("stream.providerRefusedRequest"),
          }),
        );
      }
      noteOverflowRecovery(state, OVERFLOW_RECOVERIES);
      logger.warn("Context window overflow: compacting and retrying", {
        attempt: state.overflowRecoveries,
        maxAttempts: OVERFLOW_RECOVERIES,
        error: terminalStopMessage,
      });
      callbacks?.onSystemMessage?.(
        `Context window overflow: compacting the conversation and retrying (${state.overflowRecoveries}/${OVERFLOW_RECOVERIES}).`,
      );
      continue;
    }

    // Retry only while this kind of fault still has budget. Once the budget is
    // gone the turn ends, because retrying an unchanging fault only spends
    // tokens to arrive at the same place.
    if (outcome.kind === "terminal") {
      if (state.terminalStops.shouldRetry(outcome.stop)) {
        logger.debug("Retrying round after early stream end", {
          kind: outcome.stop,
          attempt: state.terminalStops.retriesUsed(outcome.stop),
        });
        continue;
      }
      return finish("stream_stall");
    }

    if (outcome.kind === "loop") {
      logger.warn("Repetitive output detected", {
        kind: outcome.detection.kind,
        repetitions: outcome.detection.repetitions,
        fingerprint: outcome.detection.fingerprint,
      });
      return finish("loop_detected");
    }

    // A length finish is a truncated reply, not a completed one. Pure text
    // is continued, truncated tool calls are voided unexecuted and re-emitted
    // by the model, and a spent recovery budget ends the turn as truncated.
    // When the truncation came from context squeeze - the input already past
    // the dynamic trigger, so `max_tokens` was clamped to what remained -
    // the next round compacts first instead of continuing into the same wall.
    const lengthRecovery = classifyLengthFinish({
      finishReason,
      toolCallCount: toolCalls.length,
      state: state.lengthRecovery,
    });
    if (lengthRecovery.kind !== "none") {
      const promptTokens = usage?.promptTokens ?? usage?.prompt_tokens;
      if (
        typeof promptTokens === "number" &&
        promptTokens >
          resolveDynamicCompactionBudget(getModelContextLimit(model))
            .compactAtTokens
      ) {
        state.forceNextCompaction = true;
      }
      fullResponse += content;
      handleContentDisplay(content, callbacks, isHeadless);

      if (lengthRecovery.kind === "exhausted") {
        const attempts =
          state.lengthRecovery.textContinuations +
          state.lengthRecovery.toolRetries;
        const notice = lengthTruncationNotice(attempts);
        logger.warn("Length recovery budget spent; turn ends truncated", {
          attempts,
          withToolCalls: lengthRecovery.withToolCalls,
        });
        callbacks?.onSystemMessage?.(notice);
        if (lengthRecovery.withToolCalls) {
          chatHistory = voidTruncatedToolCalls({
            toolCalls,
            chatHistory,
            content,
            usage,
            reasoning,
          });
        } else {
          await handleToolCalls({
            toolCalls: [],
            chatHistory,
            content: content ? `${content}\n\n[${notice}]` : `[${notice}]`,
            callbacks,
            isHeadless,
            isCompacting,
            usage,
            reasoning,
          });
          fullResponse += `\n\n[${notice}]`;
        }
        finalResponse = updateFinalResponse(
          fullResponse,
          false,
          isHeadless,
          finalResponse,
        );
        // No dedicated termination reason exists yet; stream_stall is the
        // truncated ending (non-normal, exit 1) and the notice above says
        // plainly that the cause was the output limit.
        return finish("stream_stall");
      }

      if (lengthRecovery.kind === "continue_text") {
        state.lengthRecovery.textContinuations += 1;
        continuedLengthText = true;
        logger.info("Continuing length-truncated reply", {
          attempt: lengthRecovery.attempt,
          finishReason,
        });
        callbacks?.onSystemMessage?.(
          lengthContinuationNotice(lengthRecovery.attempt),
        );
        await handleToolCalls({
          toolCalls: [],
          chatHistory,
          content,
          callbacks,
          isHeadless,
          usage,
          reasoning,
        });
        chatHistory = appendLengthContinuation(chatHistory);
      } else {
        state.lengthRecovery.toolRetries += 1;
        callbacks?.onSystemMessage?.(
          lengthToolRetryNotice(lengthRecovery.attempt),
        );
        chatHistory = voidTruncatedToolCalls({
          toolCalls,
          chatHistory,
          content,
          usage,
          reasoning,
        });
      }
      if (state.budget.recordStep() === "steps_exhausted") {
        return finish("max_steps");
      }
      await callbacks?.onRoundBoundary?.();
      continue;
    }
    // A round that finished inside the output budget clears the recovery
    // counters: the next truncation is a new incident, not a continuation
    // of this one.
    state.lengthRecovery.textContinuations = 0;
    state.lengthRecovery.toolRetries = 0;

    // Nothing visible came back. Classifying what kind of nothing it was is
    // what separates a content filter (do not retry) from a reasoning-only
    // reply or an upstream flake (retry with the right nudge). A round that
    // does produce an answer or a tool call clears the retry budget so a
    // later incident starts fresh.
    const emptyClassification = classifyEmptyResponse({
      content,
      reasoning,
      toolCallCount: toolCalls.length,
      finishReason,
    });
    if (emptyClassification.kind !== "not_empty") {
      handleContentDisplay(content, callbacks, isHeadless);
      const kind = emptyClassification.kind;

      if (!emptyClassification.retryable) {
        const notice = emptyResponseTerminalNotice(kind);
        logger.warn("Model returned an empty reply; not retrying", {
          kind,
          finishReason,
        });
        callbacks?.onSystemMessage?.(notice);
        return finish(
          kind === "content_filter" ? "content_filtered" : "empty_response",
        );
      }

      if (state.emptyResponse.retries >= MAX_EMPTY_RESPONSE_RETRIES) {
        const notice = emptyResponseTerminalNotice(kind);
        logger.warn("Empty-response recovery budget spent", {
          kind,
          attempts: state.emptyResponse.retries,
          finishReason,
        });
        callbacks?.onSystemMessage?.(notice);
        // A clean stop with nothing in it is still a completed round as far
        // as callers are concerned: headless JSON consumers treat an empty
        // answer as a document, not a failure. The other retryable kinds are
        // incomplete replies and do end the turn as failures.
        return finish(
          kind === "transient_empty" ? "no_tool_calls" : "empty_response",
        );
      }

      state.emptyResponse.retries += 1;
      const attempt = state.emptyResponse.retries;
      logger.info("Recovering from an empty model reply", {
        kind,
        attempt,
        finishReason,
        hadReasoning: Boolean(reasoning?.trim()),
      });
      callbacks?.onSystemMessage?.(
        emptyResponseRetryNotice(kind, attempt, MAX_EMPTY_RESPONSE_RETRIES),
      );
      const nudge = emptyResponseNudge(kind);
      if (nudge) {
        chatHistory = appendHiddenHistoryItem(chatHistory, {
          message: { role: "user", content: nudge },
          contextItems: [],
          hidden: true,
        });
      }
      if (state.budget.recordStep() === "steps_exhausted") {
        return finish("max_steps");
      }
      await callbacks?.onRoundBoundary?.();
      continue;
    }
    state.emptyResponse.retries = 0;

    fullResponse += content;

    // Update final response based on mode. A continued answer's segments
    // are one reply, so the headless final is the whole of it, not only
    // the last segment.
    finalResponse =
      continuedLengthText && !shouldContinue
        ? fullResponse
        : updateFinalResponse(
            content,
            shouldContinue,
            isHeadless,
            finalResponse,
          );

    // Handle content display
    handleContentDisplay(content, callbacks, isHeadless);

    // Handle tool calls and check for early return. This updates history via ChatHistoryService.
    const outcomeBatch = ++toolBatch;
    const shouldReturn = await handleToolCalls({
      toolCalls,
      chatHistory,
      content,
      // A list nobody updates is a list that lies, so after ten tool calls
      // without a Todo update the reminder rides the next tool result - the
      // request tail, not the cached prefix. The context notice shares the
      // channel for the same reason.
      callbacks: {
        ...callbacks,
        onTailReminder: (toolName, argumentsJson) => {
          const notes = [
            // Same source as every other window read: the model-level
            // contextLength must reach the context notice too, not just
            // defaultCompletionOptions.
            state.contextBudget.reminder(getModelContextLimit(model)),
            state.todoReminder.recordToolResult(
              toolName,
              readTodoState().todos,
            ),
            state.repeatCallGuard.record(toolName, argumentsJson),
          ].filter((note): note is string => Boolean(note));
          return notes.length > 0 ? notes.join("\n\n") : undefined;
        },
      },
      isHeadless,
      isCompacting,
      usage,
      reasoning,
      permissions: runOverrides?.permissions,
      canDelegate: runOverrides?.canDelegate,
      llmApi,
      model,
      signal: abortController?.signal,
      onToolOutcome: (toolName, succeeded, error, details) => {
        verification?.observe(toolName, succeeded, details, outcomeBatch);
        const notice = state.toolFailures.record(toolName, succeeded, error);
        if (notice) {
          logger.warn("Tool repeatedly failing", {
            tool: notice.toolName,
            consecutiveFailures: notice.consecutiveFailures,
            lastError: notice.lastError,
          });
          // The reminder rides in the failing call's own tool result, so the
          // model reads the change-course guidance exactly where it would
          // otherwise retry the identical call.
          return t("loop.toolFailureNotice", {
            tool: notice.toolName,
            count: notice.consecutiveFailures,
            error: notice.lastError,
          });
        }
        return undefined;
      },
    });

    if (shouldReturn) {
      return finish("tool_stop");
    }

    // After tool execution, validate that we haven't exceeded context limit
    const postToolResult = await handlePostToolValidation(
      toolCalls,
      chatHistory,
      {
        model,
        llmApi,
        isCompacting,
        isHeadless,
        callbacks,
        systemMessage,
        tools,
        abortController,
      },
    );
    chatHistory = postToolResult.chatHistory;
    if (postToolResult.wasCompacted) {
      noteCompaction(state);
      resetSectionBaselinesAfterCompaction(state, chatHistory.length);
    }
    const postToolReductionRatio = postToolResult.reductionRatio;

    // Normal auto-compaction check at 80% threshold
    const compactionResult = await handleNormalAutoCompaction(
      chatHistory,
      shouldContinue,
      {
        model,
        llmApi,
        isCompacting,
        isHeadless,
        callbacks,
        systemMessage,
        tools,
        abortController,
      },
    );
    chatHistory = compactionResult.chatHistory;
    if (compactionResult.wasCompacted) {
      noteCompaction(state);
      resetSectionBaselinesAfterCompaction(state, chatHistory.length);
    }

    // A compaction is only progress if it actually removed something. The
    // model call it spent is real either way, so one that barely shrank the
    // history leaves the next round just as expensive as this one.
    // Reported by the helpers themselves, because only they know what their
    // compaction actually removed.
    const reductionRatio =
      compactionResult.reductionRatio ??
      postToolReductionRatio ??
      preApiReductionRatio;
    // The session's reduction buckets answer "what does compaction buy" as a
    // distribution. The round's one merged ratio is what the budget judges, so
    // it is also what the bucket counts, keeping both accounts about the same
    // compaction.
    if (state.compactionOccurred && reductionRatio !== undefined) {
      trackCompactionReduction(reductionRatio);
    }
    // Only a round that actually ran a summarization counts toward the
    // compaction circuit. In-place tool-result trimming rewrites the history
    // too, but spends no model call and often removes very little, so charging
    // it as a failed compaction would end a healthy turn after three ordinary
    // tool rounds.
    const compactionSummarized =
      preApiSummarized ||
      postToolResult.summarized === true ||
      compactionResult.summarized === true;
    const compactionWasWorthwhile =
      state.compactionOccurred && compactionSummarized
        ? state.budget.recordCompaction(reductionRatio)
        : true;

    // Once summarization has failed this many times the context is not going to
    // recover on its own, and each retry spends another summarization call.
    if (
      state.compactionOccurred &&
      compactionSummarized &&
      state.budget.compactionCircuitOpen
    ) {
      return finish("compaction_circuit_open");
    }

    // Charge the round to the budget. A round that ran a tool moved the task
    // forward, however short the model's own output was, so only the round
    // ceiling can end the turn here.
    const budgetState = state.budget.recordStep();
    if (budgetState === "steps_exhausted") {
      return finish("max_steps");
    }

    // If compaction happened during this turn and we're about to stop,
    // automatically send a continuation message to keep the agent going
    // Only a summarization checkpoint is worth continuing for. In-place
    // tool-result trimming rewrites old rows on ordinary tool rounds and must
    // not turn a finished answer into another round.
    const autoContinueResult = handleAutoContinuation(
      state.compactionOccurred && compactionSummarized,
      shouldContinue,
      chatHistory,
      compactionWasWorthwhile,
    );
    chatHistory = autoContinueResult.chatHistory;
    const shouldAutoContinue = autoContinueResult.shouldAutoContinue;

    // Reset flag to avoid infinite continuation
    if (shouldAutoContinue) {
      state.compactionOccurred = false;
    }

    // Check if we should continue (skip the end if auto-continuing after
    // compaction). Goes through finish so the caller still learns the turn
    // ended, rather than the loop breaking quietly.
    if (!shouldContinue && !shouldAutoContinue) {
      if (verification) {
        const decision = verification.decide();
        if (decision.kind === "failed") {
          return finish("verification_failed");
        }
        if (decision.kind === "prompt") {
          const content = formatTailReminder(decision.prompt);
          if (content !== "") {
            chatHistory = appendHiddenHistoryItem(chatHistory, {
              message: { role: "user", content },
              contextItems: [],
              hidden: true,
            });
          }
          await callbacks?.onRoundBoundary?.();
          continue;
        }
      }
      return finish("no_tool_calls");
    }

    // A message the user queued while the tools ran is delivered here: the
    // tool batch is committed, so appending it now cannot split it, and the
    // next request carries the message in the same turn. The surface owns the
    // append (formatting, images, hooks); a headless run has no surface and
    // so no callback.
    await callbacks?.onRoundBoundary?.();
  }
}
