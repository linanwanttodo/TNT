import { MAX_ACTIVE_MEMORIES } from "./memoryIndex.js";
import { daysBetween, isoDateOf, type MemoryHeader } from "./memoryTypes.js";

/**
 * Which memories stay active. Three things retire one, and each is named in the
 * reason so /memory prune can say what it did: an explicit `expires` date that
 * has passed, a slug another memory declares in `supersedes`, and the capacity
 * ceiling, which drops the oldest first because age is the only signal that
 * survives without a write to the file.
 *
 * Nothing here deletes. A retired memory moves to `archive/` beside its
 * directory, so a wrong expiry or a bad supersedes line is one `mv` away from
 * being undone.
 */
export type ArchiveReason = "expired" | "superseded" | "over-capacity";

export interface ArchivedMemory {
  readonly header: MemoryHeader;
  readonly reason: ArchiveReason;
}

export interface RetentionPlan {
  /** Still recalled, newest first. */
  readonly active: readonly MemoryHeader[];
  readonly archived: readonly ArchivedMemory[];
}

export const DEFAULT_MAX_ACTIVE = MAX_ACTIVE_MEMORIES;

/** `expires` is inclusive: a memory now says it stops today. */
export function isExpired(header: MemoryHeader, today: string): boolean {
  return header.expires !== undefined && header.expires <= today;
}

/** Slugs that a live memory replaces. An expired claim replaces nothing. */
export function supersededSlugs(
  headers: readonly MemoryHeader[],
  today: string,
): ReadonlySet<string> {
  const replaced = new Set<string>();
  for (const header of headers) {
    if (isExpired(header, today)) continue;
    for (const slug of header.supersedes) {
      if (slug !== header.slug) replaced.add(slug);
    }
  }
  return replaced;
}

export function planRetention(
  headers: readonly MemoryHeader[],
  options: { readonly today: string; readonly maxActive?: number },
): RetentionPlan {
  const { today } = options;
  const maxActive = options.maxActive ?? DEFAULT_MAX_ACTIVE;
  const superseded = supersededSlugs(headers, today);

  const surviving: MemoryHeader[] = [];
  const archived: ArchivedMemory[] = [];

  for (const header of headers) {
    if (isExpired(header, today)) {
      archived.push({ header, reason: "expired" });
    } else if (superseded.has(header.slug)) {
      archived.push({ header, reason: "superseded" });
    } else {
      surviving.push(header);
    }
  }

  surviving.sort((a, b) => {
    if (a.updated !== b.updated) return a.updated < b.updated ? 1 : -1;
    return a.slug < b.slug ? -1 : 1;
  });

  for (const header of surviving.splice(Math.max(0, maxActive))) {
    archived.push({ header, reason: "over-capacity" });
  }

  return { active: surviving, archived };
}

/**
 * Memories that say the same thing. Two files with the same normalised
 * description are a duplicate by construction - the description is what a
 * writer writes to be found, so two identical ones describe one memory written
 * twice, usually under two names because the second write missed the first.
 *
 * Reported, never merged: which of the two to keep is a judgement about their
 * bodies, and a store that silently picks one loses the other.
 */
export interface DuplicateGroup {
  readonly description: string;
  readonly slugs: readonly string[];
}

export function duplicateGroups(
  headers: readonly MemoryHeader[],
): DuplicateGroup[] {
  const byDescription = new Map<string, string[]>();
  for (const header of headers) {
    const key = header.description.replace(/\s+/g, " ").trim().toLowerCase();
    if (key === "") continue;
    const slugs = byDescription.get(key);
    if (slugs) slugs.push(header.slug);
    else byDescription.set(key, [header.slug]);
  }

  const groups: DuplicateGroup[] = [];
  for (const [description, slugs] of byDescription) {
    if (slugs.length > 1) {
      groups.push({ description, slugs: [...slugs].sort() });
    }
  }
  return groups.sort((a, b) => (a.slugs[0] < b.slugs[0] ? -1 : 1));
}

/**
 * How stale a recalled memory is, in the only unit the model reasons about
 * reliably. A date would be arithmetic; "today" is a fact.
 */
export function formatMemoryAge(updated: string, today: string): string {
  const days = daysBetween(updated, today);
  if (days === 0) return "today";
  if (days === 1) return "yesterday";
  return `${days} days ago`;
}

/** The age past which a recalled memory is presented as a snapshot. */
export const SNAPSHOT_AFTER_DAYS = 1;

export function isSnapshot(updated: string, today: string): boolean {
  return daysBetween(updated, today) > SNAPSHOT_AFTER_DAYS;
}

export function todayIso(now: Date = new Date()): string {
  return isoDateOf(now);
}
