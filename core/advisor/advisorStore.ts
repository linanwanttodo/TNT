import type { AdvisorNote } from "./advisorPrompt.js";

/**
 * The notes this session has already been given.
 *
 * The advisor is asked for a review whenever the primary agent reaches for it,
 * and a reviewer that raises the same finding twice adds nothing. The notes
 * already delivered are therefore remembered per session, so a repeat at the
 * same severity is dropped while a genuine escalation is kept.
 *
 * The store is in memory and per session: a new session starts with a clean
 * slate, and the process ending loses nothing that matters.
 */
const deliveredBySession = new Map<string, AdvisorNote[]>();

/** How many notes a session keeps for the repeat check. */
const MAX_REMEMBERED_NOTES = 64;

export function sessionKey(sessionId: string | undefined): string {
  return sessionId ?? "default";
}

export function deliveredNotes(sessionId: string | undefined): AdvisorNote[] {
  return deliveredBySession.get(sessionKey(sessionId)) ?? [];
}

/** Record the notes a review delivered, so the next review can drop repeats. */
export function rememberDeliveredNotes(
  sessionId: string | undefined,
  notes: readonly AdvisorNote[],
): void {
  if (notes.length === 0) return;
  const key = sessionKey(sessionId);
  const existing = deliveredBySession.get(key) ?? [];
  const merged = [...existing, ...notes].slice(-MAX_REMEMBERED_NOTES);
  deliveredBySession.set(key, merged);
}

/** Forget a session's notes; used when a session ends or is replaced. */
export function clearDeliveredNotes(sessionId: string | undefined): void {
  deliveredBySession.delete(sessionKey(sessionId));
}
