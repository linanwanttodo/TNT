import type { ChatHistoryItem, ToolStatus } from "core/index.js";
import { stripImages } from "core/util/messageContent.js";
import { createHistoryItem } from "core/util/messageConversion.js";

import { engineServices } from "../engine/context.js";
import type { ToolPermissions } from "../permissions/types.js";
import { ToolCall } from "../tools/index.js";
import { logger } from "../utils/logger.js";
import { completedReasoning } from "../utils/reasoning.js";

import {
  executeStreamedToolCalls,
  preprocessStreamedToolCalls,
} from "./streamChatResponse.helpers.js";
import { StreamCallbacks } from "./streamChatResponse.types.js";

// The selection policy lives with the tool layer; exported here because the
// stream engine and its mocks already import it through this module.
export { getRequestTools } from "../tools/selection/requestTools.js";

interface HandleToolCallsOptions {
  toolCalls: ToolCall[];
  chatHistory: ChatHistoryItem[];
  content: string;
  callbacks: StreamCallbacks | undefined;
  isHeadless: boolean;
  /**
   * True for the nested summarization run behind compaction. Its answer is a
   * request input, not a turn: writing it to the transcript would advance the
   * history generation and make the compaction commit fail.
   */
  isCompacting?: boolean;
  usage?: any;
  /**
   * The provider's reasoning channel for this round. It is stored beside the
   * assistant message so the transcript can show the thought; it is never
   * appended to the answer text.
   */
  reasoning?: string;
  /**
   * Forwarded to the executor so the caller can keep a per-tool failure tally.
   * A permission denial is not a tool failure, so it is deliberately not
   * reported here.
   */
  onToolOutcome?: (
    toolName: string,
    succeeded: boolean,
    error?: unknown,
  ) => string | undefined;
  /**
   * Permissions to enforce. Left unset, the process-wide policy is used.
   */
  permissions?: ToolPermissions;
  /** Model context forwarded to the auto-mode classifier. */
  llmApi?: any;
  model?: any;
  /**
   * Whether this run may delegate again. False at the depth limit.
   */
  canDelegate?: boolean;
  /**
   * The run's abort signal. Forwarded to tool execution so a tool that honours
   * it stops when the headless deadline fires, instead of running to its own
   * timeout while nothing waits for the result.
   */
  signal?: AbortSignal;
}

export interface HandleToolCallsResult {
  /** True when the turn must end instead of requesting another model round. */
  stop: boolean;
  /**
   * Why a headless run stopped on a refusal. The caller prints it, because a
   * run that ends here may have no model text at all.
   */
  rejectionMessage?: string;
}

export async function handleToolCalls(
  options: HandleToolCallsOptions,
): Promise<HandleToolCallsResult> {
  const {
    toolCalls,
    chatHistory,
    content,
    callbacks,
    isHeadless,
    usage,
    reasoning,
    isCompacting = false,
  } = options;
  const chatHistorySvc = engineServices().chatHistory;
  const useService =
    typeof chatHistorySvc?.isReady === "function" && chatHistorySvc.isReady();
  if (toolCalls.length === 0) {
    // A compaction summary is returned to its caller and committed with the
    // compacted history. Writing it here would put a summary turn in the live
    // transcript and bump the generation the caller is about to replace.
    if (!isCompacting && (content || reasoning)) {
      if (useService) {
        // Service-driven: write assistant message via service
        chatHistorySvc.addAssistantMessage(
          content,
          undefined,
          usage,
          reasoning,
        );
      } else {
        // Fallback only when service is unavailable
        const message: any = {
          role: "assistant",
          content,
        };
        if (usage) {
          message.usage = usage;
        }
        const item = createHistoryItem(message);
        if (reasoning?.trim()) {
          item.reasoning = completedReasoning(reasoning);
        }
        chatHistory.push(item);
      }
    }
    return { stop: false };
  }

  // Create tool call states for the ChatHistoryItem
  const toolCallStates = toolCalls.map((tc) => ({
    toolCallId: tc.id,
    toolCall: {
      id: tc.id,
      type: "function" as const,
      function: {
        name: tc.name,
        arguments: JSON.stringify(tc.arguments),
      },
    },
    status: "generated" as ToolStatus,
    parsedArgs: tc.arguments,
  }));

  // Create assistant message with tool calls
  const assistantMessage = {
    role: "assistant" as const,
    content: content || "",
    toolCalls: toolCalls.map((tc) => ({
      id: tc.id,
      type: "function" as const,
      function: {
        name: tc.name,
        arguments: JSON.stringify(tc.arguments),
      },
      ...(tc.extra_content && { extra_content: tc.extra_content }),
    })),
  };

  if (useService) {
    // Important: pass ChatCompletion-style toolCalls, not internal ToolCall[]
    chatHistorySvc.addAssistantMessage(
      assistantMessage.content || "",
      assistantMessage.toolCalls,
      usage,
      reasoning,
    );
  } else {
    // Fallback only when service is unavailable
    const messageWithUsage = usage
      ? { ...assistantMessage, usage }
      : assistantMessage;
    const item = createHistoryItem(messageWithUsage, [], toolCallStates);
    if (reasoning?.trim()) {
      item.reasoning = completedReasoning(reasoning);
    }
    chatHistory.push(item);
  }

  // First preprocess the tool calls
  const { preprocessedCalls, errorChatEntries } =
    await preprocessStreamedToolCalls(
      isHeadless,
      toolCalls,
      callbacks,
      options.canDelegate,
    );

  // Add any preprocessing errors to the toolCallStates on the assistant message
  // (NOT as separate history items, which would cause duplicate tool_result messages)
  errorChatEntries.forEach((errorEntry) => {
    const errorContent = stripImages(errorEntry.content) || "";
    if (useService) {
      chatHistorySvc.addToolResult(
        errorEntry.tool_call_id,
        errorContent,
        "errored",
      );
    } else {
      // Fallback only when service is unavailable: update local tool state
      const lastAssistantIndex = chatHistory.findLastIndex(
        (item) => item.message.role === "assistant" && item.toolCallStates,
      );
      if (
        lastAssistantIndex >= 0 &&
        chatHistory[lastAssistantIndex].toolCallStates
      ) {
        const toolState = chatHistory[lastAssistantIndex].toolCallStates.find(
          (ts) => ts.toolCallId === errorEntry.tool_call_id,
        );
        if (toolState) {
          toolState.status = "errored";
          toolState.output = [
            {
              content: errorContent,
              name: `Tool Result`,
              description: "Tool execution result",
            },
          ];
        }
      }
    }
  });

  // Execute the valid preprocessed tool calls
  // Note: executeStreamedToolCalls adds tool results to toolCallStates via
  // engineServices().chatHistory.addToolResult() internally
  const { hasRejection, chatHistoryEntries } = await executeStreamedToolCalls(
    preprocessedCalls,
    callbacks,
    isHeadless,
    options.onToolOutcome,
    {
      permissions: options.permissions,
      autoContext: {
        llmApi: options.llmApi,
        model: options.model,
        history: chatHistory,
      },
      signal: options.signal,
    },
  );

  if (isHeadless && hasRejection) {
    // A refused call ends the turn: with no human to answer the ask, asking
    // the model again only produces another refused call. Carry the refusal
    // out of here so the run can print it - the model may have said nothing,
    // and an empty successful run is indistinguishable from a completed one.
    const refusals = chatHistoryEntries
      .filter((entry) => entry.status === "canceled")
      .map((entry) => String(entry.content ?? "").trim())
      .filter((content) => content !== "");
    logger.debug(
      "Tool call rejected in headless mode - ending the turn with the refusal",
    );
    return {
      stop: true,
      rejectionMessage: refusals.length > 0 ? refusals.join("\n") : undefined,
    };
  }

  // Tool results are already added to toolCallStates in executeStreamedToolCalls
  // via engineServices().chatHistory.addToolResult() - no need to add them again here.
  // Adding them again would be redundant (and previously caused duplicate tool_result messages
  // when combined with separate tool history items).
  return { stop: false };
}
