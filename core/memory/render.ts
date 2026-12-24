import { formatMemoryAge, isSnapshot } from "./retention.js";
import type { MemoryHeader, MemoryEntry } from "./memoryTypes.js";

/**
 * The two blocks a session pays for. The index is one line per memory - cheap
 * enough to carry every memory the session might want - and each recalled
 * memory is its own block. Both are bounded: a memory system that grows without
 * a ceiling is the problem this replaced, where old notes pushed new ones past
 * the instruction limit.
 *
 * One block per memory rather than one block for all of them, because the
 * prefix is written once per session and later changes are restated
 * in-history: a stable block is restated zero times.
 */
export const MAX_INDEX_CHARS = 1500;
export const MAX_RECALL_CHARS = 6000;
/** One body is capped, so four matching memories cannot crowd out the fifth. */
export const MAX_RECALL_BODY_CHARS = 1500;
export const MAX_RECALLED = 5;
export const MAX_INDEX_DESCRIPTION_CHARS = 110;

export interface RecallTextEntry {
  readonly header: MemoryHeader;
  readonly body: string;
  readonly ageDays: number;
}

export function recallTextEntry(
  entry: MemoryEntry,
  ageDays: number,
): RecallTextEntry {
  return { header: entry, body: entry.body, ageDays };
}

function truncate(text: string, limit: number): string {
  if (text.length <= limit) return text;
  const head = text.slice(0, limit);
  // Never end on half a surrogate pair: the note that follows must be text.
  return /[\uD800-\uDBFF]$/.test(head) ? head.slice(0, -1) : head;
}

export function renderMemoryIndex(
  headers: readonly MemoryHeader[],
  today: string,
): string {
  if (headers.length === 0) return "";
  const head =
    '<context name="memory-index">\n' +
    "Memories saved across sessions. Each line says what the memory is for; read\n" +
    "the file when you need the exact rule, and check it against the current code\n" +
    "before asserting anything it does not state.\n" +
    "slug | type | updated | description";

  const lines: string[] = [];
  let chars = head.length;
  let shown = 0;
  for (const header of headers) {
    const description = truncate(
      header.description.replace(/\s+/g, " "),
      MAX_INDEX_DESCRIPTION_CHARS,
    );
    const line = `${header.slug} | ${header.type} | ${formatMemoryAge(
      header.updated,
      today,
    )} | ${description}`;
    // Room is held back for the trailing count so a full index still says how
    // many memories it did not show.
    if (chars + line.length + 1 > MAX_INDEX_CHARS - 80) break;
    lines.push(line);
    chars += line.length + 1;
    shown += 1;
  }

  const omitted = headers.length - shown;
  if (omitted > 0) {
    lines.push(
      `[${omitted} more memories are not listed here; /memory list shows them all]`,
    );
  }

  return `${head}\n${lines.join("\n")}\n</context>`;
}

export function renderMemoryRecallEntry(
  entry: RecallTextEntry,
  today: string,
): string {
  const { header } = entry;
  const parts = [
    `<context name="memory-recall" source="${header.slug}">`,
    `## ${header.slug} (updated ${formatMemoryAge(header.updated, today)})`,
    header.description,
  ];
  if (header.tags.length > 0) parts.push(`tags: ${header.tags.join(", ")}`);
  if (isSnapshot(header.updated, today)) {
    parts.push(
      "This is a snapshot from when the memory was written; check it against the current code before relying on it.",
    );
  }

  const dropped = Math.max(0, entry.body.length - MAX_RECALL_BODY_CHARS);
  parts.push(truncate(entry.body, MAX_RECALL_BODY_CHARS));
  if (dropped > 0) {
    parts.push(
      `[Body truncated: ${dropped.toLocaleString()} characters are not shown. Read ${header.filePath} for the rest.]`,
    );
  }
  parts.push(`file: ${header.filePath}`);
  parts.push("</context>");
  return parts.filter((part) => part !== "").join("\n");
}
