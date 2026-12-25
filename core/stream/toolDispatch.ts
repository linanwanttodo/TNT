import type { HookEventResult } from "../hooks/types.js";
import type { PreprocessedToolCall, ToolRunOutcome } from "../tools/types.js";
import { logger } from "../util/log.js";

import { engineServices } from "../engine/context.js";
import { firePostToolUse, firePostToolUseFailure } from "../hooks/fireHook.js";
import { executeToolCall } from "../tools/executeToolCall.js";
import { ExecutionGate } from "../tools/specs/gate.js";

import type { ToolResultWithStatus } from "./permissionFlow.js";
import { postEditDiagnostics } from "./postEditDiagnostics.js";
import type {
  StreamCallbacks,
  ToolOutcomeHandler,
} from "./streamChatResponse.types.js";
import {
  imageObservationContent,
  normalizeToolResult,
} from "./toolResultMedia.js";
import { spillOversizedToolResult } from "./toolResultStorage.js";

/**
 * One gate per process. The gate is stateless across turns, so a slot left
 * unclaimed by a crashed turn cannot leak into the next one.
 */
const executionGate = new ExecutionGate();

/**
 * Reports a lifecycle change to a surface that renders tool state. The older
 * start/result/error callbacks remain, so this is additive.
 */
export function noteToolUpdate(
  callbacks: StreamCallbacks | undefined,
  toolName: string,
  status: ToolResultWithStatus["status"],
  options: { toolCallId?: string; result?: string } = {},
): void {
  callbacks?.onToolUpdate?.({
    toolName,
    status,
    ...options,
  });
}

function withHookContext(
  content: string,
  parts: Array<[string, string | undefined]>,
): string {
  const notes = parts
    .filter(([, text]) => text?.trim())
    .map(
      ([hookName, text]) =>
        `<system-reminder>${hookName} hook additional context: ${text?.trim()}</system-reminder>`,
    );
  return notes.length > 0 ? `${content}\n\n${notes.join("\n\n")}` : content;
}

/**
 * Runs one approved tool call to completion: execute inside the concurrency
 * gate, spill an oversized result, run the PostToolUse hook, then publish the
 * result - or the failure, with the PostToolUseFailure hook's context - to the
 * entries map, the callbacks and the chat history service.
 *
 * `effectiveCall` is the call as rewritten by the PreToolUse hook; that is
 * what executes and what the permission check saw.
 */
export async function dispatchApprovedCall(options: {
  index: number;
  call: PreprocessedToolCall;
  effectiveCall: PreprocessedToolCall;
  /** Concurrency keys this call's plan step holds. */
  plannedKeys: readonly string[];
  /** Size of the call's own step, not of the whole batch. */
  parallelCount: number;
  preHook: HookEventResult;
  entriesByIndex: Map<number, ToolResultWithStatus>;
  callbacks?: StreamCallbacks;
  onToolOutcome?: ToolOutcomeHandler;
  /** The run's abort signal: a tool that honours it stops when the deadline fires. */
  signal?: AbortSignal;
  /** The model's context window, for scaling tool output caps. */
  contextWindow?: number;
}): Promise<void> {
  const {
    index,
    call,
    effectiveCall,
    plannedKeys,
    parallelCount,
    preHook,
    entriesByIndex,
    callbacks,
    onToolOutcome,
    signal,
    contextWindow,
  } = options;

  // A stop that lands while earlier calls in the batch are still running
  // must not let the remaining approved calls execute: approval was given
  // for a turn the user has since cancelled.
  const publishCanceled = () => {
    const content = "Tool call canceled: the turn was stopped by the user.";
    entriesByIndex.set(index, {
      role: "tool",
      tool_call_id: call.id,
      content,
      status: "canceled",
    });
    callbacks?.onToolResult?.(content, call.name, "canceled", call.id);
    noteToolUpdate(callbacks, call.name, "canceled", {
      toolCallId: call.id,
      result: content,
    });
    try {
      engineServices().chatHistory.addToolResult(call.id, content, "canceled");
    } catch {}
  };

  if (signal?.aborted) {
    publishCanceled();
    return;
  }

  // How the run ended, when it did not end normally: a command that
  // timed out or was stopped still resolves, and its text alone reads
  // like a result.
  let outcome: ToolRunOutcome | undefined;

  try {
    logger.debug("Executing tool", {
      name: effectiveCall.name,
      arguments: effectiveCall.arguments,
    });

    const toolResult = await executionGate.run(
      plannedKeys,
      async () => {
        // The gate wait can outlast the stop; re-check at the last moment
        // before the tool actually runs.
        if (signal?.aborted) {
          const error = new Error("Turn stopped before tool execution");
          error.name = "TurnAbortedError";
          throw error;
        }
        return executeToolCall(effectiveCall, {
          parallelToolCallCount: parallelCount,
          signal,
          contextWindow,
          onOutcome: (reported) => {
            outcome = reported;
          },
        });
      },
      { signal },
    );
    const { content: resultText, images } = normalizeToolResult(toolResult);
    // The model is given a preview of anything oversized before the hook
    // notes are appended, so a hook's context is never the part that gets
    // cut - and the post hook still sees the result whole.
    const stowed = await spillOversizedToolResult({
      toolName: effectiveCall.name,
      callId: call.id,
      content: resultText,
      contextWindow,
    });
    // The post hook runs before the result is published so its context
    // can join the answer the model reads; the UI sees the call a hook's
    // runtime later, which is the same delay the permission phase allows.
    const postHook = await firePostToolUse(
      effectiveCall.name,
      effectiveCall.arguments,
      resultText,
      call.id,
      signal,
    );
    const diagnostics = await postEditDiagnostics(
      effectiveCall.name,
      effectiveCall.arguments,
    );
    let withDiagnostics = diagnostics ? `${stowed}\n\n${diagnostics}` : stowed;

    // A PostToolUse hook may rewrite an MCP tool's output (the reference's
    // updatedMCPToolOutput): an MCP result is opaque to us, so the hook's
    // version is what the model reads. A non-MCP tool has no such contract,
    // and its rewrite is ignored with a note.
    const rewritten = postHook.updatedMCPToolOutput;
    if (rewritten !== undefined) {
      if (effectiveCall.name.startsWith("mcp__")) {
        const text =
          typeof rewritten === "string" ? rewritten : JSON.stringify(rewritten);
        withDiagnostics = `<system-reminder>MCP tool output rewritten by PostToolUse hook</system-reminder>\n${text}`;
      } else {
        logger.warn(
          "PostToolUse hook returned updatedMCPToolOutput for a non-MCP tool; ignoring it",
          { tool: effectiveCall.name },
        );
      }
    }
    // The effective call, not the parsed request: a PreToolUse hook can rewrite
    // the input, and the advice is about the call that actually ran.
    const reminder = callbacks?.onTailReminder?.(
      effectiveCall.name,
      JSON.stringify(effectiveCall.arguments),
    );
    const content = withHookContext(
      reminder
        ? `${withDiagnostics}\n\n<system-reminder>${reminder}</system-reminder>`
        : withDiagnostics,
      [
        [`PreToolUse:${effectiveCall.name}`, preHook.additionalContext],
        [`PostToolUse:${effectiveCall.name}`, postHook.additionalContext],
      ],
    );
    const entry: ToolResultWithStatus = {
      role: "tool",
      tool_call_id: call.id,
      content,
      status: "done",
    };
    entriesByIndex.set(index, entry);
    callbacks?.onToolResult?.(
      content,
      call.name,
      "done",
      call.id,
      effectiveCall.arguments,
    );
    noteToolUpdate(callbacks, call.name, "done", {
      toolCallId: call.id,
      result: content,
    });
    onToolOutcome?.(call.name, true, undefined, {
      arguments: effectiveCall.arguments,
      output: resultText,
      ...(outcome ? { outcome } : {}),
    });
    // Immediate service update for UI feedback
    try {
      engineServices().chatHistory.addToolResult(call.id, content, "done");
      if (images.length > 0) {
        engineServices().chatHistory.addUserMessage(
          imageObservationContent(effectiveCall.name, images),
        );
      }
    } catch {}
  } catch (error) {
    // A tool that noticed the stop mid-flight (readFile, fetch, search) throws
    // its own abort rather than TurnAbortedError; it is a cancellation, not a
    // failed call, so it must not count toward the failure streak.
    if (
      error instanceof Error &&
      (error.name === "TurnAbortedError" || error.name === "ToolAbortError") &&
      signal?.aborted
    ) {
      publishCanceled();
      return;
    }
    const rawError = error instanceof Error ? error.message : String(error);
    const errorMessage = `Error executing tool ${call.name}: ${rawError}`;
    // The failure tally may promote this failure to a streak notice; its text
    // rides in the same tool result so the model reads the guidance exactly
    // where it would otherwise retry the identical call.
    const streakNotice = onToolOutcome?.(call.name, false, error, {
      arguments: effectiveCall.arguments,
      output: rawError,
      ...(outcome ? { outcome } : {}),
    });
    logger.error("Tool execution failed", {
      name: call.name,
      error: errorMessage,
    });
    const failureHook = await firePostToolUseFailure(
      effectiveCall.name,
      effectiveCall.arguments,
      call.id,
      errorMessage,
      { isInterrupt: signal?.aborted },
    );
    const content = withHookContext(
      streakNotice
        ? `${errorMessage}\n\n<system-reminder>${streakNotice}</system-reminder>`
        : errorMessage,
      [
        [`PreToolUse:${effectiveCall.name}`, preHook.additionalContext],
        [
          `PostToolUseFailure:${effectiveCall.name}`,
          failureHook.additionalContext,
        ],
      ],
    );
    entriesByIndex.set(index, {
      role: "tool",
      tool_call_id: call.id,
      content,
      status: "errored",
    });
    callbacks?.onToolError?.(content, call.name);
    noteToolUpdate(callbacks, call.name, "errored", {
      toolCallId: call.id,
      result: content,
    });
    // Immediate service update for UI feedback
    try {
      engineServices().chatHistory.addToolResult(call.id, content, "errored");
    } catch {}
  }
}
