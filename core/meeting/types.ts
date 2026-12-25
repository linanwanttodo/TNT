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
  "idle" | "broadcast" | "report" | "review" | "summary" | "stopped" | "done";

export type MemberStatus =
  "idle" | "working" | "reported" | "failed" | "stopped";

export type MemberKind = "native" | "acp";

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
  /** Native subagent or an external agent kernel. Defaults to native. */
  kind?: MemberKind;
  /**
   * External kernel this member is locked to. Set at creation and never
   * changed afterwards: session formats differ per kernel, so a member
   * cannot switch kernels mid-meeting.
   */
  kernelId?: string;
  kernelName?: string;
  /** Isolated checkout this member may write to, when isolation is on. */
  worktreePath?: string;
  /** Branch carrying this member's worktree commits. */
  branch?: string;
  /** Last failure, shown verbatim. Cleared when the member runs again. */
  failure?: string;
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
export interface PermissionOption {
  id: string;
  label: string;
  /** allow_once | allow_always | reject_once | reject_always, when known. */
  kind?: string;
}

/**
 * A member asking the host (the user) for permission mid-run. The room
 * forwards it to the surface; the member waits for the answer. Nothing is
 * auto-approved by the room itself.
 */
export interface MeetingPermissionRequest {
  id: string;
  memberId: string;
  title: string;
  detail?: string;
  options: PermissionOption[];
}

export interface MemberRunContext {
  /**
   * Forward a permission question to the host. Resolves with the chosen
   * option id, or null when the host denied/cancelled or the run aborted.
   */
  requestPermission: (request: {
    title: string;
    detail?: string;
    options: PermissionOption[];
  }) => Promise<string | null>;
}

export type MemberRunner = (
  member: MeetingMember,
  prompt: string,
  signal: AbortSignal,
  context?: MemberRunContext,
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
  | { type: "budget"; budget: MeetingBudget }
  | { type: "permission"; request: MeetingPermissionRequest }
  | { type: "permissionResolved"; requestId: string; optionId: string | null };

/** Synced bodies are capped so one verbose member cannot flood the room. */
export const MAX_BODY_BYTES = 16 * 1024;

export function capBody(body: string): string {
  const bytes = new TextEncoder().encode(body);
  if (bytes.length <= MAX_BODY_BYTES) return body;
  // Cut on a character boundary so the retained text cannot end on the
  // replacement glyph half a multi-byte character would decode to.
  let end = MAX_BODY_BYTES;
  if ((bytes[end] & 0xc0) === 0x80) {
    while (end > 0 && (bytes[end] & 0xc0) === 0x80) end -= 1;
  }
  const cut = new TextDecoder().decode(bytes.slice(0, end));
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

/** External kernel as shown to surfaces. Never carries env (may hold secrets). */
export interface MeetingKernelView {
  id: string;
  name: string;
  command: string;
  args: string[];
  installed: boolean;
  /** External tool the kernel was discovered from, when it was. */
  source?: string;
}

export interface MeetingMemberSpec {
  kind: MemberKind;
  /** Native role label, or "external" for kernel members. */
  role: string;
  name?: string;
  kernelId?: string;
}

export interface MeetingCreateRequest {
  topic: string;
  members: MeetingMemberSpec[];
  maxRounds?: number;
  maxUsd?: number;
  maxTokens?: number;
  /** Isolate members in git worktrees when possible. Default true. */
  isolate?: boolean;
}

export interface MeetingMergePlanView {
  memberId: string;
  branch: string;
  changedFiles: string[];
  diffStat: string;
  conflicts: string[];
  empty: boolean;
}

export interface MeetingHostState {
  snapshot: MeetingSnapshot | null;
  pendingPermissions: MeetingPermissionRequest[];
  kernels: MeetingKernelView[];
  kernelErrors: string[];
  /** Why isolation is not in effect, when it is not. */
  isolationNote?: string;
  running: boolean;
}
