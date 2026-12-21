import type {
  MeetingEvent,
  MeetingMember,
  MeetingSnapshot,
} from "core/meeting/types";

/**
 * Pure fold of MeetingRoom events into the snapshot the panel renders.
 * The room is the source of truth; the panel never invents state, it only
 * applies the events the room emits (message / member / board / phase /
 * budget) on top of the initial snapshot.
 */
export function applyMeetingEvent(
  snapshot: MeetingSnapshot,
  event: MeetingEvent,
): MeetingSnapshot {
  switch (event.type) {
    case "message": {
      if (snapshot.messages.some((m) => m.id === event.message.id)) {
        return snapshot;
      }
      return { ...snapshot, messages: [...snapshot.messages, event.message] };
    }
    case "member": {
      const exists = snapshot.members.some((m) => m.id === event.member.id);
      return {
        ...snapshot,
        members: exists
          ? snapshot.members.map((m) =>
              m.id === event.member.id ? event.member : m,
            )
          : [...snapshot.members, event.member],
      };
    }
    case "board":
      return { ...snapshot, board: event.board };
    case "phase":
      return { ...snapshot, phase: event.phase, round: event.round };
    case "budget":
      return { ...snapshot, budget: event.budget };
    case "permission":
    case "permissionResolved":
      // Permission state lives in the host state, not the snapshot.
      return snapshot;
  }
}

export function foldMeetingEvents(
  initial: MeetingSnapshot,
  events: readonly MeetingEvent[],
): MeetingSnapshot {
  return events.reduce(applyMeetingEvent, initial);
}

/**
 * Members matching a trailing `@partial` in the host input, for the
 * mention picker. Returns null when the caret text is not inside a
 * mention (no `@`, or whitespace after it), so the picker stays closed.
 */
export function mentionCandidates(
  textBeforeCaret: string,
  members: readonly MeetingMember[],
): MeetingMember[] | null {
  const match = textBeforeCaret.match(/(?:^|\s)@([^\s@]*)$/);
  if (!match) return null;
  const partial = match[1].toLowerCase();
  return members.filter((m) => m.name.toLowerCase().startsWith(partial));
}

/** Replace the trailing `@partial` with `@name `, keeping the rest intact. */
export function insertMention(
  text: string,
  caret: number,
  name: string,
): { text: string; caret: number } {
  const before = text.slice(0, caret);
  const after = text.slice(caret);
  const replaced = before.replace(/@[^\s@]*$/, `@${name} `);
  return { text: replaced + after, caret: replaced.length };
}

export function formatTokens(tokens: number): string {
  if (tokens >= 1000) {
    const value = tokens / 1000;
    return `${value >= 100 ? Math.round(value) : value.toFixed(1)}k`;
  }
  return String(tokens);
}
