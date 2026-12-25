import {
  ActionReducerMapBuilder,
  AsyncThunk,
  PayloadAction,
  createSelector,
  createSlice,
} from "@reduxjs/toolkit";
import { ToolPolicy } from "@tnt/terminal-security";
import { JSONContent } from "@tiptap/react";
import {
  ApplyState,
  AssistantChatMessage,
  BaseSessionMetadata,
  ChatHistoryItem,
  ChatMessage,
  ContextItem,
  ContextItemWithId,
  ContextTokenBreakdown,
  FileSymbolMap,
  McpUiState,
  MessageModes,
  PromptLog,
  RuleMetadata,
  Session,
  ThinkingChatMessage,
  Tool,
  ToolCallDelta,
  ToolCallState,
} from "core";
import type { ContextUsage } from "core/context/contextUsage";
import { mergeReasoningDetails } from "core/llm/openaiTypeConverters";
import {
  isPermissionMode,
  PERMISSION_MODES,
  type PermissionMode,
} from "core/permissions/types";
import type { AgentEvent } from "core/protocol/agentEvents";
import { NEW_SESSION_TITLE } from "core/util/constants";
import {
  renderChatMessage,
  renderContextItems,
} from "core/util/messageContent";
import { findUriInDirs, getUriPathBasename } from "core/util/uri";
import {
  projectEngineEvent,
  type ProjectedHistoryItem,
} from "../util/engineEventProjection";
import { findLastIndex } from "lodash";
import { v4 as uuidv4 } from "uuid";
import { type InlineErrorMessageType } from "../../components/mainInput/InlineErrorMessage";
import {
  NATIVE_KERNEL,
  NATIVE_KERNEL_ID,
  type AcpConfigOption,
  type AcpKernelInfo,
  type AcpKernelStateChanged,
  type AcpModesState,
  type AcpSessionState,
} from "../../components/modelSelection/acpTypes";
import {
  normalizeAskQuestions,
  type AskQuestionItem,
} from "../../pages/gui/ToolCallDiv/askQuestionModel";
import { toolCallCtxItemToCtxItemWithId } from "../../pages/gui/ToolCallDiv/utils";
import { addToolCallDeltaToState, isEditTool } from "../../util/toolCallState";
import { RootState } from "../store";
import { streamResponseThunk } from "../thunks/streamResponse";
import { findChatHistoryItemByToolCallId, findToolCallById } from "../util";

/**
 * Helper function to filter out duplicate edit/search-replace tool calls.
 * Only keeps the first occurrence of edit tools.
 *
 * We don't support multiple parallel apply calls - see tool definitions for
 * instructions we provide to models to prevent this behavior.
 */
function filterMultipleEditToolCalls(
  toolCalls: ToolCallDelta[],
): ToolCallDelta[] {
  let hasSeenEditTool = false;

  return toolCalls.filter((toolCall) => {
    if (toolCall.function?.name && isEditTool(toolCall.function?.name)) {
      if (hasSeenEditTool) {
        return false; // Skip this duplicate edit tool
      }
      hasSeenEditTool = true;
    }

    return true;
  });
}

/**
 * Initializes tool call states for a new message containing tool calls.
 * This function is called when we receive a complete message with tool calls,
 * typically in non-streaming scenarios or when processing the first chunk
 * of a streaming message that contains tool calls.
 *
 * @param message - The chat message containing tool calls to process
 * @param lastItem - The chat history item to attach tool call states to
 */
export function handleToolCallsInMessage(
  message: ChatMessage,
  lastItem: ChatHistoryItemWithMessageId,
): void {
  if (
    (message.role === "assistant" || message.role === "thinking") &&
    message.toolCalls?.length
  ) {
    // Filter out duplicate edit/search-replace tool calls - only keep the first one
    const filteredToolCalls = filterMultipleEditToolCalls(message.toolCalls);

    // Initialize tool call states for each filtered tool call in the message
    // Each tool call gets its own state to track generation/execution progress
    lastItem.toolCallStates = filteredToolCalls.map((toolCallDelta) =>
      addToolCallDeltaToState(toolCallDelta, undefined),
    );

    // Update the message's toolCalls array to reflect the processed tool calls
    // We can safely cast because we verified the role above
    const curMessage = lastItem.message as
      AssistantChatMessage | ThinkingChatMessage;
    curMessage.toolCalls = lastItem.toolCallStates.map(
      (state) => state.toolCall,
    );
  }
}

/**
 * Applies a single tool call delta to the tool call states array.
 *
 * This function handles the core logic for OpenAI-style tool call streaming where:
 * - Initial tool calls come with full details (ID, name, arguments)
 * - Subsequent argument fragments come without IDs and need to update the most recent tool call
 * - Multiple parallel tool calls can be streamed simultaneously
 *
 * @param toolCallDelta - The incoming tool call delta from the LLM stream
 * @param toolCallStates - Array of existing tool call states (modified in place)
 */
function applyToolCallDelta(
  toolCallDelta: ToolCallDelta,
  toolCallStates: ToolCallState[],
): void {
  // Find existing state by matching toolCallId - this ensures we update
  // the correct tool call even when multiple tool calls are being streamed
  let existingStateIndex = -1;

  if (toolCallDelta.id) {
    // Tool call has an ID - find by exact match
    // This handles: new tool calls or explicit updates to existing ones
    existingStateIndex = toolCallStates.findIndex(
      (state) => state.toolCallId === toolCallDelta.id,
    );
  } else {
    // No ID in delta (common in OpenAI streaming fragments)
    // Strategy: Update the most recently added tool call that's still being generated
    // This handles the pattern: initial tool call with ID, then fragments without ID
    existingStateIndex = toolCallStates.length - 1;

    // Ensure we have at least one tool call to update
    if (existingStateIndex < 0) {
      existingStateIndex = -1; // Will create new tool call
    }
  }

  const existingState =
    existingStateIndex >= 0 ? toolCallStates[existingStateIndex] : undefined;

  // Apply the delta to create an updated state (either updating existing or creating new)
  const updatedState = addToolCallDeltaToState(toolCallDelta, existingState);

  if (existingStateIndex >= 0) {
    // Update existing tool call state in place
    toolCallStates[existingStateIndex] = updatedState;
  } else {
    // Add new tool call state for a newly discovered tool call
    toolCallStates.push(updatedState);
  }
}

/**
 * Handles incremental updates to tool calls during streaming responses.
 * This function processes streaming deltas for tool calls, updating existing
 * tool call states or creating new ones as needed. It uses ID-based matching
 * to ensure tool call updates are applied to the correct tool call state.
 *
 * @param message - The streaming message chunk containing tool call deltas
 * @param lastItem - The chat history item containing existing tool call states
 */
export function handleStreamingToolCallUpdates(
  message: ChatMessage,
  lastItem: ChatHistoryItemWithMessageId,
): void {
  if (
    message.role === "assistant" &&
    message.toolCalls?.length &&
    lastItem.message.role === "assistant"
  ) {
    // Start with existing tool call states or empty array if none exist
    const existingToolCallStates = lastItem.toolCallStates || [];
    const updatedToolCallStates: ToolCallState[] = [...existingToolCallStates];

    // Filter out duplicate edit/search-replace tool calls - only keep the first one
    const filteredToolCalls = filterMultipleEditToolCalls(message.toolCalls);

    // Process each filtered tool call delta, matching by ID to update the correct state
    filteredToolCalls.forEach((toolCallDelta) => {
      applyToolCallDelta(toolCallDelta, updatedToolCallStates);
    });

    // Replace the entire tool call states array with the updated version
    lastItem.toolCallStates = updatedToolCallStates;

    // Update the message's toolCalls array to reflect current tool call states
    (lastItem.message as any).toolCalls = updatedToolCallStates.map(
      (state) => state.toolCall,
    );
  }
}

// We need this to handle reorderings (e.g. a mid-array deletion) of the messages array.
// The proper fix is adding a UUID to all chat messages, but this is the temp workaround.
export type ChatHistoryItemWithMessageId = ChatHistoryItem & {
  message: ChatMessage & { id: string };
};

/** The mode union lives in core/permissions/types (6 values). */
export type AgentPermissionMode = PermissionMode;

export const AGENT_PERMISSION_MODES: readonly AgentPermissionMode[] =
  PERMISSION_MODES;

export function isAgentPermissionMode(
  value: unknown,
): value is AgentPermissionMode {
  return isPermissionMode(value);
}

/**
 * Output of a system slash command, shown in the transcript but kept out
 * of `history` so it never reaches the model or the persisted session.
 * `anchor` is the history length when the command ran; the transcript
 * renders the message at that position as later turns append.
 */
export type LocalCommandMessage = {
  id: string;
  text: string;
  error?: boolean;
  anchor: number;
};

type SessionState = {
  lastSessionId?: string;
  isSessionMetadataLoading: boolean;
  allSessionMetadata: BaseSessionMetadata[];
  history: ChatHistoryItemWithMessageId[];
  localCommandMessages: LocalCommandMessage[];
  isStreaming: boolean;
  title: string;
  /** Session goal set via /goal; mirrored here so session saves keep it. */
  goal?: string;
  id: string;
  streamAborter: AbortController;
  mainEditorContentTrigger?: JSONContent | undefined;
  symbols: FileSymbolMap;
  mode: MessageModes;
  permissionMode?: AgentPermissionMode;
  isInEdit: boolean;
  codeBlockApplyStates: {
    states: ApplyState[];
    curIndex: number;
  };
  newestToolbarPreviewForInput: Record<string, string>;
  hasReasoningEnabled?: boolean;
  isPruned?: boolean;
  contextPercentage?: number;
  tokenBreakdown?: ContextTokenBreakdown;
  contextUsage?: ContextUsage;
  messageTimestamps?: Record<string, number>;
  inlineErrorMessage?: InlineErrorMessageType;
  compactionLoading: Record<number, boolean>; // Track compaction loading by message index
  /** A shared-engine turn is running in the extension host. */
  engineTurnActive: boolean;
  /**
   * An AskQuestion the host is blocked on, from the `question.requested`
   * engine event. Answered through `agent/questionResponse`, mirroring
   * how permission requests resolve through `agent/permissionResponse`.
   */
  pendingQuestion?: {
    requestId: string;
    questions: AskQuestionItem[];
    /** The AskQuestion tool call this ask belongs to, when the host says. */
    toolCallId?: string;
  };
  /**
   * Real start/finish stamps from engine tool events, keyed by tool call
   * id, so rows can show an honest elapsed time. Kept outside history
   * because the persisted history that replaces the live projection does
   * not carry them.
   */
  toolCallTimings?: Record<string, { startedAt?: number; finishedAt?: number }>;
  /**
   * Per-session run status from real engine events, keyed by sessionId.
   * The host runs turns per session in parallel; this is what the Agent
   * window rail dots / running counter render. Sessions never seen this
   * window session have no entry (unknown, shown as idle).
   */
  sessionRunStates: Record<
    string,
    {
      status: "running" | "completed" | "failed" | "interrupted";
      updatedAt: number;
    }
  >;
  /**
   * A stop was requested and the engine has not settled yet. The turn is
   * still active - this is the honest in-between state, instead of the UI
   * pretending the turn ended the moment stop was pressed.
   */
  engineTurnStopping: boolean;
  // ACP shell: which kernel runs this session. Native TNT by default; an
  // external kernel can only be picked before the first message, then
  // kernelLocked pins it for the life of the session.
  kernelId: string;
  kernelLocked: boolean;
  /** External kernel's dynamic config options (empty for native). */
  acpConfigOptions: AcpConfigOption[];
  acpModes: AcpModesState | null;
  acpAgentName?: string;
  /** All known kernels (native + external), from acp/listKernels. */
  kernels: AcpKernelInfo[];
  /** Last notice pushed by the host for this session, if any. */
  acpNotice?: string;
};

export const INITIAL_SESSION_STATE: SessionState = {
  messageTimestamps: {},
  isSessionMetadataLoading: false,
  allSessionMetadata: [],
  history: [],
  localCommandMessages: [],
  isStreaming: false,
  title: NEW_SESSION_TITLE,
  id: uuidv4(),
  streamAborter: new AbortController(),
  symbols: {},
  mode: "agent",
  permissionMode: "auto",
  isInEdit: false,
  codeBlockApplyStates: {
    states: [],
    curIndex: 0,
  },
  lastSessionId: undefined,
  newestToolbarPreviewForInput: {},
  compactionLoading: {},
  engineTurnActive: false,
  pendingQuestion: undefined,
  toolCallTimings: {},
  engineTurnStopping: false,
  sessionRunStates: {},
  kernelId: NATIVE_KERNEL_ID,
  kernelLocked: false,
  acpConfigOptions: [],
  acpModes: null,
  kernels: [NATIVE_KERNEL],
};

export const sessionSlice = createSlice({
  name: "session",
  initialState: INITIAL_SESSION_STATE,
  reducers: {
    addPromptCompletionPair: (
      state,
      { payload }: PayloadAction<PromptLog[]>,
    ) => {
      if (!state.history.length) {
        return;
      }

      const lastMessage = state.history[state.history.length - 1];

      lastMessage.promptLogs = lastMessage.promptLogs
        ? lastMessage.promptLogs.concat(payload)
        : payload;

      // Inactive thinking for reasoning models when '</think>' tag is not received on request completion
      if (lastMessage.reasoning?.active) {
        lastMessage.reasoning.active = false;
        lastMessage.reasoning.endAt = Date.now();
      }
    },
    setActive: (state) => {
      state.isStreaming = true;
    },
    setIsGatheringContext: (state, { payload }: PayloadAction<boolean>) => {
      const curMessage = state.history.at(-1);
      if (curMessage) {
        curMessage.isGatheringContext = payload;
      }
    },
    clearDanglingMessages: (state) => {
      // This is used during cancellation
      // After the last user or tool message, we can have thinking and or valid assitant message (content or generated tool calls) OR nothing.
      // The only thing allowed after the last assistant message that has either content or generated tool calls
      // is a user or tool message
      if (state.history.length < 2) {
        return;
      }

      const lastUserOrToolIdx = findLastIndex(
        state.history,
        (item) => item.message.role === "tool" || item.message.role === "user",
      );

      let validAssistantMessageIdx = -1;
      for (let i = state.history.length - 1; i > lastUserOrToolIdx; i--) {
        const message = state.history[i];
        const hasGeneratedMsg = message.toolCallStates?.some(
          (toolCallState) => toolCallState.status !== "generating",
        );
        if (message.message.content || hasGeneratedMsg) {
          validAssistantMessageIdx = i;
          // Cancel any tool calls that are dangling and generated
          if (message.toolCallStates) {
            message.toolCallStates.forEach((toolCallState) => {
              if (
                toolCallState.status === "generated" ||
                toolCallState.status === "generating"
              ) {
                toolCallState.status = "canceled";
              }
            });
          }
          break;
        }
      }

      if (validAssistantMessageIdx === -1) {
        const lastMsg = state.history[lastUserOrToolIdx];
        const lastRole = lastMsg.message.role as "user" | "tool";
        if (lastRole === "user") {
          state.mainEditorContentTrigger = lastMsg.editorState;
          state.history = state.history.slice(0, lastUserOrToolIdx);
        } else {
          state.history = state.history.slice(0, lastUserOrToolIdx + 1);
        }
      } else {
        state.history = state.history.slice(0, validAssistantMessageIdx + 1);
      }
    },
    // Trigger value picked up by editor with isMainInput to set its content
    setMainEditorContentTrigger: (
      state,
      action: PayloadAction<JSONContent | undefined>,
    ) => {
      state.mainEditorContentTrigger = action.payload;
    },
    updateFileSymbols: (state, action: PayloadAction<FileSymbolMap>) => {
      state.symbols = {
        ...state.symbols,
        ...action.payload,
      };
    },
    setContextItemsAtIndex: (
      state,
      {
        payload: { index, contextItems },
      }: PayloadAction<{
        index: number;
        contextItems: ChatHistoryItem["contextItems"];
      }>,
    ) => {
      if (state.history[index]) {
        state.history[index].contextItems = contextItems;
      }
    },
    submitEditorAndInitAtIndex: (
      state,
      {
        payload,
      }: PayloadAction<{
        index: number;
        editorState: JSONContent;
      }>,
    ) => {
      const { index, editorState } = payload;

      if (state.history.length && index < state.history.length) {
        // Resubmission - update input message, truncate history after resubmit with new empty response message
        if (index % 2 === 1) {
          console.warn(
            "Corrupted history: resubmitting at odd index, shouldn't happen",
          );
        }
        const historyItem = state.history[index];

        historyItem.message.content = ""; // IMPORTANT - this is quickly updated by resolveEditorContent based on editor state prior to streaming
        historyItem.editorState = payload.editorState;
        historyItem.contextItems = [];

        const resubmitAssistantId = uuidv4();
        state.history = state.history.slice(0, index + 1).concat({
          message: {
            id: resubmitAssistantId,
            role: "assistant",
            content: "", // IMPORTANT - this is subsequently updated by response streaming
          },
          contextItems: [],
        });
        state.messageTimestamps = {
          ...state.messageTimestamps,
          [resubmitAssistantId]: Date.now(),
        };
      } else {
        // New input/response messages
        const userId = uuidv4();
        const assistantId = uuidv4();
        state.history = state.history.concat([
          {
            message: {
              id: userId,
              role: "user",
              content: "", // IMPORTANT - this is quickly updated by resolveEditorContent based on editor state prior to streaming
            },
            contextItems: [],
            editorState,
          },
          {
            message: {
              id: assistantId,
              role: "assistant",
              content: "", // IMPORTANT - this is subsequently updated by response streaming
            },
            contextItems: [],
          },
        ]);
        state.messageTimestamps = {
          ...state.messageTimestamps,
          [userId]: Date.now(),
          [assistantId]: Date.now(),
        };
      }

      state.isStreaming = true;
      // A user message now exists and streaming starts: the kernel for
      // this session is pinned from here on.
      state.kernelLocked = true;
    },
    truncateHistoryToMessage: (
      state,
      {
        payload,
      }: PayloadAction<{
        index: number;
      }>,
    ) => {
      const { index } = payload;

      if (state.history.length && index < state.history.length) {
        state.codeBlockApplyStates.curIndex = 0;
        state.history = state.history.slice(0, index + 1).concat({
          message: {
            id: uuidv4(),
            role: "assistant",
            content: "", // IMPORTANT - this is subsequently updated by response streaming
          },
          contextItems: [],
        });
        state.inlineErrorMessage = undefined;
        state.isPruned = false;
        state.contextPercentage = undefined;
        state.tokenBreakdown = undefined;
        state.contextUsage = undefined;
        state.localCommandMessages = state.localCommandMessages.filter(
          (msg) => msg.anchor <= index + 1,
        );
      }
    },
    deleteMessage: (state, action: PayloadAction<number>) => {
      // Deletes the current assistant message and the previous user message
      state.history.splice(action.payload - 1, 2);
      state.localCommandMessages = state.localCommandMessages.filter(
        (msg) => msg.anchor <= state.history.length,
      );
      state.inlineErrorMessage = undefined;
      state.isPruned = false;
      state.contextPercentage = undefined;
      state.tokenBreakdown = undefined;
      state.contextUsage = undefined;
    },
    deleteCompaction: (state, action: PayloadAction<number>) => {
      // Removes the conversation summary from the specified message
      const historyItem = state.history[action.payload];
      if (historyItem?.conversationSummary) {
        state.history[action.payload] = {
          ...historyItem,
          conversationSummary: undefined,
        };
      }
    },
    updateHistoryItemAtIndex: (
      state,
      {
        payload,
      }: PayloadAction<{
        index: number;
        updates: Partial<ChatHistoryItemWithMessageId>;
      }>,
    ) => {
      const { index, updates } = payload;
      if (index !== 0 && !state.history[index]) {
        console.error(
          `attempting to update history item at nonexistent index ${index}`,
          updates,
        );
        return;
      }
      state.history[index] = {
        ...state.history[index],
        ...updates,
      };
    },
    addContextItemsAtIndex: (
      state,
      {
        payload,
      }: PayloadAction<{
        index: number;
        contextItems: ContextItemWithId[];
      }>,
    ) => {
      const historyItem = state.history[payload.index];

      if (!historyItem) {
        return;
      }

      historyItem.contextItems = [
        ...historyItem.contextItems,
        ...payload.contextItems,
      ];
    },
    setAppliedRulesAtIndex: (
      state,
      {
        payload,
      }: PayloadAction<{
        index: number;
        appliedRules: RuleMetadata[];
      }>,
    ) => {
      if (state.history[payload.index]) {
        state.history[payload.index].appliedRules = payload.appliedRules;
      }
    },
    setInactive: (state) => {
      const curMessage = state.history.at(-1);

      if (curMessage) {
        curMessage.isGatheringContext = false;
      }

      state.isStreaming = false;
    },
    abortStream: (state) => {
      state.streamAborter.abort();
      state.streamAborter = new AbortController();
    },
    streamUpdate: (state, action: PayloadAction<ChatMessage[]>) => {
      if (state.history.length) {
        for (const message of action.payload) {
          let lastItem = state.history[state.history.length - 1];
          let lastMessage = lastItem.message;

          if (message.role === "thinking" && message.redactedThinking) {
            const thinkingId = uuidv4();
            state.history.push({
              message: {
                role: "thinking",
                content: "internal reasoning is hidden due to safety reasons",
                redactedThinking: message.redactedThinking,
                id: thinkingId,
              },
              contextItems: [],
            });
            state.messageTimestamps = {
              ...state.messageTimestamps,
              [thinkingId]: Date.now(),
            };
            continue;
          }

          const messageContent = message.content
            ? renderChatMessage(message)
            : "";

          // OpenAI-compatible models in agent mode sometimes send
          // all of their data in one message, so we handle that case early.
          if (messageContent && message.role !== "tool") {
            const thinkMatches = messageContent.match(
              /<think>([\s\S]*)<\/think>([\s\S]*)/,
            );
            if (thinkMatches) {
              // The order that they seem to consistently use is:
              //
              // <think>Thinking text</think>
              // Text to show to the user

              lastItem.reasoning = {
                text: thinkMatches[1].trim(),
                startAt: Date.now(),
                endAt: Date.now(),
                active: false,
              };

              // This is the chat message that we should show to the user.
              // We always need to push this even if it is empty,
              // because we cannot attach tool calls to a Thinking message.
              // That would break `messageHasToolCallId`.
              const assistedId = uuidv4();
              state.history.push({
                message: {
                  role: "assistant",
                  content: thinkMatches[2].trim(),
                  id: assistedId,
                },
                contextItems: [],
              });
              state.messageTimestamps = {
                ...state.messageTimestamps,
                [assistedId]: Date.now(),
              };
              lastItem = state.history[state.history.length - 1];
              lastMessage = lastItem.message;

              handleToolCallsInMessage(message, lastItem);

              return;
            }
          }

          // The remainder of this function handles streaming messages
          if (
            lastMessage.role !== message.role ||
            message.role === "tool" // Tool messages should always create new messages
          ) {
            // Create a new message
            const newMessageId = uuidv4();
            const historyItem: ChatHistoryItemWithMessageId = {
              message: {
                ...message,
                content: "", // Start with empty content, let accumulation logic handle it
                id: newMessageId,
              },
              contextItems: [],
            };
            state.history.push(historyItem);
            state.messageTimestamps = {
              ...state.messageTimestamps,
              [newMessageId]: Date.now(),
            };
            lastItem = state.history[state.history.length - 1];
            lastMessage = lastItem.message;
          }

          // Add to the existing message
          if (messageContent) {
            if (messageContent.includes("<think>") && message.role !== "tool") {
              lastItem.reasoning = {
                startAt: Date.now(),
                active: true,
                text: messageContent.replace("<think>", "").trim(),
              };
            } else if (
              lastItem.reasoning?.active &&
              messageContent.includes("</think>")
            ) {
              const [reasoningEnd, answerStart] =
                messageContent.split("</think>");
              lastItem.reasoning.text += reasoningEnd.trimEnd();
              lastItem.reasoning.active = false;
              lastItem.reasoning.endAt = Date.now();
              lastMessage.content += answerStart.trimStart();
            } else if (lastItem.reasoning?.active) {
              if (
                lastItem.reasoning.text.length > 0 ||
                messageContent.trim().length > 0
              ) {
                lastItem.reasoning.text += messageContent;
              }
            } else {
              // Note this only works because new message above
              // was already rendered from parts to string
              if (
                lastMessage.content.length > 0 ||
                messageContent.trim().length > 0
              ) {
                lastMessage.content += messageContent;
              }
            }
          } else if (message.role === "thinking" && message.signature) {
            if (lastMessage.role === "thinking") {
              lastMessage.signature = message.signature;
            }
          } else if (
            message.role === "assistant" &&
            message.toolCalls?.length &&
            lastMessage.role === "assistant"
          ) {
            handleStreamingToolCallUpdates(message, lastItem);
          }

          // Attach Responses API output item id to the current assistant message if present
          // fromResponsesChunk sets message.metadata.responsesOutputItemId when it sees output_item.added for messages
          if (
            message.role === "assistant" &&
            lastMessage.role === "assistant" &&
            message.metadata?.responsesOutputItemId
          ) {
            lastMessage.metadata = lastMessage.metadata || {};
            // Accumulate fc_ IDs for parallel tool calls (OpenAI Responses API)
            if (!lastMessage.metadata.responsesOutputItemIds) {
              lastMessage.metadata.responsesOutputItemIds = [];
            }
            (lastMessage.metadata.responsesOutputItemIds as string[]).push(
              message.metadata.responsesOutputItemId as string,
            );
            // Also keep singular for backwards compatibility
            lastMessage.metadata.responsesOutputItemId = message.metadata
              .responsesOutputItemId as string;
          }

          if (
            message.role === "thinking" &&
            message.reasoning_details &&
            lastMessage.role === "thinking"
          ) {
            lastMessage.reasoning_details = mergeReasoningDetails(
              lastMessage.reasoning_details,
              message.reasoning_details,
            );
          }
        }
      }
    },
    newSession: (state, { payload }: PayloadAction<Session | undefined>) => {
      const previousSessionId = state.id;
      state.lastSessionId = state.id;

      state.streamAborter.abort();
      state.streamAborter = new AbortController();

      state.isStreaming = false;
      state.symbols = {};

      state.inlineErrorMessage = undefined;
      state.isPruned = false;
      state.contextPercentage = undefined;
      state.tokenBreakdown = undefined;
      state.contextUsage = undefined;
      state.engineTurnActive = false;
      state.engineTurnStopping = false;
      state.messageTimestamps = {};
      state.pendingQuestion = undefined;
      state.toolCallTimings = {};

      // A fresh session starts on the native kernel, unlocked. Loading a
      // persisted session restores its locked external kernel (if any)
      // from acpKernelId - never silently reset to native - and the load
      // thunk rebinds it on the host. The kernels list survives.
      state.kernelId = payload?.acpKernelId ?? NATIVE_KERNEL_ID;
      state.acpConfigOptions = [];
      state.acpModes = null;
      state.acpAgentName = undefined;
      state.acpNotice = undefined;
      state.kernelLocked = !!payload?.history?.length;

      // Local command output belongs to the session it ran in and is
      // never persisted, so switching sessions drops it. Reloading the
      // same session (which happens after every engine turn) keeps it.
      if (!payload || payload.sessionId !== previousSessionId) {
        state.localCommandMessages = [];
      }

      if (payload) {
        state.history = payload.history as any;
        state.title = payload.title;
        state.goal = payload.goal;
        state.id = payload.sessionId;
        if (payload.mode) {
          state.mode = payload.mode;
        }
        // A reload can replace the history with a shorter (compacted)
        // copy: rows anchored past the new end would drift into the middle
        // of later turns once history grows again.
        const visibleLength = state.history.filter(
          (item) => item.message.role !== "system",
        ).length;
        state.localCommandMessages = state.localCommandMessages.filter(
          (message) => message.anchor <= visibleLength,
        );
        // Tool timings are keyed by tool call id and otherwise grow for
        // the whole session lifetime; keep only the ids the reloaded
        // history still contains.
        const liveToolIds = new Set<string>();
        for (const item of state.history) {
          for (const toolCall of item.toolCallStates ?? []) {
            liveToolIds.add(toolCall.toolCallId);
            for (const child of toolCall.childToolCallStates ?? []) {
              liveToolIds.add(child.toolCallId);
            }
          }
        }
        state.toolCallTimings = Object.fromEntries(
          Object.entries(state.toolCallTimings ?? {}).filter(([id]) =>
            liveToolIds.has(id),
          ),
        );
      } else {
        state.history = [];
        state.title = NEW_SESSION_TITLE;
        state.goal = undefined;
        state.id = uuidv4();
      }
      // Switching to a session whose turn is still running in the host
      // must show it as streaming (and vice versa), not inherit the
      // previous session's flags.
      const targetRunning =
        state.sessionRunStates[state.id]?.status === "running";
      state.isStreaming = targetRunning;
      state.engineTurnActive = targetRunning;
    },
    updateSessionTitle: (state, { payload }: PayloadAction<string>) => {
      state.title = payload;
    },
    setSessionGoal: (state, { payload }: PayloadAction<string | undefined>) => {
      state.goal = payload;
    },
    addLocalCommandMessage: (
      state,
      { payload }: PayloadAction<{ text: string; error?: boolean }>,
    ) => {
      state.localCommandMessages = [
        ...state.localCommandMessages,
        {
          id: uuidv4(),
          text: payload.text,
          error: payload.error,
          // Anchor in visible-history terms (system rows are not rendered).
          anchor: state.history.filter((item) => item.message.role !== "system")
            .length,
        },
      ];
    },
    setIsSessionMetadataLoading: (
      state,
      { payload }: PayloadAction<boolean>,
    ) => {
      state.isSessionMetadataLoading = payload;
    },
    setAllSessionMetadata: (
      state,
      { payload }: PayloadAction<BaseSessionMetadata[]>,
    ) => {
      state.allSessionMetadata = payload;
    },
    //////////////////////////////////////////////////////////////////////////////////
    // These are for optimistic session metadata updates, especially for History page
    addSessionMetadata: (
      state,
      { payload }: PayloadAction<BaseSessionMetadata>,
    ) => {
      state.allSessionMetadata = [...state.allSessionMetadata, payload];
    },
    updateSessionMetadata: (
      state,
      {
        payload,
      }: PayloadAction<
        {
          sessionId: string;
        } & Partial<BaseSessionMetadata>
      >,
    ) => {
      state.allSessionMetadata = state.allSessionMetadata.map((session) =>
        session.sessionId === payload.sessionId
          ? {
              ...session,
              ...payload,
            }
          : session,
      );
      if (payload.title && payload.sessionId === state.id) {
        state.title = payload.title;
      }
    },
    deleteSessionMetadata: (state, { payload }: PayloadAction<string>) => {
      // Note, should not be allowed to delete current session from chat session
      state.allSessionMetadata = state.allSessionMetadata.filter(
        (session) => session.sessionId !== payload,
      );
    },
    //////////////////////////////////////////////////////////////////////////////////
    addHighlightedCode: (
      state,
      {
        payload,
      }: PayloadAction<{ rangeInFileWithContents: any; edit: boolean }>,
    ) => {
      let contextItems =
        state.history[state.history.length - 1].contextItems ?? [];

      contextItems = contextItems.map((item) => {
        return { ...item, editing: false };
      });

      const { relativePathOrBasename } = findUriInDirs(
        payload.rangeInFileWithContents.filepath,
        window.workspacePaths ?? [],
      );
      const fileName = getUriPathBasename(
        payload.rangeInFileWithContents.filepath,
      );

      const lineNums = `(${
        payload.rangeInFileWithContents.range.start.line + 1
      }-${payload.rangeInFileWithContents.range.end.line + 1})`;

      contextItems.push({
        name: `${fileName} ${lineNums}`,
        description: relativePathOrBasename,
        id: {
          providerTitle: "code",
          itemId: uuidv4(),
        },
        content: payload.rangeInFileWithContents.contents,
        editing: true,
        editable: true,
        uri: {
          type: "file",
          value: payload.rangeInFileWithContents.filepath,
        },
      });

      state.history[state.history.length - 1].contextItems = contextItems;
    },
    updateApplyState: (state, { payload }: PayloadAction<ApplyState>) => {
      const applyState = state.codeBlockApplyStates.states.find(
        (state) => state.streamId === payload.streamId,
      );

      if (!applyState) {
        state.codeBlockApplyStates.states.push(payload);
      } else {
        applyState.status = payload.status ?? applyState.status;
        applyState.numDiffs = payload.numDiffs ?? applyState.numDiffs;
        applyState.filepath = payload.filepath ?? applyState.filepath;
        applyState.fileContent = payload.fileContent ?? applyState.fileContent;
        applyState.originalFileContent =
          payload.originalFileContent ?? applyState.originalFileContent;
      }

      if (payload.status === "done") {
        state.codeBlockApplyStates.curIndex++;
      }
    },
    resetNextCodeBlockToApplyIndex: (state) => {
      state.codeBlockApplyStates.curIndex = 0;
    },

    // TOOL CALL STATE
    setToolGenerated: (
      state,
      action: PayloadAction<{
        toolCallId: string;
        tools: Tool[];
      }>,
    ) => {
      const toolCallState = findToolCallById(
        state.history,
        action.payload.toolCallId,
      );

      if (toolCallState) {
        toolCallState.status = "generated";

        const tool = action.payload.tools.find(
          (t) => t.function.name === toolCallState.toolCall.function.name,
        );
        if (tool) {
          toolCallState.tool = tool;
        }
      }
    },
    updateToolCallOutput: (
      state,
      action: PayloadAction<{
        toolCallId: string;
        contextItems: ContextItem[];
        mcpUiState?: McpUiState;
      }>,
    ) => {
      // Update tool call state and corresponding tool output message
      const toolCallState = findToolCallById(
        state.history,
        action.payload.toolCallId,
      );
      if (toolCallState) {
        toolCallState.output = action.payload.contextItems;
        toolCallState.mcpUiState = action.payload.mcpUiState;
      }
      const toolItem = findChatHistoryItemByToolCallId(
        state.history,
        action.payload.toolCallId,
      );
      if (toolItem) {
        toolItem.message.content = renderContextItems(
          action.payload.contextItems,
        );
        toolItem.contextItems = action.payload.contextItems.map((item) =>
          toolCallCtxItemToCtxItemWithId(item, action.payload.toolCallId),
        );
      }
    },
    setProcessedToolCallArgs: (
      state,
      action: PayloadAction<{
        toolCallId: string;
        newArgs: Record<string, any>;
      }>,
    ) => {
      const toolCallState = findToolCallById(
        state.history,
        action.payload.toolCallId,
      );
      if (toolCallState) {
        toolCallState.processedArgs = action.payload.newArgs;
      }
    },
    setToolCallPolicy: (
      state,
      action: PayloadAction<{
        toolCallId: string;
        policy: ToolPolicy;
      }>,
    ) => {
      const toolCallState = findToolCallById(
        state.history,
        action.payload.toolCallId,
      );
      if (toolCallState) {
        toolCallState.policy = action.payload.policy;
      }
    },
    cancelToolCall: (
      state,
      action: PayloadAction<{
        toolCallId: string;
      }>,
    ) => {
      const toolCallState = findToolCallById(
        state.history,
        action.payload.toolCallId,
      );
      if (toolCallState) {
        toolCallState.status = "canceled";
      }
    },
    errorToolCall: (
      state,
      action: PayloadAction<{
        toolCallId: string;
        output?: ContextItem[]; // optional for convenience
      }>,
    ) => {
      const toolCallState = findToolCallById(
        state.history,
        action.payload.toolCallId,
      );
      if (toolCallState) {
        toolCallState.status = "errored";
        if (action.payload.output) {
          toolCallState.output = action.payload.output;
        }
      }
    },
    acceptToolCall: (
      state,
      action: PayloadAction<{
        toolCallId: string;
      }>,
    ) => {
      const toolCallState = findToolCallById(
        state.history,
        action.payload.toolCallId,
      );
      if (toolCallState) {
        toolCallState.status = "done";
      }
    },
    setToolCallCalling: (
      state,
      action: PayloadAction<{
        toolCallId: string;
      }>,
    ) => {
      const toolCallState = findToolCallById(
        state.history,
        action.payload.toolCallId,
      );
      if (toolCallState) {
        toolCallState.status = "calling";
      }
    },
    setMode: (state, action: PayloadAction<MessageModes>) => {
      state.mode = action.payload;
    },
    setPermissionMode: (state, action: PayloadAction<AgentPermissionMode>) => {
      state.permissionMode = action.payload;
      state.mode = action.payload === "plan" ? "plan" : "agent";
    },
    setIsInEdit: (state, action: PayloadAction<boolean>) => {
      state.isInEdit = action.payload;
    },
    setHasReasoningEnabled: (state, action: PayloadAction<boolean>) => {
      state.hasReasoningEnabled = action.payload;
    },
    setNewestToolbarPreviewForInput: (
      state,
      {
        payload,
      }: PayloadAction<{
        inputId: string;
        contextItemId: string;
      }>,
    ) => {
      state.newestToolbarPreviewForInput[payload.inputId] =
        payload.contextItemId;
    },
    setCompactionLoading: (
      state,
      action: PayloadAction<{ index: number; loading: boolean }>,
    ) => {
      const { index, loading } = action.payload;
      if (loading) {
        state.compactionLoading[index] = true;
      } else {
        delete state.compactionLoading[index];
      }
    },
    setEngineTurnActive: (state, action: PayloadAction<boolean>) => {
      state.engineTurnActive = action.payload;
      if (!action.payload) {
        state.engineTurnStopping = false;
      }
    },
    setEngineTurnStopping: (state, action: PayloadAction<boolean>) => {
      state.engineTurnStopping = action.payload;
    },
    setKernels: (state, action: PayloadAction<AcpKernelInfo[]>) => {
      state.kernels = action.payload.length ? action.payload : [NATIVE_KERNEL];
    },
    /**
     * Kernel picked in the selector. External picks carry the
     * acp/openSession result; picking native clears the ACP state.
     * Ignored once locked (the UI hides the kernel level, this is a guard).
     */
    setKernelSelection: (
      state,
      action: PayloadAction<{
        kernelId: string;
        sessionState?: AcpSessionState;
      }>,
    ) => {
      if (state.kernelLocked) {
        return;
      }
      state.kernelId = action.payload.kernelId;
      state.acpConfigOptions = action.payload.sessionState?.configOptions ?? [];
      state.acpModes = action.payload.sessionState?.modes ?? null;
      state.acpAgentName = action.payload.sessionState?.agentName;
      state.acpNotice = undefined;
    },
    setAcpConfigOptions: (state, action: PayloadAction<AcpConfigOption[]>) => {
      state.acpConfigOptions = action.payload;
    },
    setAcpModes: (state, action: PayloadAction<AcpModesState | null>) => {
      state.acpModes = action.payload;
    },
    lockKernel: (state) => {
      state.kernelLocked = true;
    },
    /**
     * Result of rebinding a persisted locked session on the host after
     * load: fills in config options/modes for the already-locked kernel.
     * Unlike setKernelSelection this applies while locked, but only for
     * the kernel the session is locked to.
     */
    acpSessionRebound: (
      state,
      action: PayloadAction<{
        sessionId: string;
        sessionState: AcpSessionState;
      }>,
    ) => {
      if (
        action.payload.sessionId !== state.id ||
        action.payload.sessionState.kernelId !== state.kernelId
      ) {
        return;
      }
      state.acpConfigOptions = action.payload.sessionState.configOptions;
      state.acpModes = action.payload.sessionState.modes ?? null;
      state.acpAgentName = action.payload.sessionState.agentName;
      state.kernelLocked = true;
    },
    /** Rebind failed on load: surface it instead of pretending native. */
    acpRebindFailed: (
      state,
      action: PayloadAction<{ sessionId: string; message: string }>,
    ) => {
      if (action.payload.sessionId !== state.id) {
        return;
      }
      state.acpNotice = action.payload.message;
    },
    /** Host push: config options / modes changed outside the selector. */
    acpKernelStateChanged: (
      state,
      action: PayloadAction<AcpKernelStateChanged>,
    ) => {
      if (action.payload.sessionId !== state.id) {
        return;
      }
      if (action.payload.configOptions) {
        state.acpConfigOptions = action.payload.configOptions;
      }
      if (action.payload.modes !== undefined) {
        state.acpModes = action.payload.modes;
      }
      if (action.payload.notice !== undefined) {
        state.acpNotice = action.payload.notice;
      }
    },
    resolveEnginePermission: (
      state,
      action: PayloadAction<{ toolCallId: string; approved: boolean }>,
    ) => {
      const { toolCallId, approved } = action.payload;
      for (let i = state.history.length - 1; i >= 0; i--) {
        const item = state.history[i];
        const toolCall =
          item.toolCallStates?.find(
            (candidate) => candidate.toolCallId === toolCallId,
          ) ??
          item.toolCallStates
            ?.flatMap((candidate) => candidate.childToolCallStates ?? [])
            .find((candidate) => candidate.toolCallId === toolCallId);
        if (!toolCall) continue;
        toolCall.permissionRequestId = undefined;
        toolCall.status = approved ? "calling" : "canceled";
        if (!approved) {
          toolCall.output = [
            {
              name: "Permission denied",
              description: "The user denied this tool call",
              content: "The user denied this tool call.",
            },
          ];
        }
        break;
      }
    },
    clearPendingQuestion: (
      state,
      action: PayloadAction<{ requestId: string }>,
    ) => {
      if (state.pendingQuestion?.requestId === action.payload.requestId) {
        state.pendingQuestion = undefined;
      }
    },
    engineEventReceived: (state, action: PayloadAction<AgentEvent>) => {
      const event = action.payload;
      // Record the real per-session status for every session, so the
      // the session list can show parallel turns truthfully.
      if (event.type === "turn.started") {
        state.sessionRunStates[event.sessionId] = {
          status: "running",
          updatedAt: event.timestamp,
        };
      } else if (
        event.type === "turn.completed" ||
        event.type === "turn.failed" ||
        event.type === "turn.interrupted"
      ) {
        state.sessionRunStates[event.sessionId] = {
          status:
            event.type === "turn.completed"
              ? "completed"
              : event.type === "turn.failed"
                ? "failed"
                : "interrupted",
          updatedAt: event.timestamp,
        };
      }
      // Only the visible session's events may project into its history;
      // another session's turn keeps running in the host and is read
      // back from its session file when opened.
      if (event.sessionId !== state.id) {
        return;
      }
      state.history = projectEngineEvent(
        state.history as ProjectedHistoryItem[],
        action.payload,
      ) as typeof state.history;
      if (event.type === "notice") {
        // Engine notices (including live-edit diagnostics) are shown in the
        // chat as host messages; they never enter session history.
        state.localCommandMessages = [
          ...state.localCommandMessages,
          {
            id: uuidv4(),
            text: event.message,
            anchor: state.history.filter(
              (item) => item.message.role !== "system",
            ).length,
          },
        ];
      }
      if (event.type === "question.requested") {
        // The event carries the full `questions` set plus the legacy
        // single-question fields; normalizeAskQuestions reads either
        // shape and drops anything unusable.
        const questions = normalizeAskQuestions(event);
        if (questions.length > 0) {
          state.pendingQuestion = {
            requestId: event.requestId,
            questions,
            ...(event.toolCallId ? { toolCallId: event.toolCallId } : {}),
          };
        }
      } else if (event.type === "question.answered") {
        if (state.pendingQuestion?.requestId === event.requestId) {
          state.pendingQuestion = undefined;
        }
      } else if (event.type === "tool.started" && event.toolCallId) {
        state.toolCallTimings ??= {};
        const timing = state.toolCallTimings[event.toolCallId] ?? {};
        timing.startedAt ??= event.timestamp;
        state.toolCallTimings[event.toolCallId] = timing;
      } else if (event.type === "tool.finished" && event.toolCallId) {
        state.toolCallTimings ??= {};
        const timing = state.toolCallTimings[event.toolCallId] ?? {};
        timing.finishedAt = event.timestamp;
        state.toolCallTimings[event.toolCallId] = timing;
      }
      if (
        event.type === "turn.completed" ||
        event.type === "turn.interrupted" ||
        event.type === "turn.failed"
      ) {
        state.isStreaming = false;
        state.engineTurnActive = false;
        // The host is no longer blocked on an answer once the turn ends.
        state.pendingQuestion = undefined;
      }
    },
    setInlineErrorMessage: (
      state,
      action: PayloadAction<SessionState["inlineErrorMessage"]>,
    ) => {
      state.inlineErrorMessage = action.payload;
    },
    setIsPruned: (state, action: PayloadAction<boolean>) => {
      state.isPruned = action.payload;
    },
    setContextPercentage: (
      state,
      action: PayloadAction<number | undefined>,
    ) => {
      state.contextPercentage = action.payload;
    },
    setTokenBreakdown: (
      state,
      action: PayloadAction<ContextTokenBreakdown | undefined>,
    ) => {
      state.tokenBreakdown = action.payload;
    },
    setContextUsage: (
      state,
      action: PayloadAction<ContextUsage | undefined>,
    ) => {
      state.contextUsage = action.payload;
    },
    setMessageTimestamp: (
      state,
      action: PayloadAction<{ id: string; timestamp: number }>,
    ) => {
      state.messageTimestamps = {
        ...state.messageTimestamps,
        [action.payload.id]: action.payload.timestamp,
      };
    },
  },
  selectors: {
    selectIsGatheringContext: (state) => {
      const curHistoryItem = state.history.at(-1);
      return curHistoryItem?.isGatheringContext || false;
    },
  },
  extraReducers: (builder) => {
    addPassthroughCases(builder, [streamResponseThunk]);
  },
});

function addPassthroughCases(
  builder: ActionReducerMapBuilder<SessionState>,
  thunks: AsyncThunk<any, any, any>[],
) {
  thunks.forEach((thunk) => {
    builder
      .addCase(thunk.fulfilled, (_state, _action) => {})
      .addCase(thunk.rejected, (_state, _action) => {})
      .addCase(thunk.pending, (_state, _action) => {});
  });
}

export const selectApplyStateByStreamId = createSelector(
  [
    (state: RootState) => state.session.codeBlockApplyStates.states,
    (_state: RootState, streamId?: string) => streamId,
  ],
  (states, streamId) => {
    return states.find((state) => state.streamId === streamId);
  },
);

export const selectApplyStateByToolCallId = createSelector(
  [
    (state: RootState) => state.session.codeBlockApplyStates.states,
    (_state: RootState, toolCallId?: string) => toolCallId,
  ],
  (states, toolCallId) => {
    if (toolCallId) {
      return states.find((state) => state.toolCallId === toolCallId);
    }
  },
);

export const {
  updateFileSymbols,
  setContextItemsAtIndex,
  addContextItemsAtIndex,
  setAppliedRulesAtIndex,
  setInactive,
  streamUpdate,
  newSession,
  updateSessionTitle,
  setSessionGoal,
  addLocalCommandMessage,
  addHighlightedCode,
  addPromptCompletionPair,
  setActive,
  submitEditorAndInitAtIndex,
  truncateHistoryToMessage,
  updateHistoryItemAtIndex,
  clearDanglingMessages,
  setMainEditorContentTrigger,
  deleteMessage,
  deleteCompaction,
  setIsGatheringContext,
  resetNextCodeBlockToApplyIndex,
  updateApplyState,
  abortStream,
  setToolCallCalling,
  cancelToolCall,
  setToolCallPolicy,
  errorToolCall,
  acceptToolCall,
  setToolGenerated,
  updateToolCallOutput,
  setProcessedToolCallArgs,
  setMode,
  setPermissionMode,
  setIsSessionMetadataLoading,
  setAllSessionMetadata,
  addSessionMetadata,
  updateSessionMetadata,
  deleteSessionMetadata,
  setNewestToolbarPreviewForInput,
  setIsInEdit,
  setHasReasoningEnabled,
  setInlineErrorMessage,
  setIsPruned,
  setContextPercentage,
  setTokenBreakdown,
  setContextUsage,
  setMessageTimestamp,
  setCompactionLoading,
  engineEventReceived,
  resolveEnginePermission,
  setEngineTurnActive,
  clearPendingQuestion,
  setEngineTurnStopping,
  setKernels,
  setKernelSelection,
  setAcpConfigOptions,
  setAcpModes,
  lockKernel,
  acpSessionRebound,
  acpRebindFailed,
  acpKernelStateChanged,
} = sessionSlice.actions;

export const { selectIsGatheringContext } = sessionSlice.selectors;

export default sessionSlice.reducer;
