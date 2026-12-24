import {
  candidateSlugs,
  fieldTokens,
  normalizeTokens,
  type MemoryFieldTokens,
  type MemoryIndex,
} from "./memoryIndex.js";
import { daysBetween, type MemoryHeader } from "./memoryTypes.js";

/**
 * Deterministic ranking, in one pure function so a table of query/expected
 * order can be unit tested. There is no model in this path: a recall that costs
 * a request is a recall that cannot run on a small machine, and one that
 * returns a different answer for the same input cannot be tested at all.
 *
 * The weights say what a hit is worth. A match in the description is what the
 * writer intended the memory to be found by; a tag match is a claim about a
 * whole topic; a name match is often a coincidence of a shared word. Age is a
 * separate, bounded term: it never overrides a real match (the maximum it can
 * add is less than one description hit), it only orders memories that already
 * match.
 */
export const DESCRIPTION_HIT = 2.0;
export const TAG_HIT = 1.5;
export const NAME_HIT = 1.0;
export const TYPE_AFFINITY = 0.3;
export const RECENCY_WEIGHT = 1.2;
export const RECENCY_HALF_LIFE_DAYS = 45;
/** A long description must not outrank a short one by repeating itself. */
export const MAX_HITS_PER_FIELD = 3;
/** Below this the match is one incidental shared word; not worth a slot. */
export const MIN_SCORE = 0.5;

export type MemoryProfile = "default" | "plan" | "debug" | "review";

export interface RecallQuery {
  /** Session context: project path, team, goal. Free text, tokenised. */
  readonly text: string;
  readonly profile?: MemoryProfile;
}

export interface ScoredMemory {
  readonly header: MemoryHeader;
  readonly score: number;
  /** Description, tag and name hits before any bonus; 0 means no match. */
  readonly relevance: number;
  readonly matched: readonly string[];
  readonly ageDays: number;
}

/**
 * Which memory type the work of a profile leans on. A debugging session wants
 * the feedback and project notes; a review wants the project conventions. The
 * bonus is small on purpose: it breaks ties among matches, it does not invent
 * one.
 */
const PROFILE_TYPES: Record<MemoryProfile, readonly string[]> = {
  default: [],
  plan: ["project"],
  debug: ["feedback", "project"],
  review: ["reference", "project"],
};

function hitsIn(
  field: readonly string[],
  tokens: ReadonlySet<string>,
  matched: Set<string>,
): number {
  let hits = 0;
  for (const token of field) {
    if (!tokens.has(token)) continue;
    matched.add(token);
    hits += 1;
    if (hits >= MAX_HITS_PER_FIELD) break;
  }
  return hits;
}

export function scoreMemory(
  header: MemoryHeader,
  tokens: ReadonlySet<string>,
  today: string,
  profile?: MemoryProfile,
  fields?: MemoryFieldTokens,
): ScoredMemory {
  const perField = fields ?? fieldTokens(header);
  const matched = new Set<string>();
  const descriptionHits = hitsIn(perField.description, tokens, matched);
  const tagHits = hitsIn(perField.tags, tokens, matched);
  const nameHits = hitsIn(perField.name, tokens, matched);

  const relevance =
    DESCRIPTION_HIT * descriptionHits + TAG_HIT * tagHits + NAME_HIT * nameHits;

  const ageDays = daysBetween(header.updated, today);
  const recency =
    RECENCY_WEIGHT * Math.pow(0.5, ageDays / RECENCY_HALF_LIFE_DAYS);

  const wanted = profile ? PROFILE_TYPES[profile] : [];
  const affinity = wanted.includes(header.type) ? TYPE_AFFINITY : 0;

  return {
    header,
    relevance,
    matched: [...matched].sort(),
    ageDays,
    score: relevance === 0 ? 0 : relevance + affinity + recency,
  };
}

/**
 * Memories for this query, best first. Ties break on the newer memory and then
 * on the slug, so the same index and query always produce the same order - the
 * injected text is part of a cached prefix and must not shuffle.
 */
export function rankMemories(
  index: MemoryIndex,
  query: RecallQuery,
  today: string,
): ScoredMemory[] {
  const tokens = new Set(normalizeTokens(query.text, 96));
  if (tokens.size === 0) return [];

  const scored: ScoredMemory[] = [];
  for (const slug of candidateSlugs(index, [...tokens])) {
    const header = index.bySlug.get(slug);
    if (!header) continue;
    const result = scoreMemory(
      header,
      tokens,
      today,
      query.profile,
      index.fields.get(slug),
    );
    if (result.relevance <= 0 || result.score < MIN_SCORE) continue;
    scored.push(result);
  }

  return scored.sort((a, b) => {
    if (b.score !== a.score) return b.score - a.score;
    if (a.header.updated !== b.header.updated) {
      return a.header.updated < b.header.updated ? 1 : -1;
    }
    return a.header.slug < b.header.slug ? -1 : 1;
  });
}

export function selectMemories(
  index: MemoryIndex,
  query: RecallQuery,
  options: { readonly today: string; readonly limit: number },
): ScoredMemory[] {
  const limit = Math.max(0, Math.floor(options.limit));
  if (limit === 0) return [];
  return rankMemories(index, query, options.today).slice(0, limit);
}

/**
 * The text a session is searched with. The user's message is not known when the
 * prefix is built, so the query is the context that is: the project path, the
 * active team and the session goal. That keeps the recall section stable for
 * the whole session, and a memory that does not match it is still one file read
 * away through the index.
 */
export function buildQueryText(input: {
  readonly cwd: string;
  readonly activeTeam?: string;
  readonly goal?: string;
}): string {
  const segments = input.cwd
    .split(/[\\/]/)
    .filter(Boolean)
    .slice(-2)
    .map((segment) => segment.replace(/[-_.]/g, " "));
  return [segments.join(" "), input.activeTeam ?? "", input.goal ?? ""]
    .filter((part) => part.trim() !== "")
    .join(" ");
}
