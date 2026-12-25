import * as path from "path";

import type { MemoryLocation } from "./locations.js";
import {
  isoDateOf,
  MAX_MEMORY_BODY_CHARS,
  MEMORY_TYPES,
  slugOf,
  type MemoryScope,
  type MemoryType,
} from "./memoryTypes.js";

/**
 * Writing a memory. The frontmatter is generated here rather than by the model
 * so that a note written through `/memory add` is indistinguishable from one the
 * model wrote: same fields, same dates, same place in the index.
 */
export const MAX_SLUG_TOKENS = 6;

export function slugify(text: string): string {
  const words = text
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .split("-")
    .filter(Boolean)
    .slice(0, MAX_SLUG_TOKENS);
  return words.join("-") || "memory";
}

export function isMemoryType(value: string): value is MemoryType {
  return (MEMORY_TYPES as readonly string[]).includes(value);
}

export interface NewMemory {
  readonly description: string;
  readonly body: string;
  readonly type: MemoryType;
  readonly tags?: readonly string[];
  /** Slugs this memory replaces. */
  readonly supersedes?: readonly string[];
  /** Where the memory came from, e.g. `session:<id>`. */
  readonly source?: string;
  /** ISO date the memory was first written; defaults to `now`. */
  readonly created?: string;
  readonly now?: Date;
}

function yamlScalar(value: string): string {
  // A colon followed by a space, a leading indicator or a trailing space would
  // change what YAML parses; quoting the value keeps the file readable and the
  // parse identical to what was written.
  const needsQuotes =
    value === "" ||
    /^[\s>|*&!%@`'"#\-?:,\][{}]/.test(value) ||
    /: |\s$|#/.test(value) ||
    // YAML resolves these to non-strings (booleans, null, numbers, dates).
    /^(?:true|false|yes|no|on|off|null|~|-?\d+(?:\.\d+)?(?:e[+-]?\d+)?|\.inf|\.nan|\d{4}-\d{2}-\d{2}.*)$/i.test(
      value,
    );
  return needsQuotes
    ? `"${value.replace(/\\/g, "\\\\").replace(/"/g, '\\"')}"`
    : value;
}

export interface FormattedMemory {
  /** The file to write, or undefined when a problem stops the write. */
  readonly content?: string;
  readonly problems: readonly string[];
}

/**
 * Render one memory file. A body over the limit is refused rather than
 * truncated: a cut-off rule reads as a complete one, and the limit exists so a
 * second fact goes into its own file where recall can find it separately.
 */
export function formatMemoryFile(memory: NewMemory): FormattedMemory {
  const problems: string[] = [];
  const description = memory.description.replace(/\s+/g, " ").trim();
  if (!description) problems.push("a memory needs a description");
  if (memory.body.trim().length === 0) problems.push("a memory needs a body");
  if (memory.body.length > MAX_MEMORY_BODY_CHARS) {
    problems.push(
      `the body is ${memory.body.length} characters, over the ${MAX_MEMORY_BODY_CHARS} limit; split it into one memory per fact`,
    );
  }
  if (problems.length > 0) return { problems };

  const date = isoDateOf(memory.now ?? new Date());
  const tags = (memory.tags ?? []).map((tag) => slugify(tag)).filter(Boolean);
  const supersedes = (memory.supersedes ?? [])
    .map((slug) => slugOf(slug))
    .filter(Boolean);
  const source = memory.source?.replace(/\s+/g, " ").trim();
  const content = [
    "---",
    `description: ${yamlScalar(description)}`,
    `type: ${memory.type}`,
    `created: ${memory.created ?? date}`,
    `updated: ${date}`,
    ...(tags.length > 0 ? [`tags: [${tags.join(", ")}]`] : []),
    ...(supersedes.length > 0
      ? [`supersedes: [${supersedes.join(", ")}]`]
      : []),
    ...(source ? [`source: ${yamlScalar(source)}`] : []),
    "---",
    memory.body.trim(),
    "",
  ].join("\n");
  return { content, problems };
}

export function findLocation(
  locations: readonly MemoryLocation[],
  scope: MemoryScope,
  team?: string,
): MemoryLocation | undefined {
  return locations.find(
    (location) =>
      location.scope === scope && (scope !== "team" || location.team === team),
  );
}

export function memoryFilePath(location: MemoryLocation, slug: string): string {
  return path.join(location.dir, `${slug}.md`);
}

/**
 * A write must land inside the store it names. The team directory is outside
 * the workspace and is reached through a team name, so the name is checked for
 * traversal before it is joined, and the joined path is checked again: one of
 * the two catches what the other misses.
 */
export function isWithinMemoryDir(dir: string, candidate: string): boolean {
  const relative = path.relative(path.resolve(dir), path.resolve(candidate));
  return (
    relative !== "" && !relative.startsWith("..") && !path.isAbsolute(relative)
  );
}

export function isSafeTeamName(team: string): boolean {
  return /^[A-Za-z0-9][A-Za-z0-9._-]*$/.test(team) && !team.includes("..");
}
