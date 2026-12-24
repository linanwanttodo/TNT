import { parseMarkdownRule } from "@tnt/config-yaml";

/**
 * One memory is one markdown file with YAML frontmatter. The frontmatter is the
 * only thing the recall path reads: a description written for retrieval, a
 * closed type, the dates that decide the age and the expiry, and the tags that
 * make a hit weigh more than a body match. The body is a rule or a fact, and is
 * read only for the few memories that are actually injected.
 *
 * The type list is closed because an open one drifts: every writer invents a
 * name and no reader can filter on it. `legacy` exists for a file that predates
 * the frontmatter - it is kept, ranked by its first line, and never dropped.
 */
export const MEMORY_TYPES = [
  "user",
  "feedback",
  "project",
  "reference",
] as const;

export type MemoryType = (typeof MEMORY_TYPES)[number];

export type MemoryHeaderType = MemoryType | "legacy";

/** Where a memory came from, which decides who may read it. */
export type MemoryScope = "global" | "project" | "team";

/** A memory body is bounded at write time rather than truncated into nonsense. */
export const MAX_MEMORY_BODY_CHARS = 4000;

export interface MemoryHeader {
  /** File name without `.md`; also the id a recall line names. */
  readonly slug: string;
  readonly filePath: string;
  readonly scope: MemoryScope;
  /** The team a team-scoped memory belongs to. */
  readonly team?: string;
  readonly type: MemoryHeaderType;
  readonly description: string;
  readonly tags: readonly string[];
  /** ISO date (YYYY-MM-DD) the memory last changed. */
  readonly updated: string;
  readonly created?: string;
  /** ISO date after which the memory is stale and no longer injected. */
  readonly expires?: string;
  /** Slugs this memory replaces; those are archived instead of recalled. */
  readonly supersedes: readonly string[];
  /** Where the memory came from, e.g. `session:<id>` for one learned in a session. */
  readonly source?: string;
  readonly mtimeMs: number;
  readonly bytes: number;
}

export interface MemoryEntry extends MemoryHeader {
  readonly body: string;
}

export interface MemoryFileInput {
  readonly filePath: string;
  readonly scope: MemoryScope;
  readonly team?: string;
  readonly mtimeMs: number;
  readonly bytes: number;
}

const ISO_DATE = /^(\d{4})-(\d{2})-(\d{2})/;

/**
 * Dates are compared as calendar days, never as instants: a memory written
 * yesterday is "yesterday" for the whole of today on every machine, and a
 * date-only string cannot drift with the hour a session starts.
 */
export function toIsoDate(value: unknown): string | undefined {
  if (value instanceof Date && !Number.isNaN(value.getTime())) {
    return value.toISOString().slice(0, 10);
  }
  if (typeof value !== "string") return undefined;
  const match = ISO_DATE.exec(value.trim());
  if (!match) return undefined;
  const [, year, month, day] = match;
  const monthNumber = Number(month);
  const dayNumber = Number(day);
  if (monthNumber < 1 || monthNumber > 12 || dayNumber < 1 || dayNumber > 31) {
    return undefined;
  }
  return `${year}-${month}-${day}`;
}

export function isoDateOf(instant: number | Date): string {
  const date = typeof instant === "number" ? new Date(instant) : instant;
  return date.toISOString().slice(0, 10);
}

/** Whole days from `from` to `to`, both ISO dates; a future date counts as 0. */
export function daysBetween(from: string, to: string): number {
  const start = Date.parse(`${from}T00:00:00Z`);
  const end = Date.parse(`${to}T00:00:00Z`);
  if (Number.isNaN(start) || Number.isNaN(end)) return 0;
  const days = Math.floor((end - start) / 86_400_000);
  return days > 0 ? days : 0;
}

function stringList(value: unknown): string[] {
  if (typeof value === "string") {
    return value
      .split(",")
      .map((part) => part.trim())
      .filter(Boolean);
  }
  if (!Array.isArray(value)) return [];
  return value
    .filter(
      (part): part is string | number =>
        typeof part === "string" || typeof part === "number",
    )
    .map((part) => String(part).trim())
    .filter(Boolean);
}

function isMemoryType(value: unknown): value is MemoryType {
  return (
    typeof value === "string" &&
    (MEMORY_TYPES as readonly string[]).includes(value)
  );
}

function firstLine(text: string): string {
  const line = text
    .split("\n")
    .map((entry) => entry.trim())
    .find((entry) => entry !== "" && !entry.startsWith("#"));
  return (line ?? "").slice(0, 200);
}

export function slugOf(filePath: string): string {
  const name = filePath.split(/[\\/]/).pop() ?? filePath;
  return name.replace(/\.md$/i, "");
}

/**
 * A file with no frontmatter - or frontmatter that fails to parse - is still a
 * memory the user wrote. It degrades to `legacy` with its first line as the
 * description and its mtime as the age, so an existing directory keeps working
 * and nothing silently disappears from the index.
 */
export function parseMemory(
  content: string,
  input: MemoryFileInput,
): MemoryEntry {
  const { frontmatter: raw, markdown } = parseMarkdownRule(content);
  const frontmatter = raw as Record<string, unknown>;
  const slug = slugOf(input.filePath);
  const body = markdown.trim();
  const fallbackUpdated = isoDateOf(input.mtimeMs);

  return {
    slug,
    filePath: input.filePath,
    scope: input.scope,
    team: input.team,
    type: isMemoryType(frontmatter.type) ? frontmatter.type : "legacy",
    description:
      typeof frontmatter.description === "string" &&
      frontmatter.description.trim()
        ? frontmatter.description.trim()
        : firstLine(body),
    tags: stringList(frontmatter.tags),
    updated: toIsoDate(frontmatter.updated) ?? fallbackUpdated,
    created: toIsoDate(frontmatter.created),
    expires: toIsoDate(frontmatter.expires),
    supersedes: stringList(frontmatter.supersedes).map((value) =>
      slugOf(value),
    ),
    ...(typeof frontmatter.source === "string" && frontmatter.source.trim()
      ? { source: frontmatter.source.trim() }
      : {}),
    mtimeMs: input.mtimeMs,
    bytes: input.bytes,
    body,
  };
}
