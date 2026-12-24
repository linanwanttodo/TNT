/**
 * What a round that returned nothing actually means.
 *
 * A turn with no text and no tool calls used to look the same as a finished
 * answer: the loop saw "no tool calls" and ended, so a content filter, a
 * reasoning-only reply and a transient upstream flake all surfaced as a
 * silent success. The causes call for opposite handling:
 *
 * - a content filter reproduces on every attempt and needs a different
 *   prompt, so retrying only spends tokens on the same refusal;
 * - a reply that carried only reasoning was cut before the answer, so one
 *   bounded nudge asking for the answer usually recovers it;
 * - a provider that announced a tool call but delivered none left the turn
 *   blocked, so the model is asked to re-emit a complete call;
 * - a clean `stop`, or a stream that ended without any finish reason, with
 *   nothing in it is an upstream flake worth retrying;
 * - an explicit but unrecognised finish reason cannot be trusted as
 *   completion and is reported instead of being retried blindly.
 *
 * Everything here is pure so the policy can be tested without a provider.
 */

import { isLengthFinishReason } from "./lengthRecovery.js";

export type EmptyResponseKind =
  | "content_filter"
  | "reasoning_only"
  | "tool_blocked"
  | "transient_empty"
  | "unknown_finish";

export type EmptyResponseClassification =
  { kind: "not_empty" } | { kind: EmptyResponseKind; retryable: boolean };

export interface EmptyResponseRecoveryState {
  retries: number;
}

export function createEmptyResponseRecoveryState(): EmptyResponseRecoveryState {
  return { retries: 0 };
}

/**
 * How many times one turn may re-ask after a retryable empty reply. Two covers
 * a single upstream flake and a reasoning-only answer without letting a model
 * that keeps producing nothing burn the whole turn budget.
 */
export const MAX_EMPTY_RESPONSE_RETRIES = 2;

const CONTENT_FILTER_FINISH_REASONS: ReadonlySet<string> = new Set([
  "content_filter",
  "content-filter",
  "content_filtered",
  "refusal",
  "safety",
  "recitation",
  "blocked",
]);

const TOOL_FINISH_REASONS: ReadonlySet<string> = new Set([
  "tool_calls",
  "tool-calls",
  "function_call",
  "function_calls",
]);

const CLEAN_FINISH_REASONS: ReadonlySet<string> = new Set([
  "stop",
  "end_turn",
  "end-turn",
  "stop_sequence",
  "complete",
  "completed",
  "finished",
]);

function normalizeFinishReason(finishReason?: string): string {
  return typeof finishReason === "string"
    ? finishReason.trim().toLowerCase()
    : "";
}

/**
 * Classify a round that produced no visible output.
 *
 * Length finishes are left to the truncation recovery layer and count as
 * "not_empty" here so the two budgets never classify the same round.
 */
export function classifyEmptyResponse(input: {
  content: string;
  reasoning?: string;
  toolCallCount: number;
  finishReason?: string;
}): EmptyResponseClassification {
  const content = input.content ?? "";
  if (content.trim().length > 0 || input.toolCallCount > 0) {
    return { kind: "not_empty" };
  }

  const finishReason = normalizeFinishReason(input.finishReason);
  if (isLengthFinishReason(finishReason)) {
    return { kind: "not_empty" };
  }

  if (CONTENT_FILTER_FINISH_REASONS.has(finishReason)) {
    return { kind: "content_filter", retryable: false };
  }

  if (TOOL_FINISH_REASONS.has(finishReason)) {
    return { kind: "tool_blocked", retryable: true };
  }

  if ((input.reasoning ?? "").trim().length > 0) {
    return { kind: "reasoning_only", retryable: true };
  }

  if (finishReason === "" || CLEAN_FINISH_REASONS.has(finishReason)) {
    return { kind: "transient_empty", retryable: true };
  }

  return { kind: "unknown_finish", retryable: false };
}

/** The nudge appended for retryable kinds that need the model to change course. */
export function emptyResponseNudge(
  kind: EmptyResponseKind,
): string | undefined {
  if (kind === "reasoning_only") {
    return REASONING_ONLY_NUDGE;
  }
  if (kind === "tool_blocked") {
    return TOOL_BLOCKED_NUDGE;
  }
  return undefined;
}

export const REASONING_ONLY_NUDGE =
  "[System notice] Your previous reply contained only reasoning and no answer " +
  "or tool call. Write the answer or emit the tool call now, using the " +
  "reasoning you already produced.";

export const TOOL_BLOCKED_NUDGE =
  "[System notice] Your previous reply signalled a tool call but no complete " +
  "tool call arrived; it may have been malformed or blocked. Re-emit the " +
  "complete tool call with valid JSON arguments.";

/** The one-line notice shown while a retryable empty reply is being retried. */
export function emptyResponseRetryNotice(
  kind: EmptyResponseKind,
  attempt: number,
  maxAttempts: number,
): string {
  const reason =
    kind === "reasoning_only"
      ? "the model returned only reasoning"
      : kind === "tool_blocked"
        ? "the model announced a tool call that never arrived"
        : "the model returned an empty reply";
  return `Retrying (${attempt}/${maxAttempts}): ${reason}.`;
}

/** The terminal notice each unrecoverable kind owes the user. */
export function emptyResponseTerminalNotice(kind: EmptyResponseKind): string {
  switch (kind) {
    case "content_filter":
      return (
        "The model returned no content because the response was blocked by a " +
        "content filter. Retrying is unlikely to help - try rephrasing the " +
        "request."
      );
    case "reasoning_only":
      return (
        "The model returned only reasoning and no answer after retries. Try " +
        "again, raise the output token limit, or switch to a model that " +
        "finishes its replies."
      );
    case "tool_blocked":
      return (
        "The model announced a tool call but no complete call arrived after " +
        "retries. Try again or simplify the requested tool arguments."
      );
    case "transient_empty":
      return (
        "The model returned an empty reply after retries. The provider may be " +
        "having a transient problem - try again shortly."
      );
    case "unknown_finish":
      return (
        "The model ended without a recognized finish reason and produced no " +
        "output. Check the provider's response or switch models."
      );
  }
}
