import { Editor, JSONContent } from "@tiptap/react";
import { ChatHistoryItem, InputModifiers } from "core";
import { renderChatMessage } from "core/util/messageContent";
import {
  segmentToolEntries,
  type ToolSegmentEntry,
  type TranscriptBlock,
} from "core/util/toolAggregation";
import {
  Fragment,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { ErrorBoundary } from "react-error-boundary";
import { Button, lightGray, vscBackground } from "../../components";
import { useFindWidget } from "../../components/find/FindWidget";
import ThinkingBlockPeek from "../../components/mainInput/belowMainInput/ThinkingBlockPeek";
import { ContextItemsPeek } from "../../components/mainInput/belowMainInput/ContextItemsPeek";
import { RulesPeek } from "../../components/mainInput/belowMainInput/RulesPeek";
import { MessageAttachmentParts } from "../../components/AttachmentPartView";
import TntInputBox from "../../components/mainInput/TntInputBox";
import StyledMarkdownPreview from "../../components/StyledMarkdownPreview";
import {
  ContextUsageButton,
  ContextUsagePanel,
} from "../../components/gui/ContextUsagePanel";
import StepContainer from "../../components/StepContainer";
import { TabBar } from "../../components/TabBar/TabBar";
import { IdeMessengerContext } from "../../context/IdeMessenger";
import { useWebviewListener } from "../../hooks/useWebviewListener";
import { useAppDispatch, useAppSelector } from "../../redux/hooks";
import {
  selectDoneApplyStates,
  selectPendingToolCalls,
} from "../../redux/selectors/selectToolCalls";
import {
  cancelToolCall,
  ChatHistoryItemWithMessageId,
  LocalCommandMessage,
  newSession,
  updateToolCallOutput,
} from "../../redux/slices/sessionSlice";
import {
  editorPlainText,
  parseSystemCommandInput,
} from "../../util/systemCommands";
import { streamEditThunk } from "../../redux/thunks/edit";
import { streamResponseThunk } from "../../redux/thunks/streamResponse";
import { isJetBrains, isMetaEquivalentKeyPressed } from "../../util";
import { ToolCallDiv } from "./ToolCallDiv";
import { PendingQuestionCard } from "./ToolCallDiv/PendingQuestionCard";
import type { ToolGroupThinking } from "./ToolCallDiv/utils";
import ResponseActions from "../../components/StepContainer/ResponseActions";

import { useStore } from "react-redux";
import FeedbackDialog from "../../components/dialogs/FeedbackDialog";

import { DeprecationBanner } from "../../components/DeprecationBanner";
import { EditedFilesCard } from "../../components/gui/EditedFilesCard";
import { collectEditedFiles } from "../../util/collectEditedFiles";
import {
  UI_SETTING_DEFAULTS,
  useSettingsMirror,
} from "../../util/settingsMirror";
import { FatalErrorIndicator } from "../../components/config/FatalErrorNotice";
import InlineErrorMessage from "../../components/mainInput/InlineErrorMessage";
import { resolveEditorContent } from "../../components/mainInput/TipTapEditor/utils/resolveEditorContent";
import { messageTextOnly } from "../../util/attachments";
import { setDialogMessage, setShowDialog } from "../../redux/slices/uiSlice";
import { RootState } from "../../redux/store";
import { cancelStream } from "../../redux/thunks/cancelStream";
import { getLocalStorage, setLocalStorage } from "../../util/localStorage";
import { ExploreDialogWatcher } from "./ExploreDialogWatcher";
import { useAutoScroll } from "./useAutoScroll";
import { WorkflowPanel } from "../../components/workflow/WorkflowPanel";
import { WorkflowStream } from "../../components/workflow/WorkflowStream";
import { useWorkflowEvents } from "../../hooks/useWorkflowEvents";
import { translate, useTranslation } from "../../i18n";
import { isEditorAgentSurface } from "../../util/agentSurface";
import { AgentContextBar } from "../../components/agentPanel/AgentContextBar";
import { AgentEditorChips } from "../../components/agentPanel/AgentEditorChips";

function formatRelativeTime(timestamp?: number): string | undefined {
  if (!timestamp) {
    return undefined;
  }
  const diff = Date.now() - timestamp;
  if (diff < 60_000) {
    return translate("chat.justNow");
  }
  if (diff < 3_600_000) {
    return translate("chat.minutesAgo", { n: Math.floor(diff / 60_000) });
  }
  if (diff < 86_400_000) {
    return translate("chat.hoursAgo", { n: Math.floor(diff / 3_600_000) });
  }
  return translate("chat.daysAgo", { n: Math.floor(diff / 86_400_000) });
}

function isTruncatedResponse(content: string): boolean {
  const text = content.trim();
  if (!text) {
    return false;
  }
  const endingPunctuation = [".", "?", "!", "```", ":", "。", "？", "！", "…"];
  return !(
    endingPunctuation.some((p) => text.endsWith(p)) ||
    /\p{Emoji}/u.test(text.slice(-2))
  );
}

// A turn ends at the next user message or the end of the transcript; the
// hidden tool and thinking rows between assistant steps do not end it.
function isEndOfTurn(history: ChatHistoryItem[], index: number): boolean {
  for (let i = index + 1; i < history.length; i++) {
    const role = history[i].message.role;
    if (role === "tool" || role === "thinking") {
      continue;
    }
    return role === "user";
  }
  return true;
}

/** The thinking riding on one history item, for the aggregate line. */
function thinkingOf(item: ChatHistoryItem): ToolGroupThinking | undefined {
  const reasoning = item.reasoning;
  if (reasoning?.text?.trim()) {
    const active = !!reasoning.active && !reasoning.endAt;
    return {
      text: reasoning.text,
      hasThinking: true,
      thinkingActive: active,
      thinkingStartAt: active ? reasoning.startAt : null,
      thinkingMs:
        reasoning.endAt && reasoning.endAt > reasoning.startAt
          ? reasoning.endAt - reasoning.startAt
          : null,
    };
  }
  if (item.message.role === "thinking") {
    const text = renderChatMessage(item.message);
    if (text.trim() || item.message.redactedThinking) {
      return { text, hasThinking: true, thinkingMs: null };
    }
  }
  return undefined;
}

function segmentEntryOf(item: ChatHistoryItem): ToolSegmentEntry {
  const thinking = thinkingOf(item);
  return {
    role: item.message.role,
    hasText:
      item.message.role === "assistant" || item.message.role === "user"
        ? renderChatMessage(item.message).trim() !== ""
        : false,
    hasThinking: !!thinking,
    thinkingMs: thinking?.thinkingMs ?? null,
    thinkingStartAt: thinking?.thinkingStartAt ?? null,
    toolCount: item.toolCallStates?.length ?? 0,
  };
}

function continueGeneration() {
  window.postMessage(
    {
      messageType: "userInput",
      data: { input: " response exactly where you left off:" },
    },
    "*",
  );
}

export const MAIN_EDITOR_INPUT_ID = "main-editor-input";

function fallbackRender({ error, resetErrorBoundary }: any) {
  // Call resetErrorBoundary() to reset the error boundary and retry the render.

  return (
    <div
      role="alert"
      className="px-2"
      style={{ backgroundColor: vscBackground }}
    >
      <p>Something went wrong:</p>
      <pre style={{ color: "red" }}>{error.message}</pre>
      <pre style={{ color: lightGray }}>{error.stack}</pre>

      <div className="text-center">
        <Button onClick={resetErrorBoundary}>Restart</Button>
      </div>
    </div>
  );
}

export function Chat() {
  useTranslation();
  const dispatch = useAppDispatch();
  const ideMessenger = useContext(IdeMessengerContext);
  const reduxStore = useStore<RootState>();
  const isStreaming = useAppSelector((state) => state.session.isStreaming);
  const [stepsOpen] = useState<(boolean | undefined)[]>([]);
  const settingsMirror = useSettingsMirror();
  const usageSummary =
    (settingsMirror.settings.ui as Record<string, unknown> | undefined)
      ?.usageSummary ?? UI_SETTING_DEFAULTS.usageSummary;
  const showContextUsage = usageSummary !== "never";
  const [contextUsageOpen, setContextUsageOpen] = useState(false);
  const contextPanelOpenRequests = useAppSelector(
    (state) => state.ui.contextPanelOpenRequests,
  );
  useEffect(() => {
    if (contextPanelOpenRequests > 0) {
      setContextUsageOpen(true);
    }
  }, [contextPanelOpenRequests]);
  const mainTextInputRef = useRef<HTMLInputElement>(null);
  const stepsDivRef = useRef<HTMLDivElement>(null);
  const tabsRef = useRef<HTMLDivElement>(null);
  const history = useAppSelector((state) => state.session.history);
  const localCommandMessages = useAppSelector(
    (state) => state.session.localCommandMessages,
  );
  const visibleHistory = useMemo(
    () => history.filter((item) => item.message.role !== "system"),
    [history],
  );
  // Consecutive text-free tool steps (with an optional leading thought)
  // collapse into one aggregate line rendered at the segment's first entry;
  // the entries it absorbs render nothing of their own.
  const toolSegments = useMemo(() => {
    const heads = new Map<
      number,
      Extract<TranscriptBlock, { type: "segment" }>
    >();
    const absorbed = new Set<number>();
    for (const block of segmentToolEntries(
      visibleHistory.map(segmentEntryOf),
    )) {
      if (block.type === "segment") {
        heads.set(block.indexes[0], block);
        for (const index of block.indexes.slice(1)) {
          absorbed.add(index);
        }
      }
    }
    return { heads, absorbed };
  }, [visibleHistory]);
  const turnEditedFiles = useMemo(() => {
    const byTurnEnd = new Map<number, ReturnType<typeof collectEditedFiles>>();
    let turnStart = 0;

    visibleHistory.forEach((item, index) => {
      if (item.message.role === "user") {
        turnStart = index;
      }
      const next = visibleHistory[index + 1];
      const endsTurn = !next || next.message.role === "user";
      if (endsTurn && item.message.role === "assistant") {
        const files = collectEditedFiles(
          visibleHistory.slice(turnStart, index + 1),
        );
        if (files.length) {
          byTurnEnd.set(index, files);
        }
      }
    });

    return byTurnEnd;
  }, [visibleHistory]);
  const messageTimestamps = useAppSelector(
    (state) => state.session.messageTimestamps,
  );
  const selectedChatModel = useAppSelector(
    (state) => state.config.config.selectedModelByRole.chat,
  );
  const codeToEdit = useAppSelector((state) => state.editModeState.codeToEdit);
  const isInEdit = useAppSelector((store) => store.session.isInEdit);

  const hasDismissedExploreDialog = useAppSelector(
    (state) => state.ui.hasDismissedExploreDialog,
  );
  const jetbrains = useMemo(() => {
    return isJetBrains();
  }, []);

  useAutoScroll(stepsDivRef, history);
  useWorkflowEvents();

  useEffect(() => {
    // Cmd + Backspace to delete current step
    const listener = (e: KeyboardEvent) => {
      if (
        e.key === "Backspace" &&
        (jetbrains ? e.altKey : isMetaEquivalentKeyPressed(e)) &&
        !e.shiftKey
      ) {
        void dispatch(cancelStream());
      }
    };
    window.addEventListener("keydown", listener);

    return () => {
      window.removeEventListener("keydown", listener);
    };
  }, [isStreaming, jetbrains, isInEdit]);

  const { widget, highlights } = useFindWidget(
    stepsDivRef,
    tabsRef,
    isStreaming,
  );

  const sendInput = useCallback(
    (
      editorState: JSONContent,
      modifiers: InputModifiers,
      index?: number,
      editorToClearOnSend?: Editor,
    ) => {
      const stateSnapshot = reduxStore.getState();
      const latestPendingToolCalls = selectPendingToolCalls(stateSnapshot);
      const latestPendingApplyStates = selectDoneApplyStates(stateSnapshot);
      const isCurrentlyInEdit = stateSnapshot.session.isInEdit;
      const codeToEditSnapshot = stateSnapshot.editModeState.codeToEdit;
      const selectedModelByRole =
        stateSnapshot.config.config.selectedModelByRole;
      const currentMode = stateSnapshot.session.mode;

      // Cancel all pending tool calls
      latestPendingToolCalls.forEach((toolCallState) => {
        dispatch(
          cancelToolCall({
            toolCallId: toolCallState.toolCallId,
          }),
        );
      });

      // Reject all pending apply states
      latestPendingApplyStates.forEach((applyState) => {
        if (applyState.status !== "closed") {
          ideMessenger.post("rejectDiff", applyState);
        }
      });
      const model = isCurrentlyInEdit
        ? (selectedModelByRole.edit ?? selectedModelByRole.chat)
        : selectedModelByRole.chat;

      if (!model && !isCurrentlyInEdit) {
        // System slash commands run in the host and need no model; let
        // them through to the send path, which intercepts them. When the
        // descriptor list has not loaded yet, slash input goes through
        // and the send path fetches it before deciding.
        const plainText = editorPlainText(editorState);
        const isSystemCommand =
          plainText !== undefined &&
          (parseSystemCommandInput(
            plainText.trim(),
            stateSnapshot.commands.descriptors,
          ) !== undefined ||
            (!stateSnapshot.commands.loaded &&
              plainText.trimStart().startsWith("/")));
        if (!isSystemCommand) {
          return;
        }
      } else if (!model) {
        return;
      }

      if (isCurrentlyInEdit && codeToEditSnapshot.length === 0) {
        return;
      }

      if (isCurrentlyInEdit) {
        void dispatch(
          streamEditThunk({
            editorState,
            codeToEdit: codeToEditSnapshot,
          }),
        );
      } else {
        void dispatch(streamResponseThunk({ editorState, modifiers, index }));

        if (editorToClearOnSend) {
          editorToClearOnSend.commands.clearContent();
        }
      }

      // Increment localstorage counter for popup
      const currentCount = getLocalStorage("mainTextEntryCounter");
      if (currentCount) {
        setLocalStorage("mainTextEntryCounter", currentCount + 1);
        if (currentCount === 300) {
          dispatch(setDialogMessage(<FeedbackDialog />));
          dispatch(setShowDialog(true));
        }
      } else {
        setLocalStorage("mainTextEntryCounter", 1);
      }
    },
    [dispatch, ideMessenger, reduxStore],
  );

  useWebviewListener(
    "newSession",
    async () => {
      // unwrapResult(response) // errors if session creation failed
      mainTextInputRef.current?.focus?.();
    },
    [mainTextInputRef],
  );

  // Handle partial tool call output for streaming updates
  useWebviewListener(
    "toolCallPartialOutput",
    async (data) => {
      // Update tool call output in Redux store
      dispatch(
        updateToolCallOutput({
          toolCallId: data.toolCallId,
          contextItems: data.contextItems,
        }),
      );
    },
    [dispatch],
  );

  const isLastUserInput = useCallback(
    (index: number): boolean => {
      return !history
        .slice(index + 1)
        .some((entry) => entry.message.role === "user");
    },
    [history],
  );

  const renderChatHistoryItem = useCallback(
    (item: ChatHistoryItemWithMessageId, index: number) => {
      const { message, contextItems, appliedRules, toolCallStates } = item;

      if (toolSegments.absorbed.has(index)) {
        return null;
      }

      const segment = toolSegments.heads.get(index);
      if (segment) {
        const states = segment.indexes.flatMap(
          (entryIndex) => visibleHistory[entryIndex]?.toolCallStates ?? [],
        );
        const historyIndexes = segment.indexes.flatMap((entryIndex) =>
          (visibleHistory[entryIndex]?.toolCallStates ?? []).map(
            () => entryIndex,
          ),
        );
        const thinkingText = segment.indexes
          .map((entryIndex) => thinkingOf(visibleHistory[entryIndex])?.text)
          .filter((text) => text?.trim())
          .join("\n\n");
        return (
          <div className="agent-message agent-message-assistant">
            <ToolCallDiv
              toolCallStates={states}
              historyIndex={index}
              historyIndexes={historyIndexes}
              thinking={{
                text: thinkingText || undefined,
                hasThinking: segment.hasThinking,
                thinkingMs: segment.thinkingMs,
                thinkingStartAt: segment.thinkingStartAt,
                thinkingActive: segment.thinkingStartAt != null,
              }}
            />
          </div>
        );
      }

      if (message.role === "user") {
        // Text only: attachment/image parts render below as
        // thumbnails/chips (renderChatMessage would inline placeholders).
        const text = messageTextOnly(message.content);
        return (
          <div className="agent-message agent-message-user">
            {(appliedRules?.length ?? 0) > 0 && (
              <RulesPeek appliedRules={appliedRules} />
            )}
            {(contextItems?.length ?? 0) > 0 && (
              <ContextItemsPeek
                contextItems={contextItems}
                isCurrentContextPeek={isLastUserInput(index)}
              />
            )}
            {text.trim() !== "" && (
              <StyledMarkdownPreview
                isRenderingInStepContainer
                source={text}
                itemIndex={index}
              />
            )}
            {/* Image/attachment parts are stripped from the markdown text;
                render them as thumbnails/placeholders so history (including
                attachment-only messages) stays visible. */}
            <MessageAttachmentParts content={message.content} />
          </div>
        );
      }

      if (message.role === "tool") {
        return null;
      }

      if (message.role === "assistant") {
        return (
          <div className="agent-message agent-message-assistant">
            {toolCallStates && (
              <ToolCallDiv
                toolCallStates={toolCallStates}
                historyIndex={index}
                thinking={thinkingOf(item)}
              />
            )}

            <StepContainer
              index={index}
              isLast={index === history.length - 1}
              item={item}
              hideReasoning={!!toolCallStates?.length}
            />
          </div>
        );
      }

      if (message.role === "thinking") {
        const thinkingContent = renderChatMessage(message);
        if (!thinkingContent?.trim()) {
          return null;
        }
        return (
          <div className="agent-message agent-message-assistant">
            <ThinkingBlockPeek
              content={thinkingContent}
              redactedThinking={message.redactedThinking}
              index={index}
              prevItem={index > 0 ? history[index - 1] : null}
              inProgress={index === history.length - 1 && isStreaming}
              signature={message.signature}
            />
          </div>
        );
      }

      // Default case - regular assistant message
      return (
        <div className="agent-message agent-message-assistant">
          <StepContainer
            index={index}
            isLast={index === history.length - 1}
            item={item}
          />
        </div>
      );
    },
    [
      isLastUserInput,
      history,
      stepsOpen,
      isStreaming,
      visibleHistory,
      toolSegments,
    ],
  );

  const renderLocalCommandMessage = useCallback(
    (msg: LocalCommandMessage) => (
      <div
        key={msg.id}
        className="agent-message agent-message-assistant"
        data-local-command-message={msg.error ? "error" : "message"}
      >
        <div className={msg.error ? "text-error" : undefined}>
          <StyledMarkdownPreview isRenderingInStepContainer source={msg.text} />
        </div>
      </div>
    ),
    [],
  );

  const isEmpty = history.length === 0 && localCommandMessages.length === 0;
  const editorSurface = isEditorAgentSurface();

  const composerNode = (
    <div className="agent-composer-wrap">
      {contextUsageOpen && showContextUsage && (
        <div className="agent-context-overlay">
          <ContextUsagePanel onClose={() => setContextUsageOpen(false)} />
        </div>
      )}
      <PendingQuestionCard />
      <TntInputBox
        isMainInput
        isLastUserInput={false}
        composerEmpty={isEmpty}
        onEnter={(editorState, modifiers, editor) =>
          sendInput(editorState, modifiers, undefined, editor)
        }
        inputId={MAIN_EDITOR_INPUT_ID}
        contextButton={
          !isEmpty && showContextUsage ? (
            <ContextUsageButton
              open={contextUsageOpen}
              onToggle={() => setContextUsageOpen((value) => !value)}
            />
          ) : undefined
        }
      />
    </div>
  );

  return (
    <div
      className="agent-shell"
      data-empty={isEmpty}
      data-surface={editorSurface ? "editor" : undefined}
    >
      <div className="agent-navbar-row">
        {!isInEdit && <TabBar ref={tabsRef} />}
        {widget}
      </div>
      <div className="agent-main">
        {!isInEdit && <WorkflowPanel />}
        <section className="agent-conversation" ref={stepsDivRef}>
          {!isEmpty && <DeprecationBanner dismissable={true} />}
          {!isEmpty && highlights}

          {isEmpty
            ? null
            : visibleHistory.map((item, index: number) => {
                const editedFiles = turnEditedFiles.get(index);
                const isLastVisible = index === visibleHistory.length - 1;
                const isAssistant = item.message.role === "assistant";
                const showsActions =
                  isAssistant &&
                  !isStreaming &&
                  isEndOfTurn(visibleHistory, index) &&
                  (!!item.toolCallStates ||
                    renderChatMessage(item.message).trim() !== "");
                const timestamp = formatRelativeTime(
                  messageTimestamps?.[item.message.id],
                );
                return (
                  <Fragment key={item.message.id}>
                    {localCommandMessages
                      .filter((msg) => msg.anchor === index)
                      .map(renderLocalCommandMessage)}
                    <div className={isAssistant ? "agent-turn" : undefined}>
                      <ErrorBoundary
                        FallbackComponent={fallbackRender}
                        onReset={() => {
                          dispatch(newSession());
                        }}
                      >
                        {renderChatHistoryItem(item, index)}
                      </ErrorBoundary>
                      {editedFiles && !(isStreaming && isLastVisible) && (
                        <EditedFilesCard files={editedFiles} />
                      )}
                      {showsActions && (
                        <div className="agent-message-actions-row">
                          <ResponseActions
                            isTruncated={isTruncatedResponse(
                              renderChatMessage(item.message),
                            )}
                            onContinueGeneration={continueGeneration}
                            index={index}
                            item={item}
                            isLast={isLastVisible}
                          />
                          {timestamp && (
                            <span className="agent-message-time">
                              {timestamp}
                            </span>
                          )}
                        </div>
                      )}
                      {isLastVisible && <InlineErrorMessage />}
                    </div>
                  </Fragment>
                );
              })}
          {!isEmpty &&
            localCommandMessages
              .filter((msg) => msg.anchor >= visibleHistory.length)
              .map(renderLocalCommandMessage)}
          {/* Workflow confirm/run cards + local completion notices live in
              the conversation stream; notices are GUI-only and never enter
              session history / model context. */}
          <WorkflowStream />
        </section>
      </div>

      <footer className="agent-footer">
        {editorSurface && isEmpty ? (
          <div className="agent-editor-center">
            <AgentContextBar />
            {composerNode}
            <AgentEditorChips />
          </div>
        ) : editorSurface ? (
          <div className="agent-editor-bottom">
            {composerNode}
            <AgentContextBar compact />
          </div>
        ) : (
          composerNode
        )}
        <div style={{ pointerEvents: isStreaming ? "none" : "auto" }}>
          <FatalErrorIndicator />
          {!hasDismissedExploreDialog && <ExploreDialogWatcher />}
        </div>
      </footer>
    </div>
  );
}
