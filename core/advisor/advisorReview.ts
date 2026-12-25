/**
 * The advisor's one review of the current work.
 *
 * The reviewer model is a separate model from the one doing the work, and it
 * is called with a strict JSON contract so the answer can be read without
 * guessing. A reviewer that is unavailable, that answers with something other
 * than the contract, or that fails outright, contributes nothing: the primary
 * agent's turn continues as if no review had been asked for. A reviewer that
 * cannot answer must never be the reason a turn fails.
 */
import type { ChatHistoryItem } from "../index.js";

import {
  buildAdvisorMessages,
  buildAdvisorTranscript,
  type AdvisorNote,
  type AdvisorSeverity,
} from "./advisorPrompt.js";
import { filterAdvisorNotes, formatAdvisorNotes } from "./advisorNotes.js";

/** The reviewer model call the advisor needs. */
export interface AdvisorLlmPort {
  chatCompletionNonStream(
    request: {
      model: string;
      messages: { role: "system" | "user"; content: string }[];
      max_tokens: number;
      stream: false;
    },
    signal: AbortSignal,
  ): Promise<unknown>;
}

export interface AdvisorReviewInput {
  llmApi: AdvisorLlmPort;
  /** The reviewer's model id. */
  model: string;
  history: readonly ChatHistoryItem[];
  /** The task the agent is working on, when the caller knows it. */
  task?: string;
  /** Notes already delivered in this session, so a repeat is dropped. */
  delivered?: readonly AdvisorNote[];
  signal?: AbortSignal;
  /** How long the reviewer may take before its answer is discarded. */
  timeoutMs?: number;
}

const DEFAULT_TIMEOUT_MS = 60_000;
const REVIEW_MAX_TOKENS = 1200;

function parseNotes(content: string): AdvisorNote[] | null {
  const trimmed = content.trim();
  const start = trimmed.indexOf("{");
  const end = trimmed.lastIndexOf("}");
  if (start < 0 || end <= start) return null;
  let parsed: unknown;
  try {
    parsed = JSON.parse(trimmed.slice(start, end + 1));
  } catch {
    return null;
  }
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
    return null;
  }
  const notes = (parsed as { notes?: unknown }).notes;
  if (!Array.isArray(notes)) return null;

  const result: AdvisorNote[] = [];
  for (const entry of notes) {
    if (!entry || typeof entry !== "object" || Array.isArray(entry)) continue;
    const record = entry as { severity?: unknown; note?: unknown };
    if (typeof record.note !== "string" || record.note.trim() === "") continue;
    const severity: AdvisorSeverity =
      record.severity === "blocker" || record.severity === "concern"
        ? record.severity
        : "nit";
    result.push({ severity, note: record.note.trim() });
  }
  return result;
}

export interface AdvisorReviewResult {
  /** The notes worth showing, already filtered. */
  notes: AdvisorNote[];
  /** The text the primary agent reads. Empty when the review had nothing. */
  text: string;
  /** Why the review produced nothing, when it did. */
  reason?: "noModel" | "unavailable" | "noUsableAnswer" | "nothingToSay";
}

/**
 * Ask the reviewer model what it sees, and return the notes it produced.
 *
 * The call is bounded by a timeout of its own so a slow reviewer cannot hold
 * the turn open; the caller's signal aborts it earlier when the run is
 * stopped.
 */
export async function runAdvisorReview(
  input: AdvisorReviewInput,
): Promise<AdvisorReviewResult> {
  if (!input.llmApi || !input.model) {
    return { notes: [], text: "", reason: "noModel" };
  }

  const timeout = AbortSignal.timeout(input.timeoutMs ?? DEFAULT_TIMEOUT_MS);
  const signal = input.signal
    ? AbortSignal.any([input.signal, timeout])
    : timeout;

  const transcript = buildAdvisorTranscript(input.history);
  const { system, user } = buildAdvisorMessages({
    transcript,
    task: input.task,
  });

  let content: string | undefined;
  try {
    const response = (await input.llmApi.chatCompletionNonStream(
      {
        model: input.model,
        messages: [
          { role: "system", content: system },
          { role: "user", content: user },
        ],
        max_tokens: REVIEW_MAX_TOKENS,
        stream: false,
      },
      signal,
    )) as { choices?: Array<{ message?: { content?: unknown } }> };
    const raw = response?.choices?.[0]?.message?.content;
    if (typeof raw === "string") content = raw;
  } catch (error) {
    if (input.signal?.aborted) throw error;
    return { notes: [], text: "", reason: "unavailable" };
  }

  if (content === undefined) {
    return { notes: [], text: "", reason: "noUsableAnswer" };
  }
  const parsed = parseNotes(content);
  if (parsed === null) {
    return { notes: [], text: "", reason: "noUsableAnswer" };
  }
  const notes = filterAdvisorNotes(parsed, { delivered: input.delivered });
  if (notes.length === 0) {
    return { notes: [], text: "", reason: "nothingToSay" };
  }
  return { notes, text: formatAdvisorNotes(notes) };
}
