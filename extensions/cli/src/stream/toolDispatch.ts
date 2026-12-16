import { engineServices } from "../engine/context.js";
import { firePostToolUse, firePostToolUseFailure } from "../hooks/fireHook.js";
import type { HookEventResult } from "../hooks/types.js";
import { executeToolCall } from "../tools/index.js";
import { ExecutionGate } from "../tools/specs/gate.js";
import type { PreprocessedToolCall } from "../tools/types.js";
import { logger } from "../utils/logger.js";

import type { ToolResultWithStatus } from "./permissionFlow.js";
import { postEditDiagnostics } from "./postEditDiagnostics.js";
import type { StreamCallbacks } from "./streamChatResponse.types.js";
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
 * A tool that had not finished when the run was interrupted. This is a
 * cancellation, not a failure: it must not reach the failure streak, the
 * PostToolUseFailure hook or the error log.
 */
export class ToolInterruptedError extends Error {
  constructor(toolName: string) {
    super(`Tool ${toolName} was interrupted before it finished.`);
    this.name = "ToolInterruptedError";
  }
}

/**
 * Settles when the tool does, or rejects as soon as the run is aborted. A tool
 * that ignores its signal still cannot hold the batch open: the turn ends, and
 * the late result is discarded when it eventually arrives.
 */
function abortable<T>(
  promise: Promise<T>,
  signal: AbortSignal | undefined,
  toolName: string,
): Promise<T> {
  if (!signal) {
    return promise;
  }
  if (signal.aborted) {
    return Promise.reject(new ToolInterruptedError(toolName));
  }
  return new Promise<T>((resolve, reject) => {
    const onAbort = () => reject(new ToolInterruptedError(toolName));
    signal.addEventListener("abort", onAbort, { once: true });
    promise.then(
      (value) => {
        signal.removeEventListener("abort", onAbort);
        resolve(value);
      },
      (error) => {
        signal.removeEventListener("abort", onAbort);
        reject(error);
      },
    );
  });
}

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
  onToolOutcome?: (
    toolName: string,
    succeeded: boolean,
    error?: unknown,
  ) => string | undefined;
  /** The run's abort signal: a tool that honours it stops when the deadline fires. */
  signal?: AbortSignal;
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
  } = options;

  try {
    logger.debug("Executing tool", {
      name: effectiveCall.name,
      arguments: effectiveCall.arguments,
    });

    const toolResult = await abortable(
      executionGate.run(
        plannedKeys,
        () =>
          executeToolCall(effectiveCall, {
            parallelToolCallCount: parallelCount,
            signal,
          }),
        { signal },
      ),
      signal,
      call.name,
    );
    const { content: resultText, images } = normalizeToolResult(toolResult);
    // The model is given a preview of anything oversized before the hook
    // notes are appended, so a hook's context is never the part that gets
    // cut - and the post hook still sees the result whole.
    const stowed = await spillOversizedToolResult({
      toolName: effectiveCall.name,
      callId: call.id,
      content: resultText,
    });
    // The post hook runs before the result is published so its context
    // can join the answer the model reads; the UI sees the call a hook's
    // runtime later, which is the same delay the permission phase allows.
    const postHook = await firePostToolUse(
      effectiveCall.name,
      effectiveCall.arguments,
      resultText,
      call.id,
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
    onToolOutcome?.(call.name, true);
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
    if (error instanceof ToolInterruptedError) {
      const message = error.message;
      entriesByIndex.set(index, {
        role: "tool",
        tool_call_id: call.id,
        content: message,
        status: "canceled",
      });
      callbacks?.onToolResult?.(message, call.name, "canceled", call.id);
      noteToolUpdate(callbacks, call.name, "canceled", {
        toolCallId: call.id,
        result: message,
      });
      try {
        engineServices().chatHistory.addToolResult(
          call.id,
          message,
          "canceled",
        );
      } catch {}
      return;
    }
    const errorMessage = `Error executing tool ${call.name}: ${
      error instanceof Error ? error.message : String(error)
    }`;
    // The failure tally may promote this failure to a streak notice; its text
    // rides in the same tool result so the model reads the guidance exactly
    // where it would otherwise retry the identical call.
    const streakNotice = onToolOutcome?.(call.name, false, error);
    logger.error("Tool execution failed", {
      name: call.name,
      error: errorMessage,
    });
    const failureHook = await firePostToolUseFailure(
      effectiveCall.name,
      effectiveCall.arguments,
      call.id,
      errorMessage,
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
