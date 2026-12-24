import type { MemoryHeader } from "./memoryTypes.js";

/**
 * Retrieval is lexical because the corpus is small: at 200 memories an inverted
 * index answers in microseconds, needs no model call and can be unit tested.
 *
 * Tokens are stemmed by suffix so that `backup`/`backups`, `cache`/`caching`
 * and `test`/`testing` meet, while unrelated words stay apart: the pass only
 * strips a suffix, so `password` never becomes `pass`. The same function is
 * applied to the index and to the query, so a mismatch is impossible by
 * construction.
 */
const STOPWORDS = new Set([
  "a",
  "an",
  "and",
  "any",
  "are",
  "as",
  "at",
  "be",
  "but",
  "by",
  "can",
  "do",
  "does",
  "for",
  "from",
  "has",
  "how",
  "if",
  "in",
  "into",
  "is",
  "it",
  "its",
  "me",
  "my",
  "no",
  "not",
  "of",
  "on",
  "or",
  "our",
  "should",
  "so",
  "than",
  "that",
  "the",
  "their",
  "then",
  "there",
  "these",
  "they",
  "this",
  "to",
  "was",
  "we",
  "were",
  "what",
  "when",
  "where",
  "which",
  "who",
  "why",
  "will",
  "with",
  "you",
  "your",
]);

// Longest first: `ments` must be tried before `s`, or `commitments` loses one
// letter at a time and only meets `commitment` by accident.
const SUFFIXES = [
  "ments",
  "ment",
  "ings",
  "ing",
  "ers",
  "er",
  "ied",
  "ies",
  "ed",
  "es",
  "s",
  "e",
];

const MIN_STEM = 3;
const MAX_DOCUMENT_TOKENS = 64;

/**
 * The words in a text, without case or punctuation. A camel-case or
 * alphanumeric boundary is a word boundary (so `vitest4Forks` and `1Password`
 * both split), and a digit run stays a token so `node20` is findable.
 */
export function tokenWords(text: string): string[] {
  return text
    .replace(/([a-z0-9])([A-Z])/g, "$1 $2")
    .replace(/([A-Z]+)([A-Z][a-z])/g, "$1 $2")
    .toLowerCase()
    .split(/[^a-z0-9]+/)
    .filter((word) => word.length > 0);
}

/** One suffix pass, so `password` stays `password` and `tests` becomes `test`. */
export function stemToken(word: string): string {
  if (word.length <= MIN_STEM) return word;
  // `retries`/`retried` go back to `retry` rather than to a stem no other form
  // shares, so the plural, the past tense and the noun meet.
  if (word.endsWith("ies") || word.endsWith("ied")) {
    const stem = word.slice(0, -3);
    if (stem.length >= MIN_STEM - 1) return `${stem}y`;
  }
  for (const suffix of SUFFIXES) {
    if (!word.endsWith(suffix)) continue;
    const stem = word.slice(0, -suffix.length);
    if (stem.length < MIN_STEM) continue;
    return stem;
  }
  return word;
}

export function normalizeTokens(
  text: string,
  limit = MAX_DOCUMENT_TOKENS,
): string[] {
  const tokens: string[] = [];
  const seen = new Set<string>();
  for (const word of tokenWords(text)) {
    if (STOPWORDS.has(word)) continue;
    if (/^\d$/.test(word)) continue;
    const stem = stemToken(word);
    if (seen.has(stem)) continue;
    seen.add(stem);
    tokens.push(stem);
    if (tokens.length >= limit) break;
  }
  return tokens;
}

export const MAX_ACTIVE_MEMORIES = 200;

export interface MemoryIndex {
  /** Active memories only, newest first. */
  readonly headers: readonly MemoryHeader[];
  /** Stem -> slugs that carry it in their name, description or tags. */
  readonly postings: ReadonlyMap<string, readonly string[]>;
  readonly bySlug: ReadonlyMap<string, MemoryHeader>;
  /** Tokens per field, so ranking never re-tokenises the same header. */
  readonly fields: ReadonlyMap<string, MemoryFieldTokens>;
}

export interface MemoryFieldTokens {
  readonly name: readonly string[];
  readonly description: readonly string[];
  readonly tags: readonly string[];
}

/**
 * Tokenised once per memory at index time. Ranking is on the per-round path,
 * and tokenising three fields per candidate per round was the difference
 * between microseconds and milliseconds.
 */
export function fieldTokens(header: MemoryHeader): MemoryFieldTokens {
  return {
    name: normalizeTokens(header.slug.replace(/[-_]/g, " ")),
    description: normalizeTokens(header.description),
    tags: normalizeTokens(header.tags.join(" ")),
  };
}

/**
 * Only the frontmatter fields enter the index. A body is prose: indexing it
 * would make every long memory match everything, and the description exists
 * precisely so a writer says what the memory is about.
 */
export function indexableText(header: MemoryHeader): string {
  return `${header.slug} ${header.description} ${header.tags.join(" ")}`;
}

export function buildMemoryIndex(
  headers: readonly MemoryHeader[],
): MemoryIndex {
  const postings = new Map<string, string[]>();
  const bySlug = new Map<string, MemoryHeader>();
  const fields = new Map<string, MemoryFieldTokens>();

  const sorted = [...headers].sort(compareNewestFirst);
  for (const header of sorted) {
    bySlug.set(header.slug, header);
    fields.set(header.slug, fieldTokens(header));
    for (const token of normalizeTokens(indexableText(header))) {
      const slugs = postings.get(token);
      if (slugs) {
        if (!slugs.includes(header.slug)) slugs.push(header.slug);
      } else {
        postings.set(token, [header.slug]);
      }
    }
  }

  return { headers: sorted, postings, bySlug, fields };
}

/**
 * The same index for the same headers. The system message is rebuilt every
 * round and building the postings for 200 memories costs milliseconds; the
 * headers the scan produced are cached objects, so their identity is a cheap
 * and sufficient key.
 */
let cachedIndex: { key: string; index: MemoryIndex } | undefined;

function indexKey(headers: readonly MemoryHeader[]): string {
  return headers
    .map(
      (header) =>
        `${header.filePath}:${header.mtimeMs}:${header.bytes}:${header.type}:${header.description.length}`,
    )
    .join("|");
}

export function buildMemoryIndexCached(
  headers: readonly MemoryHeader[],
): MemoryIndex {
  const key = indexKey(headers);
  if (cachedIndex && cachedIndex.key === key) return cachedIndex.index;
  const index = buildMemoryIndex(headers);
  cachedIndex = { key, index };
  return index;
}

export function clearMemoryIndexCache(): void {
  cachedIndex = undefined;
}

/** Newest first, then by slug, so two equal dates never reorder between runs. */
export function compareNewestFirst(a: MemoryHeader, b: MemoryHeader): number {
  if (a.updated !== b.updated) return a.updated < b.updated ? 1 : -1;
  if (a.slug !== b.slug) return a.slug < b.slug ? -1 : 1;
  return 0;
}

/** Candidates for a query: the union of the postings of its tokens. */
export function candidateSlugs(
  index: MemoryIndex,
  tokens: readonly string[],
): string[] {
  const seen = new Set<string>();
  const slugs: string[] = [];
  for (const token of tokens) {
    for (const slug of index.postings.get(token) ?? []) {
      if (seen.has(slug)) continue;
      seen.add(slug);
      slugs.push(slug);
    }
  }
  return slugs;
}
