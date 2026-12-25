import { currentPromptCacheKey } from "core/cache/promptCacheKey.js";
import { findCompactionIndex } from "core/compaction/index.js";
import {
  fireSessionEnd,
  fireSessionStart,
  fireStop,
  fireUserPromptSubmit,
  takeSessionStartContext,
} from "core/hooks/fireHook.js";
import { t } from "core/i18n/index.js";
import type { ChatHistoryItem, Session } from "core/index.js";
import type { QuizItemAnswer } from "core/services/QuizService.js";
import { restoreFilesAfterMessage } from "core/session/checkpoints.js";
import {
  createSession,
  resumeSession,
  takeSessionLeaseConflict,
  getCurrentSessionId,
  updateSessionHistory,
} from "core/session/index.js";
import {
  createWorkspaceCheckpoint,
  shouldAutoCheckpoint,
} from "core/session/workspaceCheckpoints.js";
import { cancelAsyncCompaction } from "core/stream/streamChatResponse.autoCompaction.js";
import { summarizeWithEngine } from "core/stream/summarizeWithEngine.js";
import { clearSeriesSectionBaselines } from "core/stream/systemPromptSeries.js";
import { beginTurnUsage, endTurnUsage } from "core/stream/usageTelemetry.js";
import { stopAllBackgroundSubagents } from "core/subagent/backgroundRuns.js";
import { telemetryService } from "core/telemetry/telemetryService.js";
import { ALL_BUILT_IN_TOOLS } from "core/tools/allBuiltIns.js";
import { logger } from "core/util/log.js";
import { formatError } from "core/utils/formatError.js";
import { composeServedPrompt } from "core/utils/promptNotes.js";
import { useApp } from "ink";
import { useEffect, useRef, useState } from "react";

import { describeChangedFiles } from "../../agent/changedFiles.js";
import { takeExplorationNote } from "../../agent/explorationNote.js";
import { carryBranchSummary } from "../../compaction/branchSummary.js";
import { describeContextBudget } from "../../compaction/contextBudget.js";
import { consolidateMemoryAfterTurn } from "../../memory/sessionConsolidation.js";
import { interactionBroker } from "../../permissions/interactionBroker.js";
import { liveHub } from "../../protocol/liveHub.js";
import { services } from "../../services/index.js";
import { turnRunnerService } from "../../services/TurnRunnerService.js";
import type { BranchMove } from "../../session/branchSwitch.js";
import { moveToTreeEntry } from "../../session/branchSwitch.js";
import { generatePromptSuggestion } from "../../session/promptSuggestionGenerator.js";
import { messageQueue, QueuedMessage } from "../../stream/messageQueue.js";
import { runtimeContextNote } from "../../subagent/runtimeContextNote.js";
import { handleSlashCommands } from "../commands/index.js";
import { requestComposerDraft } from "../composerDraft.js";
import { notifyTurnComplete } from "../notify.js";

import {
  handleAutoCompaction,
  handleCompactCommand,
} from "./useChat.compaction.js";
import {
  formatMessageWithFiles,
  handleSpecialCommands,
  initChatHistory,
  processSlashCommandResult,
  trackUserMessage,
} from "./useChat.helpers.js";
import {
  applyInterrupt,
  applyRollback,
  planInterruptedSettle,
} from "./useChat.interrupt.js";
import {
  handleRemoteMessage,
  handleRemotePause,
  handleRemotePermissionResponse,
} from "./useChat.remote.helpers.js";
import { setupRemoteSync } from "./useChat.remote.sync.js";
import { handleBashModeProcessing } from "./useChat.shellMode.js";
import {
  createStreamCallbacks,
  executeStreaming,
} from "./useChat.stream.helpers.js";
import {
  ActiveCommandInput,
  ActivePermissionRequest,
  ActiveQuizQuestion,
  AttachedFile,
  UseChatProps,
} from "./useChat.types.js";
/* eslint-disable max-lines */
/* eslint-disable max-statements   */

async function recordTurnCheckpoint(
  sessionId: string,
  history: ChatHistoryItem[],
): Promise<void> {
  if (!shouldAutoCheckpoint()) return;
  try {
    const turnIndex = history.filter(
      (item) => item.message.role === "user",
    ).length;
    await createWorkspaceCheckpoint({
      sessionId,
      workspaceDir: process.cwd(),
      turnIndex,
      label: `before turn ${turnIndex}`,
    });
  } catch (error) {
    logger.warn("Could not create a workspace checkpoint", { error });
  }
}

/**
 * One queued message as delivered by the shared drain loop. The render
 * settle stays here so the TUI paints the dequeue before the next turn
 * starts; a signal aborted before entry means the turn was stopped.
 */
export const runOneTurn = async (
  queued: QueuedMessage,
  signal: AbortSignal,
  processQueuedMessage: (
    message: string,
    imageMap?: Map<string, Buffer>,
  ) => Promise<void>,
): Promise<void> => {
  if (signal.aborted) {
    return;
  }

  logger.debug("processing queued message", { queued: queued.message });
  await new Promise((resolve) => setTimeout(resolve, 100));
  await processQueuedMessage(queued.message, queued.imageMap);
};

/**
 * Bridges stop requests from other surfaces to the TUI's interrupt path. The
 * hook registers `handleInterrupt` through this so a web stop button truncates
 * the in-flight turn the same way Esc does; the ref indirection keeps the
 * handler reading current hook state, not the mount-time closure.
 */
export const registerStopRequestListener = (
  getHandleInterrupt: () => () => void,
): (() => void) => {
  return turnRunnerService.onStopRequest(() => getHandleInterrupt()());
};

export function useChat({
  assistant,
  model,
  llmApi,
  initialPrompt,
  resume,
  sessionId,
  fork,
  maxSteps,
  additionalRules,
  additionalPrompts,
  onShowModelSelector,
  onShowUpdateSelector,
  onShowThemeSelector,
  onShowConfigSelector,
  onShowMCPSelector,
  onShowMcpMarketplace,
  onShowPluginsBrowser,
  onShowUsageScreen,
  onShowSkillsBrowser,
  onShowSessionSelector,
  onShowSubagentsSelector,
  onShowTreeSelector,
  onShowTeamTasksSelector,
  onLoadSession,
  onShowJobsSelector,
  onShowTaskBoard,
  onShowExportSelector,
  onClear,
  onRefreshStatic,
  isRemoteMode = false,
  remoteUrl,
  remoteToken,
  isReadOnlySession = false,
  onShowDiff,
  onShowStatusMessage,
}: UseChatProps) {
  const { exit } = useApp();

  // Track service subscription
  const serviceListenerCleanupRef = useRef<null | (() => void)>(null);
  const lastAssistantTextRef = useRef<string | null>(null);
  const lastUserMessageRef = useRef<string | null>(null);
  // The state setter lags a frame behind; the command gate needs the truth
  // the moment a mid-turn slash command submits.
  const turnRunningRef = useRef(false);

  // Store the current session
  const [currentSession, setCurrentSession] = useState<Session>(() => {
    // In remote mode, start with empty session (will be populated by polling)
    if (isRemoteMode) {
      return createSession([]);
    }

    // Fork from an existing session if fork flag is used
    if (fork) {
      const {
        loadSessionById,
        startNewSession,
      } = require("core/session/index.js");
      const sessionToFork = loadSessionById(fork);
      if (sessionToFork) {
        return startNewSession(sessionToFork.history);
      }
      // If session not found, create a new empty session
      return createSession([]);
    }

    // Load previous session if resume flag is used
    if (resume) {
      const savedSession = resumeSession(sessionId);
      if (savedSession) {
        return savedSession;
      }
      // A null resume with a recorded conflict means another window owns that
      // transcript. Starting a fresh session is right; silently pretending the
      // resume worked is not, so the reason reaches the log.
      const conflict = takeSessionLeaseConflict();
      if (conflict) {
        logger.warn("Session is open in another TNT process", conflict);
      }
    }

    // Create new session
    return createSession([]);
  });

  // Local view of history driven solely by ChatHistoryService
  const [chatHistory, setChatHistoryView] = useState<ChatHistoryItem[]>(() =>
    services.chatHistory?.isReady()
      ? services.chatHistory.getHistory()
      : currentSession.history,
  );
  // Proxy setter: apply changes to ChatHistoryService (single source of truth)
  const setChatHistory: React.Dispatch<
    React.SetStateAction<ChatHistoryItem[]>
  > = (value) => {
    const svc = services.chatHistory;
    const current = svc.getHistory();
    const next = typeof value === "function" ? (value as any)(current) : value;
    svc.setHistory(next);
  };

  // Initialize ChatHistoryService and subscribe to updates
  useEffect(() => {
    const svc = services.chatHistory;
    svc
      .initialize(currentSession, isRemoteMode)
      .then(() => {
        setChatHistoryView(svc.getHistory());
        const listener = () => {
          setChatHistoryView(svc.getHistory());
        };
        svc.on("stateChanged", listener);
        serviceListenerCleanupRef.current = () =>
          svc.off("stateChanged", listener);
      })
      .catch((error) => {
        logger.error("Failed to initialize ChatHistoryService", { error });
      });

    return () => {
      serviceListenerCleanupRef.current?.();
      serviceListenerCleanupRef.current = null;
    };
  }, []);

  const [isWaitingForResponse, setIsWaitingForResponse] = useState(false);
  // The in-progress answer, rendered from this overlay instead of the history:
  // history writes persist the session, so per-chunk updates would hit disk.
  const [streamingText, setStreamingText] = useState<string | null>(null);
  const [streamingReasoning, setStreamingReasoning] = useState<string | null>(
    null,
  );
  const [responseStartTime, setResponseStartTime] = useState<number | null>(
    null,
  );
  const [isCompacting, setIsCompacting] = useState(false);
  const [compactionStartTime, setCompactionStartTime] = useState<number | null>(
    null,
  );
  const [inputMode, setInputMode] = useState(true);
  const [, setAbortController] = useState<AbortController | null>(null);
  const [, setCompactionAbortController] = useState<AbortController | null>(
    null,
  );
  // The controllers themselves are the running-state truth for interrupts:
  // state setters lag a frame, and a stop must find the controller the
  // moment it exists - and keep finding it until the work settles, so a
  // second Esc still lands. The wrappers keep ref and state in step.
  const abortControllerRef = useRef<AbortController | null>(null);
  const compactionAbortControllerRef = useRef<AbortController | null>(null);
  const compactionRunningRef = useRef(false);
  const pendingInterruptRef = useRef(false);
  // A message is being processed (hooks, formatting, compaction) even
  // before a turn controller exists; a stop in that window records intent.
  const processingRef = useRef(false);
  const updateAbortController = (controller: AbortController | null) => {
    abortControllerRef.current = controller;
    setAbortController(controller);
  };
  const updateCompactionAbortController = (
    controller: AbortController | null,
  ) => {
    compactionAbortControllerRef.current = controller;
    compactionRunningRef.current = controller !== null;
    setCompactionAbortController(controller);
  };
  const [isChatHistoryInitialized, setIsChatHistoryInitialized] = useState(
    // If we're resuming and found a saved session, we're already initialized
    // If we're forking and found a session to fork from, we're already initialized
    // If we're in remote mode, we're initialized (will be populated by polling)
    isRemoteMode ||
      (resume && currentSession.history.length > 0) ||
      (fork && currentSession.history.length > 0),
  );

  // Capture initial rules to prevent re-initialization when rules change
  const [initialRules] = useState(additionalRules);
  const [attachedFiles, setAttachedFiles] = useState<AttachedFile[]>([]);
  const [activePermissionRequest, setActivePermissionRequest] =
    useState<ActivePermissionRequest | null>(null);
  const [activeQuizQuestion, setActiveQuizQuestion] =
    useState<ActiveQuizQuestion | null>(null);
  const [activeCommandInput, setActiveCommandInput] =
    useState<ActiveCommandInput | null>(null);
  const [compactionIndex, setCompactionIndex] = useState<number | null>(() => {
    // When resuming or forking, check for compaction markers in the loaded history
    if ((resume || fork) && currentSession.history.length > 0) {
      return findCompactionIndex(currentSession.history);
    }
    return null;
  });

  // Track interrupted state for resume functionality
  const [wasInterrupted, setWasInterrupted] = useState(false);
  /**
   * What the session dot in the status bar reports: a turn in flight, a turn
   * that failed (a dead connection, an empty balance), or an idle session.
   */
  const [turnStatus, setTurnStatus] = useState<"idle" | "running" | "error">(
    "idle",
  );

  // Track queued messages for immediate display. The queue is the authority;
  // every event resyncs from a snapshot so a remove or edit cannot leave a
  // stale row.
  const [queuedMessages, setQueuedMessages] = useState<QueuedMessage[]>(() => [
    ...messageQueue.getAllMessages(),
  ]);

  useEffect(() => {
    const sync = () => {
      setQueuedMessages([...messageQueue.getAllMessages()]);
    };

    messageQueue.on("messageQueued", sync);
    messageQueue.on("messageDequeued", sync);
    messageQueue.on("messageRemoved", sync);
    messageQueue.on("messageUpdated", sync);
    messageQueue.on("messageCleared", sync);
    sync();

    return () => {
      messageQueue.off("messageQueued", sync);
      messageQueue.off("messageDequeued", sync);
      messageQueue.off("messageRemoved", sync);
      messageQueue.off("messageUpdated", sync);
      messageQueue.off("messageCleared", sync);
    };
  }, []);

  // Set up quiz service listeners
  useEffect(() => {
    const quizSvc = services.quiz;

    const onQuestionRequested = (pending: ActiveQuizQuestion) => {
      setActiveQuizQuestion(pending);
    };

    const onQuestionAnswered = () => {
      setActiveQuizQuestion(null);
    };

    quizSvc.on("questionRequested", onQuestionRequested);
    quizSvc.on("questionAnswered", onQuestionAnswered);
    quizSvc.on("questionCancelled", onQuestionAnswered);

    return () => {
      quizSvc.off("questionRequested", onQuestionRequested);
      quizSvc.off("questionAnswered", onQuestionAnswered);
      quizSvc.off("questionCancelled", onQuestionAnswered);
    };
  }, []);

  // Set up command input listeners: a command waiting on stdin switches the
  // composer to a prompt state, and settles back to the normal input box when
  // the answer is sent or the prompt is cancelled.
  useEffect(() => {
    const inputSvc = services.commandInput;

    const onInputRequested = (pending: ActiveCommandInput) => {
      setActiveCommandInput(pending);
    };

    const onInputSettled = () => {
      setActiveCommandInput(null);
    };

    inputSvc.on("inputRequested", onInputRequested);
    inputSvc.on("inputAnswered", onInputSettled);
    inputSvc.on("inputCancelled", onInputSettled);

    return () => {
      inputSvc.off("inputRequested", onInputRequested);
      inputSvc.off("inputAnswered", onInputSettled);
      inputSvc.off("inputCancelled", onInputSettled);
    };
  }, []);

  // Clean up abort controllers on unmount
  useEffect(() => {
    return () => {
      abortControllerRef.current?.abort();
      compactionAbortControllerRef.current?.abort();
    };
  }, []);

  // Fire SessionStart once per session, then SessionEnd when the UI unmounts.
  useEffect(() => {
    const source: "startup" | "resume" = resume ? "resume" : "startup";
    fireSessionStart(source, model?.model).catch(() => {});
    return () => {
      fireSessionEnd("other").catch(() => {});
    };
  }, []);

  // Remote mode event stream and reconnectable state sync
  useEffect(() => {
    if (!isRemoteMode || !remoteUrl || process.env.NODE_ENV === "test") return;

    return setupRemoteSync({
      remoteUrl,
      token: remoteToken,
      setIsWaitingForResponse,
      setResponseStartTime,
      setActivePermissionRequest,
    });
  }, [isRemoteMode, remoteUrl, remoteToken]);

  useEffect(() => {
    // Skip initialization in remote mode or if already initialized
    if (isRemoteMode || isChatHistoryInitialized) return;

    // Initialize chat history with system message only if we don't have a session
    const initializeHistory = async () => {
      // Only add system message if we don't have any messages yet
      if (chatHistory.length === 0) {
        const history = await initChatHistory(resume, initialRules);
        setChatHistory(history);
      }
      setIsChatHistoryInitialized(true);
    };

    void initializeHistory();
    // Note: Using initialRules instead of additionalRules to prevent re-initialization
    // when rules change during the conversation
  }, [
    isRemoteMode,
    isChatHistoryInitialized,
    chatHistory.length,
    resume,
    initialRules,
  ]);

  useEffect(() => {
    // Only handle initial prompt after chat history is initialized
    // This prevents race conditions where the prompt runs before system message is loaded
    if (
      (initialPrompt || (additionalPrompts && additionalPrompts.length > 0)) &&
      isChatHistoryInitialized
    ) {
      const processPrompts = async () => {
        const { processAndCombinePrompts } =
          await import("../../utils/promptProcessor.js");
        const finalMessage = await processAndCombinePrompts(
          additionalPrompts,
          initialPrompt,
        );

        if (finalMessage) {
          await handleUserMessage(finalMessage);
        }
      };

      processPrompts().catch(console.error);
    }
  }, [initialPrompt, additionalPrompts, isChatHistoryInitialized]);

  const executeStreamingResponse = async (
    newHistory: ChatHistoryItem[],
    currentCompactionIndex: number | null,
  ) => {
    // Clean up previous abort controller if it exists
    if (
      abortControllerRef.current &&
      !abortControllerRef.current.signal.aborted
    ) {
      abortControllerRef.current.abort();
    }

    // Start streaming response
    const controller = new AbortController();
    updateAbortController(controller);
    // A stop recorded before this controller existed applies to this turn.
    if (pendingInterruptRef.current) {
      pendingInterruptRef.current = false;
      controller.abort();
    }
    setIsWaitingForResponse(true);
    setTurnStatus("running");
    turnRunningRef.current = true;
    // The per-round ledger restarts; the turn-end notice reads it once.
    beginTurnUsage();
    // The shared view learns the turn began and what it answers, the same
    // way the terminal shows the typed line (atomcode's input echo).
    liveHub.publishTurnStarted(lastUserMessageRef.current ?? "");
    setResponseStartTime(Date.now());
    setInputMode(false);
    await recordTurnCheckpoint(getCurrentSessionId(), newHistory);
    logger.debug("Starting chat response stream", {
      historyLength: newHistory.length,
    });

    // Hoisted so the interruption record below can read what the reader was
    // watching when the round died.
    let streamCallbacks: any = null;
    try {
      const baseCallbacks = createStreamCallbacks({
        setChatHistory: setChatHistory,
        setActivePermissionRequest,
        llmApi,
        model,
        onAssistantText: (text: string) => {
          lastAssistantTextRef.current = text;
        },
        onStreamingText: setStreamingText,
        onStreamingReasoning: setStreamingReasoning,
      });
      // The shared view follows the same stream the terminal renders. The
      // base callbacks stay first so the screen never depends on the hub.
      streamCallbacks = {
        ...baseCallbacks,
        onContent: (content: string) => {
          baseCallbacks.onContent?.(content);
          liveHub.publishContent(content);
        },
        onReasoning: (delta: string) => {
          baseCallbacks.onReasoning?.(delta);
          liveHub.publishReasoning(delta);
        },
        onToolStart: (
          toolName: string,
          toolArgs?: unknown,
          toolCallId?: string,
        ) => {
          baseCallbacks.onToolStart?.(toolName, toolArgs, toolCallId);
          liveHub.publishToolStarted(toolName, toolArgs, toolCallId);
        },
        onToolResult: (
          result: string,
          toolName: string,
          status: any,
          toolCallId?: string,
        ) => {
          baseCallbacks.onToolResult?.(result, toolName, status, toolCallId);
          liveHub.publishToolFinished(toolName, status, result, toolCallId);
        },
        // A message typed while the tools run is delivered at the next round
        // boundary instead of waiting for the whole turn to finish: the
        // engine is about to issue another request, so the message rides it.
        onRoundBoundary: async () => {
          const pending = messageQueue.peekNextMessage();
          if (!pending) return false;
          // A slash command is a turn-level action (processMessage decides
          // what it means); running one inside a tool batch would race the
          // stream, so it stays queued for the drain loop.
          if (pending.message.trimStart().startsWith("/")) return false;

          try {
            const promptHook = await fireUserPromptSubmit(
              pending.message,
              abortControllerRef.current?.signal,
            );
            if (promptHook.blocked) {
              onShowStatusMessage?.(
                promptHook.blockReason ?? "Blocked by UserPromptSubmit hook",
              );
              return false;
            }
            const served = composeServedPrompt(
              pending.message,
              [
                promptHook.additionalContext,
                runtimeContextNote({ model }),
                takeExplorationNote(),
              ].filter((note): note is string => Boolean(note)),
            );
            const item = await formatMessageWithFiles(
              served,
              [],
              pending.imageMap,
              pending.message,
            );
            // Dequeue by id: another consumer may have taken the entry while
            // the hook or the formatter awaited, and appending it twice would
            // duplicate the user's message.
            if (!messageQueue.removeMessage(pending.id)) return false;
            services.chatHistory.addHistoryItem(item);
            setChatHistory(services.chatHistory.getHistory());
            lastUserMessageRef.current = pending.message;
            return true;
          } catch (error) {
            logger.error(
              "Could not deliver a queued message at the round boundary",
              { error },
            );
            return false;
          }
        },
      };

      // Execute streaming chat response
      await executeStreaming({
        chatHistory: newHistory,
        model,
        llmApi,
        controller,
        streamCallbacks,
        currentCompactionIndex,
        maxSteps,
      });

      // The shared view closes the turn with the same answer it streamed,
      // plus the ledger: what this turn read, wrote and cost.
      liveHub.publishTurnCompleted({
        content: streamCallbacks?.getAccumulated()?.text ?? "",
        usage: endTurnUsage() ?? undefined,
      });

      // Save the updated session with the latest chat history that includes the assistant's reply
      // The streamCallbacks update setChatHistory during streaming, so we need to get the current state
      setChatHistory((currentHistory) => {
        const updatedSession: Session = {
          ...currentSession,
          history: currentHistory,
        };
        updateSessionHistory(currentHistory);
        setCurrentSession(updatedSession);
        logger.debug("Session saved");
        return currentHistory;
      });
    } catch (error: any) {
      // An interrupted turn is not a failure. The partial answer and the
      // reasoning the reader was watching are their transcript: record them,
      // as in the reference CLI, so the next message continues from them
      // instead of the round vanishing. A failure additionally appends the
      // error notice.
      const accumulated = streamCallbacks?.getAccumulated() ?? {
        text: "",
        reasoning: "",
      };
      if (accumulated.text || accumulated.reasoning) {
        services.chatHistory.addAssistantMessage(
          accumulated.text,
          undefined,
          undefined,
          accumulated.reasoning || undefined,
        );
      }

      if (controller.signal.aborted) {
        liveHub.publishTurnCompleted({
          interrupted: true,
          usage: endTurnUsage() ?? undefined,
        });
        setWasInterrupted(true);
      } else {
        const errorMessage = `Error: ${formatError(error)}`;
        setTurnStatus("error");
        liveHub.publishTurnFailed(errorMessage);
        endTurnUsage();
        setChatHistory((prev) => [
          ...prev,
          {
            message: {
              role: "system",
              content: errorMessage,
            },
            contextItems: [],
          },
        ]);
      }
    } finally {
      // Stop active time tracking
      if (typeof responseStartTime === "number") {
        notifyTurnComplete({
          elapsedMs: Date.now() - responseStartTime,
          text: t("notify.turnComplete"),
        });
      }
      telemetryService.stopActiveTime();
      fireStop(lastAssistantTextRef.current ?? undefined).catch(() => {});
      void consolidateMemoryAfterTurn().catch(() => {});

      // The engine has actually returned, so the interrupt settles now:
      // a turn that produced nothing hands its message back to the
      // composer, a partial answer stays. Doing this at Esc time raced
      // the engine still appending to the history being rolled back.
      if (controller.signal.aborted) {
        const accumulated = streamCallbacks?.getAccumulated() ?? {
          text: "",
          reasoning: "",
        };
        const plan = planInterruptedSettle(
          services.chatHistory.getHistory(),
          accumulated,
          lastUserMessageRef.current,
        );
        if (plan.rollbackText !== undefined) {
          setChatHistory((current) => applyRollback(current));
          if (plan.rollbackText) {
            requestComposerDraft(plan.rollbackText);
          }
          setWasInterrupted(false);
        } else if (plan.keepPartial) {
          setWasInterrupted(true);
          onShowStatusMessage?.(t("interrupted.notice"));
        }
      }
      pendingInterruptRef.current = false;

      updateAbortController(null);
      setIsWaitingForResponse(false);
      setTurnStatus("idle");
      turnRunningRef.current = false;
      setResponseStartTime(null);
      setInputMode(true);
      setStreamingText(null);
      // A turn that ends on a stall or an abort never reaches the round's
      // completion callback, so the overlay is cleared here as well.
      setStreamingReasoning(null);

      // Best-effort next-input prediction, the way a composer hint works: a
      // short forked call over the last exchange, shown only once the
      // composer is empty again. Fire-and-forget; a failure costs nothing.
      if (lastAssistantTextRef.current) {
        void generatePromptSuggestion(
          `User: ${lastUserMessageRef.current ?? ""}\nAssistant: ${lastAssistantTextRef.current.slice(0, 2000)}`,
        );
      }

      // Hand the queue to the shared drain loop. Unconditional, even when
      // empty: this is what lets a browser-enqueued message reach an idle
      // TUI. The dequeue event already removed the row from the view.
      //
      // An interrupted turn is the one exception: the reader pressed ESC to
      // stop, and a message they typed while the turn ran ("继续啊") must not
      // start a fresh turn seconds later on its own. The queue drops those,
      // but a scheduled run that fired behind the turn is not cancelled by
      // stopping it: it stays queued and drains next. Background jobs and
      // the schedules themselves are likewise untouched by an interrupt.
      if (controller.signal.aborted) {
        const remaining = messageQueue.clearMessages({
          preserveScheduled: true,
        });
        if (remaining > 0) {
          turnRunnerService.startDraining((queued, signal) =>
            runOneTurn(queued, signal, processQueuedMessage),
          );
        }
        return;
      }
      turnRunnerService.startDraining((queued, signal) =>
        runOneTurn(queued, signal, processQueuedMessage),
      );
    }
  };

  const handleSlashCommandProcessing = async (
    message: string,
  ): Promise<string | null> => {
    // Handle slash commands
    if (!assistant) {
      return message;
    }

    const commandResult = await handleSlashCommands(message, assistant);

    if (!commandResult) {
      return message;
    }

    if (commandResult.compact) {
      // Compaction rewrites the history a running turn is reading. Reached
      // mid-turn it defers back to the queue and runs at the boundary, as in
      // the reference CLI.
      if (turnRunningRef.current) {
        void messageQueue.enqueueMessage(message);
        return null;
      }
      await handleCompactCommand({
        chatHistory,
        model,
        llmApi,
        setChatHistory,
        setCompactionIndex,
        currentSession,
        setCurrentSession,
        setIsCompacting,
        setCompactionStartTime,
        setCompactionAbortController: updateCompactionAbortController,
      });
      return null;
    }

    const newInput = processSlashCommandResult({
      result: commandResult,
      chatHistory,
      setChatHistory,
      onShowModelSelector,
      onShowMCPSelector,
      onShowMcpMarketplace,
      onShowPluginsBrowser,
      onShowUsageScreen,
      onShowSkillsBrowser,
      onShowSessionSelector,
      onShowSubagentsSelector,
      onShowTreeSelector,
      onShowTeamTasksSelector,
      onLoadSession,
      onShowJobsSelector,
      onShowTaskBoard,
      onShowUpdateSelector,
      onShowThemeSelector,
      onShowConfigSelector,
      onShowExportSelector,
      onClear,
    });

    // A prompt command falls through to start a turn of its own; mid-turn
    // that would race the running stream, so it defers to the boundary too.
    if (newInput && turnRunningRef.current) {
      void messageQueue.enqueueMessage(message);
      return null;
    }

    return newInput || null;
  };

  const convertMessageContentToString = (content: any): string => {
    if (typeof content === "string") {
      return content;
    }

    // Convert MessagePart[] to string (extracting text, noting images)
    return content
      .map((part: any) => {
        if (part.type === "text") {
          return part.text;
        } else if (part.type === "imageUrl") {
          return "[Image]";
        } else if (part.type === "attachment") {
          return part.attachment.kind === "image"
            ? part.attachment.name
              ? `[Image: ${part.attachment.name}]`
              : "[Image]"
            : part.attachment.name
              ? `[File: ${part.attachment.name}]`
              : "[File]";
        }
        return "";
      })
      .join("");
  };

  /**
   * A delegated transcript records a finished run, and a missing model has
   * nothing to answer with; both block a new turn with a system note instead
   * of silently writing into the conversation or going quiet.
   */
  const refuseUnanswerableTurn = (): boolean => {
    if (isReadOnlySession) {
      setChatHistory((prev) => [
        ...prev,
        {
          message: { role: "system", content: t("subagent.readOnly") },
          contextItems: [],
        },
      ]);
      return true;
    }

    if (!model || !llmApi) {
      setChatHistory((prev) => [
        ...prev,
        {
          message: { role: "system", content: t("chat.noModelConfigured") },
          contextItems: [],
        },
      ]);
      return true;
    }

    return false;
  };

  /**
   * Stop clears queued user messages while a scheduled run queued behind the
   * turn survives and keeps draining.
   */
  const clearQueueOnInterrupt = () => {
    const remaining = messageQueue.clearMessages({ preserveScheduled: true });
    if (remaining > 0) {
      turnRunnerService.startDraining((queued, signal) =>
        runOneTurn(queued, signal, processQueuedMessage),
      );
    }
  };

  const processMessage = async (
    message: string,
    imageMap?: Map<string, Buffer>,
    isQueuedMessage: boolean = false,
    baseHistory?: ChatHistoryItem[],
  ) => {
    // An empty prompt is never a turn: without this guard, the composer's
    // interrupted-state gate would let Enter send a bare prompt (served with
    // only the session notes) to the model.
    if (!message.trim()) return;
    // An accepted submission ends the interrupted state, so the composer
    // gate stops letting empty Enters through.
    setWasInterrupted(false);
    // Use baseHistory if provided (e.g., when editing a message),
    // otherwise use current chatHistory
    const currentHistory = baseHistory ?? chatHistory;
    // Handle special commands
    const handled = await handleSpecialCommands({
      message,
      isRemoteMode,
      remoteUrl,
      remoteToken,
      exit,
      onShowDiff,
      onShowStatusMessage,
    });

    if (handled) return;

    // Handle shell mode commands (before slash commands)
    const bashProcessedMessage = await handleBashModeProcessing(message, {
      onToolPermissionRequest: (
        toolName,
        toolArgs,
        requestId,
        toolCallPreview,
      ) => {
        const tool = ALL_BUILT_IN_TOOLS.find(
          (candidate: any) => candidate.name === toolName,
        );
        setActivePermissionRequest({
          toolName,
          toolArgs,
          requestId,
          toolCallPreview,
          hasDynamicEvaluation: !!tool?.evaluateToolCallPolicy,
        });
      },
    });
    if (bashProcessedMessage === null) {
      return; // Bash command was handled and no further processing needed
    }
    message = bashProcessedMessage;

    // Handle slash commands (MUST happen before remote message handling)
    const processedMessage = await handleSlashCommandProcessing(message);
    if (processedMessage === null) {
      return; // Command was handled and no further processing needed
    }
    message = processedMessage;

    // A delegated transcript records a finished run. Slash commands above still
    // work so the user can leave it, but a new turn would silently write into
    // someone else's conversation.
    if (refuseUnanswerableTurn()) {
      return;
    }

    // Register the turn controller before the hook so Esc during a long
    // UserPromptSubmit hook aborts it instead of waiting out its timeout.
    const promptHookController = new AbortController();
    updateAbortController(promptHookController);
    if (pendingInterruptRef.current) {
      pendingInterruptRef.current = false;
      promptHookController.abort();
    }
    const promptHook = await fireUserPromptSubmit(
      message,
      promptHookController.signal,
    );
    if (promptHookController.signal.aborted) {
      requestComposerDraft(message);
      return;
    }
    if (promptHook.blocked) {
      onShowStatusMessage?.(
        promptHook.blockReason ?? "Blocked by UserPromptSubmit hook",
      );
      return;
    }
    // The session note leads, then the prompt note, then the files that moved;
    // the user's text stays last, and a note is taken once so it cannot repeat.
    // The uncomposed text is kept for the transcript: surfaces render what the
    // user typed, while the composed prompt is what the model is served.
    const userText = message;
    const hookNotes = [
      takeSessionStartContext(),
      promptHook.additionalContext,
      describeChangedFiles(),
      model ? describeContextBudget(currentHistory, model) : undefined,
      runtimeContextNote({ model }),
      takeExplorationNote(),
    ];
    message = composeServedPrompt(
      message,
      hookNotes.filter((note): note is string => Boolean(note)),
    );

    // Track telemetry
    trackUserMessage(message, model);

    // In remote mode, send message to server instead of processing locally
    if (isRemoteMode && remoteUrl) {
      const messageContentString = convertMessageContentToString(message);

      await handleRemoteMessage({
        remoteUrl,
        messageContent: messageContentString,
        token: remoteToken,
      });
      return;
    }

    // For non-queued messages, format and add to chat history
    if (isQueuedMessage) {
      // For queued messages, we need to format and add to history after compaction
      // First, format the message
      const formattedQueuedMessage = await formatMessageWithFiles(
        message,
        [], // No attached files for queued messages
        imageMap,
        userText,
      );

      // Check if auto-compacting is needed with current history
      const compactionController = new AbortController();
      updateCompactionAbortController(compactionController);
      setIsCompacting(true);
      setCompactionStartTime(Date.now());

      // Add the queued message to queue display during compaction
      const queuedMessageForDisplay: QueuedMessage = {
        id: `processing-${Date.now()}`,
        message: userText,
        imageMap,
        timestamp: Date.now(),
      };
      setQueuedMessages((prev) => [...prev, queuedMessageForDisplay]);

      let currentChatHistory, currentCompactionIndex;
      try {
        const result = await handleAutoCompaction({
          chatHistory: currentHistory,
          model,
          llmApi,
          compactionIndex,
          setChatHistory: setChatHistory,
          setCompactionIndex,
          abortController: compactionController,
        });
        currentChatHistory = result.currentChatHistory;
        currentCompactionIndex = result.currentCompactionIndex;
      } catch (error) {
        // If compaction fails, remove the queued message from display
        setQueuedMessages((prev) =>
          prev.filter((msg) => msg !== queuedMessageForDisplay),
        );
        throw error; // Re-throw to maintain error handling
      } finally {
        setIsCompacting(false);
        setCompactionStartTime(null);
        updateCompactionAbortController(null);
      }

      // An interrupted compaction is a stop: the reader cancelled the turn, so
      // neither the queued text nor a fresh stream may follow it. A scheduled
      // run queued behind it still survives and drains next.
      if (compactionController.signal.aborted) {
        clearQueueOnInterrupt();
        return;
      }

      if (pendingInterruptRef.current) {
        pendingInterruptRef.current = false;
        clearQueueOnInterrupt();
        setQueuedMessages((prev) =>
          prev.filter((msg) => msg !== queuedMessageForDisplay),
        );
        if (userText) {
          requestComposerDraft(userText);
        }
        return;
      }

      // Add the formatted queued message to history after compaction completes
      const newHistory = [...currentChatHistory, formattedQueuedMessage];
      setChatHistory(newHistory);

      // Remove the queued message from display since it's now in chat history
      setQueuedMessages((prev) =>
        prev.filter((msg) => msg !== queuedMessageForDisplay),
      );

      // Execute the streaming response with the updated history
      await executeStreamingResponse(newHistory, currentCompactionIndex);
    } else {
      // Format message with attached files and images
      logger.debug("Processing message with images", {
        hasImages: !!(imageMap && imageMap.size > 0),
        imageCount: imageMap?.size || 0,
      });
      const newUserMessage = await formatMessageWithFiles(
        message,
        attachedFiles,
        imageMap,
        userText,
      );
      logger.debug("Message formatted successfully");

      if (attachedFiles.length > 0) {
        setAttachedFiles([]);
      }

      // Check if auto-compacting is needed BEFORE adding user message
      const compactionController = new AbortController();
      updateCompactionAbortController(compactionController);
      setIsCompacting(true);
      setCompactionStartTime(Date.now());

      // Add the triggering message to queue display during compaction
      const compactionQueuedMessage: QueuedMessage = {
        id: `compacting-${Date.now()}`,
        message: userText,
        imageMap,
        timestamp: Date.now(),
      };
      setQueuedMessages((prev) => [...prev, compactionQueuedMessage]);

      let currentChatHistory, currentCompactionIndex;
      try {
        const result = await handleAutoCompaction({
          chatHistory: currentHistory,
          model,
          llmApi,
          compactionIndex,
          setChatHistory: setChatHistory,
          setCompactionIndex,
          abortController: compactionController,
        });
        currentChatHistory = result.currentChatHistory;
        currentCompactionIndex = result.currentCompactionIndex;
      } catch (error) {
        // If compaction fails, remove the triggering message from queue display
        setQueuedMessages((prev) =>
          prev.filter((msg) => msg !== compactionQueuedMessage),
        );
        throw error; // Re-throw to maintain error handling
      } finally {
        setIsCompacting(false);
        setCompactionStartTime(null);
        updateCompactionAbortController(null);
      }

      // An interrupted compaction is a stop: the message the reader typed to
      // trigger it stays unentered, exactly as ESC promises. A scheduled run
      // queued behind it still survives and drains next.
      if (compactionController.signal.aborted) {
        clearQueueOnInterrupt();
        return;
      }

      if (pendingInterruptRef.current) {
        pendingInterruptRef.current = false;
        clearQueueOnInterrupt();
        setQueuedMessages((prev) =>
          prev.filter((msg) => msg !== compactionQueuedMessage),
        );
        if (userText) {
          requestComposerDraft(userText);
        }
        return;
      }

      // Add the formatted user message to history
      const newHistory = [...currentChatHistory, newUserMessage];
      setChatHistory(newHistory);

      // Remove the triggering message from queue display since it's now in chat history
      setQueuedMessages((prev) =>
        prev.filter((msg) => msg !== compactionQueuedMessage),
      );

      // Execute the streaming response
      await executeStreamingResponse(newHistory, currentCompactionIndex);
    }
  };

  const processQueuedMessage = async (
    message: string,
    imageMap?: Map<string, Buffer>,
  ) => {
    processingRef.current = true;
    try {
      await processMessage(message, imageMap, true);
    } finally {
      processingRef.current = false;
    }
  };

  // A browser-enqueued message can arrive long after the last drain loop
  // retired, so the pipeline is registered process-wide: any surface that
  // needs the queue drained starts a loop running turns through this hook.
  // The ref indirection keeps the pipeline reading current hook state.
  const queuedPipelineRef = useRef(async (queued: QueuedMessage) => {
    await processQueuedMessage(queued.message, queued.imageMap);
  });
  queuedPipelineRef.current = async (queued: QueuedMessage) => {
    await processQueuedMessage(queued.message, queued.imageMap);
  };

  useEffect(() => {
    turnRunnerService.setDefaultRunTurn((queued, signal) =>
      runOneTurn(queued, signal, () => queuedPipelineRef.current(queued)),
    );
  }, []);

  const handleUserMessage = async (
    message: string,
    imageMap?: Map<string, Buffer>,
  ) => {
    // Use the common message processing logic
    lastUserMessageRef.current = message;
    processingRef.current = true;
    try {
      await processMessage(message, imageMap, false);
    } finally {
      processingRef.current = false;
    }
  };

  const handleInterrupt = () => {
    // In remote mode, pause the run on the server
    if (isRemoteMode && remoteUrl) {
      void handleRemotePause(remoteUrl, remoteToken);
      return;
    }

    // A background compaction summary must not keep running (and spending)
    // behind the stop, then swap the history later.
    try {
      cancelAsyncCompaction();
    } catch {
      // No engine session yet; nothing is preparing.
    }

    // Background runs belong to the session, not the turn: an explicit stop
    // ends them even when they were dispatched turns ago (or nothing is in
    // flight now). Same-turn dispatch no longer links to the turn signal.
    try {
      stopAllBackgroundSubagents(getCurrentSessionId());
    } catch {
      stopAllBackgroundSubagents();
    }

    // Local mode: abort by real running state. Display state
    // (isWaitingForResponse/isCompacting) is settled by the work's own
    // finally block when the engine actually returns - clearing it here
    // was a fake stop, and it gated away the second Esc.
    applyInterrupt(
      {
        compactionController: compactionAbortControllerRef.current,
        turnController: abortControllerRef.current,
        turnRunning: turnRunningRef.current || processingRef.current,
        compactionRunning: compactionRunningRef.current || isCompacting,
      },
      {
        clearQueue: clearQueueOnInterrupt,
        rejectPendingPermission: () => {
          if (activePermissionRequest) {
            interactionBroker.reject(activePermissionRequest.requestId);
            setActivePermissionRequest(null);
          }
        },
        recordPendingIntent: () => {
          pendingInterruptRef.current = true;
        },
      },
    );
  };

  const handleFileAttached = (filePath: string, content: string) => {
    setAttachedFiles((prev) => [...prev, { path: filePath, content }]);
  };

  const resetChatHistory = async () => {
    const newHistory = await initChatHistory(
      false, // Don't resume when resetting
      additionalRules,
    );
    setChatHistory(newHistory);
    // Clear any queued messages when resetting chat
    messageQueue.clearMessages();
  };

  const handleEditMessage = async (
    messageIndex: number,
    newContent: string,
  ) => {
    logger.debug("handleEditMessage called", {
      messageIndex,
      currentHistoryLength: chatHistory.length,
    });

    // Rewind chat history to exclude the message being edited
    const rewindedHistory = chatHistory.slice(0, messageIndex);

    logger.debug("Rewinding history for edit", {
      from: chatHistory.length,
      to: rewindedHistory.length,
    });

    // Clear any queued messages
    messageQueue.clearMessages();

    // The per-section prefix facts were measured against a history window the
    // rewind just removed, so they are dropped: the next round reinjects the
    // sections whole. Safe to call when no series or baselines exist.
    clearSeriesSectionBaselines(currentPromptCacheKey());

    // Clear attached files
    setAttachedFiles([]);

    // Put the working tree back where the conversation is about to be: every
    // file whose first edit came after the edited message is restored from its
    // checkpoint. A file the turn created is removed again.
    try {
      restoreFilesAfterMessage(
        getCurrentSessionId(),
        messageIndex,
        chatHistory,
      );
    } catch (error) {
      logger.warn("Could not restore file checkpoints for rewind", { error });
    }

    // Update the session with the rewound history
    updateSessionHistory(rewindedHistory);

    // Force refresh of the transcript to show truncated history
    if (onRefreshStatic) {
      onRefreshStatic();
    }

    // Resubmit the edited message with the rewound history as the base
    // This ensures processMessage uses the correct base history
    await processMessage(newContent, undefined, false, rewindedHistory);
  };

  /** A screen-only note in the transcript, outside the session history. */
  const appendSystemLine = (content: string) => {
    setChatHistory((prev) => [
      ...prev,
      { message: { role: "system", content }, contextItems: [] },
    ]);
  };

  /**
   * Move the conversation to another entry of the session tree.
   *
   * A move rewrites the history a running turn is reading, so mid-turn it
   * refuses instead of racing the stream. The summary of the branch being left
   * is written before the history changes, which is why the generation is
   * checked afterwards: a turn that landed in between would otherwise be
   * dropped by the checkout.
   */
  const handleTreeEntry = async (targetId: string, mode: BranchMove) => {
    if (turnRunningRef.current) {
      appendSystemLine(t("tree.busy"));
      return;
    }
    try {
      const result = await moveToTreeEntry({
        targetId,
        mode,
        carryBranch:
          model && llmApi
            ? (items: ChatHistoryItem[]) =>
                carryBranchSummary({
                  items,
                  model,
                  llmApi,
                  summarize: summarizeWithEngine,
                })
            : undefined,
      });
      messageQueue.clearMessages();
      clearSeriesSectionBaselines(currentPromptCacheKey());
      setChatHistory(result.history);
      setCompactionIndex(findCompactionIndex(result.history));
      if (mode === "derive") {
        appendSystemLine(t("tree.derived"));
      } else if (result.summaryError) {
        appendSystemLine(
          t("tree.summaryMissing", { error: result.summaryError }),
        );
      } else if (result.summarized > 0) {
        appendSystemLine(t("tree.switched", { count: result.summarized }));
      } else {
        appendSystemLine(t("tree.switchedBare"));
      }
      onRefreshStatic?.();
    } catch (error) {
      logger.warn("Moving in the session tree failed", { error, mode });
      appendSystemLine(t("tree.moveFailed", { error: formatError(error) }));
    }
  };

  const handleToolPermissionResponse = async (
    requestId: string,
    approved: boolean,
    createPolicy?: boolean,
    stopStream?: boolean,
    forSession?: boolean,
  ) => {
    // Clear the active permission request
    setActivePermissionRequest(null);

    if (isRemoteMode && remoteUrl) {
      void handleRemotePermissionResponse({
        remoteUrl,
        requestId,
        approved,
        token: remoteToken,
      });
      return;
    }

    // Send response to permission manager
    // The streamChatResponse will handle showing the appropriate message
    // through its normal onToolStart/onToolError flow
    // One decision vocabulary: the flow records session approvals and
    // persists "always" rules through the engine, so the surface only
    // answers — it does not also write policy or remember approvals.
    if (approved) {
      interactionBroker.answer(
        requestId,
        createPolicy ? "always" : forSession ? "session" : "once",
      );
    } else {
      interactionBroker.answer(requestId, stopStream ? "denyStop" : "deny");

      // If this is a "stop stream" rejection, abort the current request
      if (stopStream && abortControllerRef.current) {
        abortControllerRef.current.abort();
        setChatHistory((prev) => [
          ...prev,
          {
            message: {
              role: "system",
              content:
                "[Tool canceled - please tell TNT what to do differently]",
            },
            contextItems: [],
          },
        ]);
        // Waiting/input state settles in the turn's finally block when
        // the engine actually returns, not here.
      }
    }
  };

  const handleQuizAnswer = (
    requestId: string,
    answer: string,
    isCustomAnswer = false,
    answers?: QuizItemAnswer[],
  ) => {
    setActiveQuizQuestion(null);
    interactionBroker.answerQuestion(
      requestId,
      answer,
      isCustomAnswer,
      answers,
    );
  };

  const handleCommandInputAnswer = (requestId: string, value: string) => {
    setActiveCommandInput(null);
    services.commandInput.answerInput(requestId, value);
  };

  const handleCommandInputCancel = (requestId: string) => {
    setActiveCommandInput(null);
    services.commandInput.cancelInput(requestId);
  };

  // A stop request from another surface truncates the in-flight
  // turn the same way Esc does. The ref keeps the handler reading current
  // state rather than the mount-time closure.
  const interruptRef = useRef(handleInterrupt);
  interruptRef.current = handleInterrupt;
  useEffect(() => {
    return registerStopRequestListener(() => interruptRef.current);
  }, []);

  return {
    chatHistory,
    setChatHistory: setChatHistory,
    isWaitingForResponse,
    responseStartTime,
    isCompacting,
    compactionStartTime,
    inputMode,
    attachedFiles,
    activePermissionRequest,
    activeQuizQuestion,
    activeCommandInput,
    wasInterrupted,
    turnStatus,
    queuedMessages,
    streamingText,
    streamingReasoning,
    handleUserMessage,
    handleInterrupt,
    handleFileAttached,
    resetChatHistory,
    handleEditMessage,
    handleTreeEntry,
    handleToolPermissionResponse,
    handleQuizAnswer,
    handleCommandInputAnswer,
    handleCommandInputCancel,
  };
}
