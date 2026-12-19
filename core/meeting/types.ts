/**
 * Meeting room contracts shared by every surface (panel, CLI, tests).
 *
 * A meeting member is a full agent session, not a chat account. The room
 * therefore syncs only conclusion bodies between members; tool operations
 * and command output stay inside the member's own session ("process"),
 * reachable by opening that session. Syncing process would make every
 * member carry every other member's tool log, so context cost would grow
 * multiplicatively instead of additively.
 */

export type MeetingPhase =
  | "idle"
  | "broadcast"
  | "report"
  | "review"
  | "summary"
  | "stopped"
  | "done";

export type MemberStatus =
  | "idle"
  | "working"
  | "reported"
  | "failed"
  | "stopped";

export interface MeetingMember {
  id: string;
  /** Display name, also the @mention handle. */
  name: string;
  /** Role template this member runs (roster name). */
  role: string;
  status: MemberStatus;
  /** Member's own session, where its full process lives. */
  sessionId?: string;
  roundsSpoken: number;
}

export interface MeetingMessage {
  id: string;
  round: number;
  phase: MeetingPhase;
  /** Member id, "host" (the user), or "system". */
  authorId: string;
  /** Conclusion body only. Never tool calls or command output. */
  body: string;
  mentions: string[];
  ts: number;
}

export interface MeetingBoard {
  goal: string;
  findings: string[];
  decisions: string[];
  todos: string[];
}

export interface MeetingBudget {
  maxRounds: number;
  maxUsd?: number;
  maxTokens?: number;
  spentUsd: number;
  spentTokens: number;
}

export interface MemberRunResult {
  /** The member's conclusion body, the only part synced to the room. */
  body: string;
  sessionId?: string;
  usage?: { tokens?: number; usd?: number };
  /**
   * Process detail (tool calls, command output). Stored against the
   * member for inspection, never synced into other members' context.
   */
  processLog?: string;
}

/**
 * Host-provided member execution. The room owns scheduling, sync and
 * budget; the host owns how a member actually runs (native subagent in
 * the MVP). Must reject or resolve promptly when `signal` aborts.
 */
export type MemberRunner = (
  member: MeetingMember,
  prompt: string,
  signal: AbortSignal,
) => Promise<MemberRunResult>;

export interface MeetingSnapshot {
  topic: string;
  phase: MeetingPhase;
  round: number;
  members: MeetingMember[];
  messages: MeetingMessage[];
  board: MeetingBoard;
  budget: MeetingBudget;
}

export type MeetingEvent =
  | { type: "message"; message: MeetingMessage }
  | { type: "member"; member: MeetingMember }
  | { type: "board"; board: MeetingBoard }
  | { type: "phase"; phase: MeetingPhase; round: number }
  | { type: "budget"; budget: MeetingBudget };

/** Synced bodies are capped so one verbose member cannot flood the room. */
export const MAX_BODY_BYTES = 16 * 1024;

export function capBody(body: string): string {
  const bytes = new TextEncoder().encode(body);
  if (bytes.length <= MAX_BODY_BYTES) return body;
  const cut = new TextDecoder().decode(bytes.slice(0, MAX_BODY_BYTES));
  return `${cut}\n[body truncated at ${MAX_BODY_BYTES} bytes; full text stays in the member session]`;
}

/** Parse @name mentions against known member names. */
export function parseMentions(
  text: string,
  members: readonly MeetingMember[],
): string[] {
  const found: string[] = [];
  for (const member of members) {
    const pattern = new RegExp(
      `@${member.name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}(?![\\w-])`,
      "i",
    );
    if (pattern.test(text)) found.push(member.id);
  }
  return found;
}
