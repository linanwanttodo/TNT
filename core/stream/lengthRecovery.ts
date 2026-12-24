import type { ChatHistoryItem, ToolStatus } from "../index.js";
import { logger } from "../util/log.js";
import { createHistoryItem } from "../util/messageConversion.js";

import { engineServices } from "../engine/context.js";
import { ToolCall } from "../tools/executeToolCall.js";
import { completedReasoning } from "../utils/reasoning.js";

/**
 * What a `finish_reason: "length"` round means, and how it is recovered.
 *
 * Length is not completion. The provider stopped because the output budget
 * ran out, so whatever arrived is a prefix of what the model meant to send:
 *
 * - Pure text can simply be continued: the partial answer stays in history
 *   and one synthetic instruction asks for the rest. Bounded, because a
 *   model that keeps hitting the cap is producing more than the window can
 *   ever hold, and each continuation also grows the input the next one must
 *   re-read.
 * - Tool calls must not run. Their arguments are the truncated part, and
 *   executing a half-written edit or shell command is worse than not
 *   executing it. The calls are recorded with a synthetic failure result
 *   instead, so the history stays valid (every call has its result) and the
 *   model re-emits the call whole on the next round.
 * - When the budget for either recovery is spent, the truncation is said
 *   out loud and the turn ends as truncated, never as a finished answer.
 */
export const MAX_LENGTH_TEXT_CONTINUATIONS = 3;
export const MAX_LENGTH_TOOL_RETRIES = 3;

export type LengthRecovery =
  | { kind: "none" }
  | { kind: "continue_text"; attempt: number }
  | { kind: "void_tool_calls"; attempt: number }
  | { kind: "exhausted"; withToolCalls: boolean };

export interface LengthRecoveryState {
  textContinuations: number;
  toolRetries: number;
}

export function createLengthRecoveryState(): LengthRecoveryState {
  return { textContinuations: 0, toolRetries: 0 };
}

const LENGTH_FINISH_REASONS: ReadonlySet<string> = new Set([
  "length",
  "max_tokens",
  "max-tokens",
  "max_output_tokens",
  "model_length",
]);

/**
 * Whether a provider's finish reason says the output budget ran out. OpenAI
 * compatible gateways say `length`; some vendors say `max_tokens` or
 * `max_output_tokens` for the same cut-off, and dropping those would present a
 * truncated reply as complete.
 */
export function isLengthFinishReason(finishReason?: string): boolean {
  return finishReason !== undefined && LENGTH_FINISH_REASONS.has(finishReason);
}

export function classifyLengthFinish(input: {
  finishReason?: string;
  toolCallCount: number;
  state: LengthRecoveryState;
}): LengthRecovery {
  if (!isLengthFinishReason(input.finishReason)) {
    return { kind: "none" };
  }
  if (input.toolCallCount > 0) {
    return input.state.toolRetries < MAX_LENGTH_TOOL_RETRIES
      ? { kind: "void_tool_calls", attempt: input.state.toolRetries + 1 }
      : { kind: "exhausted", withToolCalls: true };
  }
  return input.state.textContinuations < MAX_LENGTH_TEXT_CONTINUATIONS
    ? { kind: "continue_text", attempt: input.state.textContinuations + 1 }
    : { kind: "exhausted", withToolCalls: false };
}

/**
 * The continuation instruction. It rides as a user message because that is
 * the only role every provider accepts mid-turn, and it says plainly that
 * it is synthetic so the model does not treat it as a new request. It stays
 * in history - the model needs it to know why it is continuing - and a
 * later compaction summarizes it away with the rest of the turn.
 */
export const LENGTH_CONTINUATION_INSTRUCTION =
  "[System notice] Your previous reply was cut off at the output token " +
  "limit. Continue exactly where you stopped, without repeating what you " +
  "already wrote and without restarting. Keep the continuation concise: take " +
  "one small step at a time, avoid long explanations, and write large files " +
  "or command output in smaller chunks across multiple tool calls. If you " +
  "were about to call a tool, emit the complete tool call now.";

/** The user-readable notice for a reply that is being continued. */
export function lengthContinuationNotice(attempt: number): string {
  return (
    `The reply reached the output token limit. Continuing it ` +
    `(attempt ${attempt}).`
  );
}

/** The user-readable notice for a truncated tool call that was not executed. */
export function lengthToolRetryNotice(attempt: number): string {
  return (
    `The reply reached the output token limit while writing a tool call. ` +
    `The incomplete call was not run; asking the model to resend it ` +
    `(attempt ${attempt}).`
  );
}

export const LENGTH_TOOL_VOID_RESULT =
  "Error: this tool call was not executed. The response hit the output " +
  "token limit while the call was being written, so its arguments may be " +
  "truncated. Re-emit the complete tool call; keep arguments as short as " +
  "the task allows, or split the work into smaller calls.";

export function lengthTruncationNotice(attempts: number): string {
  return (
    `Response truncated: the output token limit was reached and ` +
    `${attempts} continuation attempt(s) did not finish it. The text above ` +
    `is incomplete.`
  );
}

/** Append the synthetic continuation instruction to the live history. */
export function appendLengthContinuation(
  chatHistory: ChatHistoryItem[],
): ChatHistoryItem[] {
  const svc = engineServices().chatHistory;
  if (typeof svc?.isReady === "function" && svc.isReady()) {
    svc.addUserMessage(LENGTH_CONTINUATION_INSTRUCTION);
    return svc.getHistory();
  }
  chatHistory.push({
    message: { role: "user", content: LENGTH_CONTINUATION_INSTRUCTION },
    contextItems: [],
  });
  return chatHistory;
}

/**
 * Record a truncated round's tool calls without executing them: the
 * assistant message keeps the calls (the model must see what it attempted)
 * and each call gets the synthetic failure as its result, which is both
 * the valid-history pairing providers require and the instruction to
 * re-emit. Returns the history to continue with.
 */
export function voidTruncatedToolCalls(options: {
  toolCalls: ToolCall[];
  chatHistory: ChatHistoryItem[];
  content: string;
  usage?: any;
  reasoning?: string;
}): ChatHistoryItem[] {
  const { toolCalls, chatHistory, content, usage, reasoning } = options;
  logger.warn("Voiding tool calls from a length-truncated response", {
    toolCalls: toolCalls.map((tc) => tc.name),
  });
  const chatToolCalls = toolCalls.map((tc) => ({
    id: tc.id,
    type: "function" as const,
    function: {
      name: tc.name,
      // The raw argument text may be invalid JSON; that is the point of
      // voiding. Keep what arrived so the model can see where it cut off.
      arguments: tc.argumentsStr ?? JSON.stringify(tc.arguments ?? {}),
    },
    ...(tc.extra_content && { extra_content: tc.extra_content }),
  }));

  const svc = engineServices().chatHistory;
  if (typeof svc?.isReady === "function" && svc.isReady()) {
    svc.addAssistantMessage(content || "", chatToolCalls, usage, reasoning);
    for (const tc of toolCalls) {
      svc.addToolResult(tc.id, LENGTH_TOOL_VOID_RESULT, "errored");
    }
    return svc.getHistory();
  }

  const toolCallStates = toolCalls.map((tc) => ({
    toolCallId: tc.id,
    toolCall: {
      id: tc.id,
      type: "function" as const,
      function: {
        name: tc.name,
        arguments: tc.argumentsStr ?? JSON.stringify(tc.arguments ?? {}),
      },
    },
    status: "errored" as ToolStatus,
    parsedArgs: tc.arguments,
    output: [
      {
        content: LENGTH_TOOL_VOID_RESULT,
        name: "Tool Result",
        description: "Tool execution result",
      },
    ],
  }));
  const message: any = {
    role: "assistant",
    content: content || "",
    toolCalls: chatToolCalls,
    ...(usage ? { usage } : {}),
  };
  const item = createHistoryItem(message, [], toolCallStates);
  if (reasoning?.trim()) {
    item.reasoning = completedReasoning(reasoning);
  }
  chatHistory.push(item);
  return chatHistory;
}
