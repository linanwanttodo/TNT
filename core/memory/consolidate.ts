import { normalizeTokens } from "./memoryIndex.js";
import {
  MAX_MEMORY_BODY_CHARS,
  MEMORY_TYPES,
  type MemoryHeader,
  type MemoryType,
} from "./memoryTypes.js";
import { slugify } from "./write.js";

/**
 * Turning a finished session into memories, without a model in the path.
 *
 * Two signals survive a session that would matter next time: an explicit ask
 * ("remember that ...") and a stated rule ("always ...", "不要 ..."). The rules
 * below are deliberately narrow - they miss a lot of what a good note-taker
 * would catch, and that is the point: a deterministic extractor whose output
 * the user cannot predict is worse than no extractor. The wider net is the
 * optional small-model pass in `distill.ts`, which is off unless configured.
 *
 * Everything here is pure: candidates in, a write plan out, so the merge rules
 * are a table of inputs and expectations rather than filesystem setup.
 */
export interface SessionMessage {
  readonly role: "user" | "assistant";
  readonly text: string;
}

export interface MemoryCandidate {
  readonly description: string;
  readonly body: string;
  readonly type: MemoryType;
  readonly tags: readonly string[];
}

export const MAX_CANDIDATE_DESCRIPTION_CHARS = 160;
export const MIN_CANDIDATE_CHARS = 12;
export const MAX_CANDIDATE_CHARS = 400;
export const MAX_CANDIDATES_PER_SESSION = 8;
export const MAX_TAGS_PER_CANDIDATE = 3;

const EXPLICIT_EN =
  /\b(?:please\s+)?(?:remember|keep in mind|make a note(?:\s+that)?|note that|don't forget(?:\s+that)?|do not forget(?:\s+that)?)\b(?:\s+(?:that|this|to))?[\s:,-]+(.+)$/i;
const EXPLICIT_ZH =
  /(?:请)?(?:帮我)?(?:记住|记一下|记下|记着|别忘了)[：:，,\s]*(.+)$/;

const RULE_EN =
  /^(?:please\s+)?(?:always|never|must|mustn't|do not|don't|avoid|prefer)\b/i;
const RULE_ZH =
  /^(?:以后|之后|今后|总是|永远|一律|必须|务必|不要|别|禁止|尽量|请一直)/;

const PREFERENCE =
  /\b(?:prefer|prefers|favorite|favourite|i like|i want|my)\b|我(?:更)?(?:喜欢|偏好|习惯|希望)|偏好|习惯/i;

/**
 * A line of prose, split into sentences. Fenced code blocks are dropped before
 * splitting: a code sample is the most likely thing to contain "must" and the
 * least likely thing to be a rule about how the user wants work done.
 */
export function sentencesOf(text: string): string[] {
  const stripped = text.replace(/```[\s\S]*?```/g, "\n");
  const sentences: string[] = [];
  for (const rawLine of stripped.split(/\r?\n/)) {
    const line = rawLine.replace(/^\s*(?:[-*+]|\d+[.)])\s+/, "").trim();
    if (!line || /^[/$#>|]/.test(line)) continue;
    for (const match of line.matchAll(/[^.!?。！？]+[.!?。！？]*/g)) {
      const sentence = match[0].trim();
      if (sentence) sentences.push(sentence);
    }
  }
  return sentences;
}

function isQuestion(sentence: string): boolean {
  return /[?？]\s*$/.test(sentence);
}

function truncateDescription(text: string): string {
  const clean = text.replace(/\s+/g, " ").trim();
  if (clean.length <= MAX_CANDIDATE_DESCRIPTION_CHARS) return clean;
  const cut = clean.slice(0, MAX_CANDIDATE_DESCRIPTION_CHARS);
  const boundary = cut.lastIndexOf(" ");
  return boundary > 60 ? cut.slice(0, boundary) : cut;
}

const CONSTRAINT =
  /\b(?:always|never|must|mustn't|do not|don't|avoid)\b|必须|不要|禁止|一律|总是|永远|务必/;

function classifyType(text: string): MemoryType {
  if (PREFERENCE.test(text)) return "user";
  if (CONSTRAINT.test(text)) return "feedback";
  return "project";
}

function tagsOf(text: string): string[] {
  const picked: string[] = [];
  for (const token of normalizeTokens(text, 16)) {
    if (token.length < 3) continue;
    picked.push(token);
    if (picked.length >= MAX_TAGS_PER_CANDIDATE) break;
  }
  return picked;
}

/** The fact a sentence states, or undefined when the sentence is not a cue. */
function phraseOf(sentence: string): string | undefined {
  const explicitEn = EXPLICIT_EN.exec(sentence);
  if (explicitEn?.[1]) return explicitEn[1].trim();
  const explicitZh = EXPLICIT_ZH.exec(sentence);
  if (explicitZh?.[1]) return explicitZh[1].trim();
  if (RULE_EN.test(sentence) || RULE_ZH.test(sentence)) return sentence;
  return undefined;
}

function candidateOf(phrase: string): MemoryCandidate | undefined {
  const text = phrase.replace(/\s+/g, " ").trim();
  if (text.length < MIN_CANDIDATE_CHARS || text.length > MAX_CANDIDATE_CHARS) {
    return undefined;
  }
  if (text.length > MAX_MEMORY_BODY_CHARS) return undefined;
  const description = truncateDescription(text);
  if (!description) return undefined;
  return {
    description,
    body: text,
    type: classifyType(text),
    tags: tagsOf(description),
  };
}

/**
 * The memories a session states explicitly. Only the user's own words count:
 * an assistant line is the agent's guess about a rule, not the rule.
 */
export function extractRuleCandidates(
  messages: readonly SessionMessage[],
): MemoryCandidate[] {
  const seen = new Set<string>();
  const candidates: MemoryCandidate[] = [];
  for (const message of messages) {
    if (message.role !== "user") continue;
    for (const sentence of sentencesOf(message.text)) {
      if (isQuestion(sentence)) continue;
      const phrase = phraseOf(sentence);
      if (!phrase) continue;
      const candidate = candidateOf(phrase);
      if (!candidate) continue;
      const key = normalizedKey(candidate.description);
      if (seen.has(key)) continue;
      seen.add(key);
      candidates.push(candidate);
      if (candidates.length >= MAX_CANDIDATES_PER_SESSION) return candidates;
    }
  }
  return candidates;
}

function normalizedKey(text: string): string {
  return normalizeTokens(text, 96).sort().join("|");
}

function tokenSet(text: string): Set<string> {
  return new Set(normalizeTokens(text, 96));
}

/**
 * How much two descriptions say the same thing. Divided by the smaller set so
 * a memory written more fully ("vitest forks pool") still matches the shorter
 * note it elaborates, without "use pnpm" matching "use npm": one shared word
 * out of two is below the threshold and one shared word out of many more so.
 */
export const SIMILARITY_THRESHOLD = 0.8;

export function descriptionSimilarity(a: string, b: string): number {
  const left = tokenSet(a);
  const right = tokenSet(b);
  if (left.size === 0 || right.size === 0) return 0;
  let shared = 0;
  for (const token of left) if (right.has(token)) shared += 1;
  if (shared < 2) return 0;
  return shared / Math.min(left.size, right.size);
}

export type PlannedAction = "add" | "update" | "supersede";

export interface PlannedWrite {
  readonly action: PlannedAction;
  readonly slug: string;
  readonly candidate: MemoryCandidate;
  /** Slug this write replaces; only on `supersede`. */
  readonly supersedes?: string;
}

export interface ConsolidationPlan {
  readonly writes: readonly PlannedWrite[];
  readonly skipped: readonly { candidate: MemoryCandidate; slug: string }[];
}

interface Known {
  slug: string;
  description: string;
  superseded: boolean;
}

function matching(
  known: readonly Known[],
  candidate: MemoryCandidate,
  accept: (entry: Known) => boolean,
): Known | undefined {
  for (const entry of known) {
    if (!entry.superseded && accept(entry)) return entry;
  }
  return undefined;
}

function uniqueSlug(base: string, taken: ReadonlySet<string>): string {
  if (!taken.has(base)) return base;
  for (let suffix = 2; ; suffix++) {
    const candidate = `${base}-${suffix}`;
    if (!taken.has(candidate)) return candidate;
  }
}

/**
 * What to write for a set of candidates against the memories already active.
 * A duplicate is skipped, a near-duplicate supersedes the older note instead
 * of sitting beside it, and a candidate whose slug is already a file updates
 * that file in place so the store never holds two files with one name.
 */
export function planConsolidation(
  candidates: readonly MemoryCandidate[],
  existing: readonly Pick<MemoryHeader, "slug" | "description">[],
): ConsolidationPlan {
  const known: Known[] = existing.map((header) => ({
    slug: header.slug,
    description: header.description,
    superseded: false,
  }));
  const taken = new Set(known.map((entry) => entry.slug));
  const writes: PlannedWrite[] = [];
  const skipped: { candidate: MemoryCandidate; slug: string }[] = [];

  for (const candidate of candidates) {
    const exact = matching(
      known,
      candidate,
      (entry) =>
        normalizedKey(entry.description) ===
        normalizedKey(candidate.description),
    );
    if (exact) {
      skipped.push({ candidate, slug: exact.slug });
      continue;
    }

    const sameSlug = matching(
      known,
      candidate,
      (entry) => entry.slug === slugify(candidate.description),
    );
    if (sameSlug) {
      writes.push({ action: "update", slug: sameSlug.slug, candidate });
      sameSlug.description = candidate.description;
      continue;
    }

    let closest: Known | undefined;
    let best = 0;
    const candidateTokens = tokenSet(candidate.description);
    for (const entry of known) {
      if (entry.superseded) continue;
      const entryTokens = tokenSet(entry.description);
      // A candidate that only restates a subset of a richer memory must not
      // supersede it: the richer wording would be archived and lost.
      if (
        candidateTokens.size < entryTokens.size &&
        [...candidateTokens].every((token) => entryTokens.has(token))
      ) {
        continue;
      }
      const similarity = descriptionSimilarity(
        entry.description,
        candidate.description,
      );
      if (similarity >= SIMILARITY_THRESHOLD && similarity > best) {
        best = similarity;
        closest = entry;
      }
    }

    const slug = uniqueSlug(slugify(candidate.description), taken);
    taken.add(slug);
    if (closest) {
      closest.superseded = true;
      known.push({
        slug,
        description: candidate.description,
        superseded: false,
      });
      writes.push({
        action: "supersede",
        slug,
        candidate,
        supersedes: closest.slug,
      });
    } else {
      known.push({
        slug,
        description: candidate.description,
        superseded: false,
      });
      writes.push({ action: "add", slug, candidate });
    }
  }

  return { writes, skipped };
}

// ---------------------------------------------------------------------------
// Optional small-model distillation
// ---------------------------------------------------------------------------

export const MAX_DISTILL_TRANSCRIPT_CHARS = 6000;
export const MAX_DISTILL_MESSAGE_CHARS = 700;
export const MAX_DISTILL_EXISTING = 60;
export const MAX_DISTILLED_MEMORIES = 8;

/**
 * A bounded transcript for the small-model pass. Only the words that carry a
 * decision travel: the user's messages and the assistant's prose answers, the
 * newest first, truncated per message and in total. Tool output is left out -
 * it is the bulk of a session and the least of what a memory is made from.
 */
export function transcriptDigest(
  messages: readonly SessionMessage[],
  options: {
    readonly maxChars?: number;
    readonly maxMessageChars?: number;
  } = {},
): string {
  const maxChars = options.maxChars ?? MAX_DISTILL_TRANSCRIPT_CHARS;
  const maxMessageChars = options.maxMessageChars ?? MAX_DISTILL_MESSAGE_CHARS;
  const lines: string[] = [];
  let chars = 0;
  for (let index = messages.length - 1; index >= 0; index--) {
    const message = messages[index];
    const text = message.text.replace(/\s+/g, " ").trim();
    if (!text) continue;
    const clipped =
      text.length > maxMessageChars
        ? `${text.slice(0, maxMessageChars)}...`
        : text;
    const line = `${message.role === "user" ? "User" : "Assistant"}: ${clipped}`;
    if (chars + line.length + 1 > maxChars) break;
    lines.push(line);
    chars += line.length + 1;
  }
  return lines.reverse().join("\n");
}

export function buildDistillPrompt(input: {
  readonly transcript: string;
  readonly existing: readonly Pick<MemoryHeader, "slug" | "description">[];
}): { system: string; user: string } {
  const existing = input.existing
    .slice(0, MAX_DISTILL_EXISTING)
    .map((header) => `- ${header.slug}: ${header.description}`);
  const system = [
    "You extract durable memories from a coding session.",
    "Reply with a JSON array ONLY, no prose and no code fence. Each item is",
    '{"description": string, "body": string, "type": "user" | "feedback" | "project" | "reference", "tags": string[]}.',
    "Keep only facts that will matter in a future session: a preference the user stated, a constraint on how work must be done, a conclusion from a failed attempt, a project convention the code does not make obvious.",
    "Never record what the code or git history already shows, routine steps, or secrets, tokens, passwords or credentials.",
    "Write each description for retrieval: one line, at most 160 characters. If nothing qualifies, reply [].",
  ].join(" ");
  const user = [
    "Existing memories (do not repeat one of these unless the session changed it):",
    ...(existing.length > 0 ? existing : ["- (none)"]),
    "",
    "Session transcript (oldest first):",
    input.transcript,
  ].join("\n");
  return { system, user };
}

function isMemoryTypeValue(value: unknown): value is MemoryType {
  return (
    typeof value === "string" &&
    (MEMORY_TYPES as readonly string[]).includes(value)
  );
}

/**
 * Read the model's answer. Anything unexpected - prose around the JSON, an
 * item without a description, a type outside the closed list - is dropped
 * instead of guessed at; a malformed reply yields no memories, which is the
 * same outcome as a session with nothing worth keeping.
 */
export function parseDistilledMemories(text: string): MemoryCandidate[] {
  const start = text.indexOf("[");
  const end = text.lastIndexOf("]");
  if (start < 0 || end <= start) return [];
  let parsed: unknown;
  try {
    parsed = JSON.parse(text.slice(start, end + 1));
  } catch {
    return [];
  }
  if (!Array.isArray(parsed)) return [];
  const candidates: MemoryCandidate[] = [];
  for (const item of parsed) {
    if (!item || typeof item !== "object") continue;
    const record = item as Record<string, unknown>;
    if (typeof record.description !== "string") continue;
    const description = truncateDescription(record.description);
    if (description.length < MIN_CANDIDATE_CHARS) continue;
    const body =
      typeof record.body === "string" && record.body.trim()
        ? record.body.trim()
        : description;
    if (body.length > MAX_MEMORY_BODY_CHARS) continue;
    const tags = Array.isArray(record.tags)
      ? record.tags
          .filter((tag): tag is string => typeof tag === "string")
          .slice(0, MAX_TAGS_PER_CANDIDATE)
      : [];
    candidates.push({
      description,
      body,
      type: isMemoryTypeValue(record.type) ? record.type : "project",
      tags: tags.length > 0 ? tags : tagsOf(description),
    });
    if (candidates.length >= MAX_DISTILLED_MEMORIES) break;
  }
  return candidates;
}
