/**
 * What a review is allowed to say.
 *
 * A reviewer model that repeats itself, or that answers "Stop." after the work
 * is finished, turns the review into noise the primary agent has to read past
 * on every turn. The rules are therefore enforced here rather than left to the
 * reviewer's prompt: content-free phrases are dropped, a note that repeats an
 * earlier one at the same or a lower severity is dropped, and a review carries
 * a bounded number of notes.
 *
 * A note that escalates - the same finding raised again as a stronger severity -
 * is kept: that is a real change in the reviewer's judgement, not a repeat.
 */
import type { AdvisorNote, AdvisorSeverity } from "./advisorPrompt.js";

/** Severity order, lowest first. */
export const ADVISOR_SEVERITY_RANK: Record<AdvisorSeverity, number> = {
  nit: 1,
  concern: 2,
  blocker: 3,
};

export const ADVISOR_MAX_NOTES_PER_REVIEW = 8;

/**
 * Phrases that carry no actionable content. They are matched after
 * normalization, so "Stop.", "*Stop*" and "  stop  " are the same phrase.
 */
const NOISE_PHRASES = new Set([
  "stop",
  "stop here",
  "stop now",
  "halt",
  "abort",
  "done",
  "task done",
  "task complete",
  "complete",
  "finished",
  "ok",
  "okay",
  "no issue",
  "no issues",
  "no issue continue",
  "no concerns",
  "no concern",
  "nothing to add",
  "nothing to flag",
  "nothing to report",
  "no notes",
  "no further advice",
  "no further advice needed",
  "lgtm",
  "looks good",
  "all good",
  "on track",
  "agent is on track",
  "agent on track",
  "continue",
  "carry on",
]);

/** Case- and punctuation-insensitive key for a note. */
export function normalizeAdvisorNote(note: string): string {
  return note
    .toLowerCase()
    .normalize("NFKC")
    .replace(/[^\p{L}\p{N}]+/gu, " ")
    .trim();
}

export function isNoiseNote(note: string): boolean {
  const key = normalizeAdvisorNote(note);
  return key === "" || NOISE_PHRASES.has(key);
}

export interface AdvisorReviewFilterOptions {
  /** Notes a review may carry. */
  maxNotes?: number;
  /** Notes already delivered in this session, newest last. */
  delivered?: readonly AdvisorNote[];
}

/**
 * The notes a review contributes, in the order they were raised.
 *
 * The filter runs in the order the rules matter: a content-free note is
 * dropped first and costs nothing, then a note that repeats an earlier one at
 * the same or a lower severity, and only then the per-review budget. A
 * suppressed note therefore never takes the slot a real finding would use.
 */
export function filterAdvisorNotes(
  notes: readonly AdvisorNote[],
  options: AdvisorReviewFilterOptions = {},
): AdvisorNote[] {
  const maxNotes = options.maxNotes ?? ADVISOR_MAX_NOTES_PER_REVIEW;
  const delivered = options.delivered ?? [];
  const highestRank = new Map<string, number>();
  for (const note of delivered) {
    const key = normalizeAdvisorNote(note.note);
    const rank = ADVISOR_SEVERITY_RANK[note.severity];
    highestRank.set(key, Math.max(highestRank.get(key) ?? 0, rank));
  }

  const kept: AdvisorNote[] = [];
  for (const note of notes) {
    if (isNoiseNote(note.note)) continue;
    const key = normalizeAdvisorNote(note.note);
    const rank = ADVISOR_SEVERITY_RANK[note.severity];
    const seenRank = highestRank.get(key) ?? 0;
    if (rank <= seenRank) continue;
    highestRank.set(key, rank);
    kept.push(note);
    if (kept.length >= maxNotes) break;
  }
  return kept;
}

/**
 * The notes as the primary agent reads them: one XML-ish element per note,
 * severity as an attribute. The guidance attribute is the only cue about how
 * to treat the review - the primary agent's own instructions never mention it.
 */
export function formatAdvisorNotes(notes: readonly AdvisorNote[]): string {
  return notes
    .map(
      (note) =>
        `<advisory severity="${note.severity}" guidance="weigh, don't blindly obey">\n${note.note}\n</advisory>`,
    )
    .join("\n");
}
