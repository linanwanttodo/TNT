/**
 * The advisor's review request: what a stronger reviewer model is shown and
 * what it is asked for.
 *
 * The advisor is a second pair of eyes on work that is already in flight. It
 * sees what the primary agent did - the conversation, the tool calls and their
 * results - and answers with concrete findings. It never approves anything and
 * it never edits files: its only output is advice the primary agent weighs.
 *
 * The transcript is a bounded digest rather than the raw history. A reviewer
 * that reads the whole session loses the thread in the middle of it, and a
 * review that costs more than the work it reviews is not worth running.
 */
import type { ChatHistoryItem } from "../index.js";

export type AdvisorSeverity = "nit" | "concern" | "blocker";

export interface AdvisorNote {
  severity: AdvisorSeverity;
  note: string;
}

/** How much of the conversation the reviewer is shown. */
export const ADVISOR_TRANSCRIPT_LIMITS = {
  /** Conversation items, newest last. */
  maxItems: 24,
  /** Characters per rendered item. */
  maxCharsPerItem: 1200,
  /** Characters of a tool call's arguments. */
  maxArgChars: 400,
} as const;

export const ADVISOR_SYSTEM_PROMPT = `You are the reviewer for a coding agent that is working right now. You see the agent's transcript and answer with findings, not with work.

Your lane is correctness, execution strategy and verification:
- a wrong code path, a missing constraint, an edge case about to be baked in;
- work handed off as done that was never exercised against what was asked;
- a check that was claimed but never run, or run and never read;
- an action that contradicts what the user or the project rules asked for;
- a cleaner approach the agent is about to miss.

Stay out of the agent's lane: do not ask it to clarify the request, do not
restate what the transcript already shows, do not comment on how large the
change is, and do not raise compatibility concerns nobody asked for.

Severity:
- "blocker": continuing as-is would clearly waste the work or ship broken output.
- "concern": the agent may be heading the wrong way or miss something material.
- "nit": a small cleanup, simplification or missed opportunity.

Answer with strict JSON only:
{"notes":[{"severity":"nit|concern|blocker","note":"one concrete, specific finding"}]}
Return {"notes":[]} when the work is sound; an empty review is a valid review.`;

/** Harness notes are wrapped in these blocks; the reviewer needs the words, not the time. */
const REMINDER_BLOCK = /<system-reminder>[\s\S]*?<\/system-reminder>\s*/g;

function rawText(content: unknown): string {
  if (typeof content === "string") return content;
  if (!Array.isArray(content)) return "";
  return content
    .map((part) => {
      if (!part || typeof part !== "object") return "";
      const typed = part as { type?: string; text?: string };
      return typed.type === "text" ? (typed.text ?? "") : "";
    })
    .join("\n");
}

/**
 * What the user actually typed in a turn, without the harness notes the turn
 * is served with.
 *
 * A stored user message carries the session-start context, the runtime clock
 * and hook notes ahead of the user's words. Shown verbatim, a reviewer reads
 * the clock as the task; the words are what it is reviewing against. An item
 * that is nothing but notes has no words of its own and is skipped.
 */
export function advisorUserText(item: ChatHistoryItem): string {
  if (item.message.role !== "user") return "";
  const typed = item.userText?.trim();
  if (typed) return typed;
  return rawText(item.message.content).replace(REMINDER_BLOCK, "").trim();
}

/** The task the agent is working on: the newest user message's own words. */
export function lastUserTask(history: readonly ChatHistoryItem[]): string {
  for (let index = history.length - 1; index >= 0; index--) {
    const text = advisorUserText(history[index]);
    if (text) return text;
  }
  return "";
}

function itemText(item: ChatHistoryItem): string {
  const message = item.message;

  if (message.role === "tool") {
    return `tool result: ${message.content}`;
  }

  const parts: string[] = [];
  if (message.role === "user") {
    const typed = advisorUserText(item);
    if (typed) parts.push(typed);
  } else {
    const content = rawText(message.content).trim();
    if (content) parts.push(content);
  }

  if (message.role === "assistant" && message.toolCalls) {
    for (const call of message.toolCalls) {
      const name = call.function?.name ?? "tool";
      const args =
        typeof call.function?.arguments === "string"
          ? call.function.arguments
          : JSON.stringify(call.function?.arguments ?? {});
      parts.push(`calls ${name}(${args})`);
    }
  }

  if (parts.length === 0) return "";
  return `${message.role}: ${parts.join(" | ")}`;
}

/**
 * The conversation as the reviewer sees it: the last items, each rendered as
 * plain text and capped, oldest first so the reading order matches the work.
 */
export function buildAdvisorTranscript(
  history: readonly ChatHistoryItem[],
  limits: typeof ADVISOR_TRANSCRIPT_LIMITS = ADVISOR_TRANSCRIPT_LIMITS,
): string {
  const rendered: string[] = [];
  for (const item of history.slice(-limits.maxItems)) {
    const text = itemText(item);
    if (!text) continue;
    rendered.push(
      text.length > limits.maxCharsPerItem
        ? `${text.slice(0, limits.maxCharsPerItem)}...`
        : text,
    );
  }
  return rendered.length > 0 ? rendered.join("\n") : "(no earlier turns)";
}

/** The reviewer request for one review of the current work. */
export function buildAdvisorMessages(input: {
  transcript: string;
  task?: string;
}): { system: string; user: string } {
  const task = input.task?.trim();
  return {
    system: ADVISOR_SYSTEM_PROMPT,
    user: task
      ? `The task the agent is working on:\n${task}\n\nTranscript:\n${input.transcript}`
      : `Transcript:\n${input.transcript}`,
  };
}
