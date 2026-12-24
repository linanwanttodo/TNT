import * as fs from "fs";
import * as path from "path";

import type { MemoryLocation } from "./locations.js";
import { planRetention, todayIso, type ArchivedMemory } from "./retention.js";
import {
  parseMemory,
  type MemoryEntry,
  type MemoryHeader,
} from "./memoryTypes.js";

/**
 * Reading the store. Only the head of each file is read to build the index:
 * frontmatter sits at the top, and a scan that read 200 bodies for a session
 * that recalls five of them would pay for the ones it never shows.
 *
 * Every failure degrades to "this file is not in the index" rather than to an
 * exception. A memory directory is user-owned state: a half-written file, a
 * directory where a file should be, a file with no frontmatter at all must not
 * take the system message down with them.
 */
export const MAX_SCAN_BYTES = 8192;
export const MAX_SCAN_FILES = 400;

export interface ScanResult {
  /** Active memories, most specific scope first. */
  readonly headers: readonly MemoryHeader[];
  /** Memories retention retired: expired, superseded or over the ceiling. */
  readonly archived: readonly ArchivedMemory[];
  /** Files that could not be read at all, by path. */
  readonly unreadable: readonly string[];
}

const MD_SUFFIX = /\.md$/i;

/**
 * Parsed headers, keyed by path and invalidated by the stat that produced
 * them. The system message is rebuilt every round, so a scan that re-read and
 * re-parsed every file would put a directory walk on the per-round path for
 * headers that did not change. The body is never cached: the few memories that
 * are injected are read fresh.
 */
interface CachedHeader {
  readonly mtimeMs: number;
  readonly bytes: number;
  readonly header: MemoryHeader;
}

const headerCache = new Map<string, CachedHeader>();
const MAX_CACHED_HEADERS = 2000;

export function clearMemoryScanCache(): void {
  headerCache.clear();
}

function readHead(filePath: string, bytes: number): string | undefined {
  let fd: number | undefined;
  try {
    fd = fs.openSync(filePath, "r");
    const buffer = Buffer.alloc(bytes);
    const read = fs.readSync(fd, buffer, 0, bytes, 0);
    return buffer.subarray(0, read).toString("utf-8");
  } catch {
    return undefined;
  } finally {
    if (fd !== undefined) {
      try {
        fs.closeSync(fd);
      } catch {
        // A close failure cannot change what was already read.
      }
    }
  }
}

function memoryFilesIn(
  dir: string,
): { filePath: string; mtimeMs: number; bytes: number }[] {
  let names: string[];
  try {
    names = fs.readdirSync(dir);
  } catch {
    return [];
  }
  const files: { filePath: string; mtimeMs: number; bytes: number }[] = [];
  for (const name of names) {
    if (!MD_SUFFIX.test(name)) continue;
    const filePath = path.join(dir, name);
    try {
      const stat = fs.statSync(filePath);
      if (!stat.isFile()) continue;
      files.push({ filePath, mtimeMs: stat.mtimeMs, bytes: stat.size });
    } catch {
      continue;
    }
  }
  return files;
}

/**
 * Headers for every readable memory, most specific scope first and newest
 * first inside a scope, then trimmed to the active set: expired, superseded and
 * over-capacity memories never reach the index.
 */
export function scanMemoryDirs(
  locations: readonly MemoryLocation[],
  options: {
    readonly today?: string;
    readonly maxActive?: number;
    readonly maxFiles?: number;
  } = {},
): ScanResult {
  const today = options.today ?? todayIso();
  const maxFiles = options.maxFiles ?? MAX_SCAN_FILES;

  const headers: MemoryHeader[] = [];
  const unreadable: string[] = [];
  const seen = new Set<string>();
  let files = 0;

  for (const location of locations) {
    const candidates = memoryFilesIn(location.dir).sort((a, b) => {
      if (b.mtimeMs !== a.mtimeMs) return b.mtimeMs - a.mtimeMs;
      return a.filePath < b.filePath ? -1 : 1;
    });
    for (const candidate of candidates) {
      if (files >= maxFiles) break;
      files += 1;
      const slug = path.basename(candidate.filePath).replace(MD_SUFFIX, "");
      // A more specific scope already answered for this name.
      if (seen.has(slug)) continue;
      const cached = headerCache.get(candidate.filePath);
      const entry =
        cached &&
        cached.mtimeMs === candidate.mtimeMs &&
        cached.bytes === candidate.bytes &&
        cached.header.scope === location.scope
          ? cached.header
          : readHeader(candidate, location);
      if (entry === undefined) {
        unreadable.push(candidate.filePath);
        continue;
      }
      seen.add(slug);
      headers.push(entry);
    }
  }

  const plan = planRetention(headers, {
    today,
    ...(options.maxActive === undefined
      ? {}
      : { maxActive: options.maxActive }),
  });
  return { headers: plan.active, archived: plan.archived, unreadable };
}

function readHeader(
  candidate: { filePath: string; mtimeMs: number; bytes: number },
  location: MemoryLocation,
): MemoryHeader | undefined {
  const head = readHead(candidate.filePath, MAX_SCAN_BYTES);
  if (head === undefined) return undefined;
  const parsed = parseMemory(head, {
    filePath: candidate.filePath,
    scope: location.scope,
    ...(location.team ? { team: location.team } : {}),
    mtimeMs: candidate.mtimeMs,
    bytes: candidate.bytes,
  });
  const header: MemoryHeader = {
    slug: parsed.slug,
    filePath: parsed.filePath,
    scope: parsed.scope,
    ...(parsed.team ? { team: parsed.team } : {}),
    type: parsed.type,
    description: parsed.description,
    tags: parsed.tags,
    updated: parsed.updated,
    ...(parsed.created ? { created: parsed.created } : {}),
    ...(parsed.expires ? { expires: parsed.expires } : {}),
    supersedes: parsed.supersedes,
    ...(parsed.source ? { source: parsed.source } : {}),
    mtimeMs: parsed.mtimeMs,
    bytes: parsed.bytes,
  };
  if (headerCache.size >= MAX_CACHED_HEADERS) headerCache.clear();
  headerCache.set(candidate.filePath, {
    mtimeMs: candidate.mtimeMs,
    bytes: candidate.bytes,
    header,
  });
  return header;
}

/**
 * Move a retired memory to `archive/` beside it. Nothing is deleted: an expiry
 * that was wrong, or a supersedes line written in the wrong file, is one move
 * away from being undone. A name already in the archive keeps its first copy and
 * takes a numeric suffix, so archiving twice loses neither.
 */
export function archiveMemoryFile(header: MemoryHeader): string | undefined {
  const source = header.filePath;
  const targetDir = path.join(path.dirname(source), "archive");
  const name = path.basename(source);
  const stem = name.replace(MD_SUFFIX, "");
  try {
    fs.mkdirSync(targetDir, { recursive: true });
    let target = path.join(targetDir, name);
    for (let suffix = 2; fs.existsSync(target); suffix++) {
      target = path.join(targetDir, `${stem}-${suffix}.md`);
    }
    fs.renameSync(source, target);
    headerCache.delete(source);
    return target;
  } catch {
    return undefined;
  }
}

/** The body of one memory, for the few entries a session actually injects. */
export function readMemoryEntry(header: MemoryHeader): MemoryEntry | undefined {
  const content = readHead(header.filePath, Math.max(header.bytes, 1024));
  if (content === undefined) return undefined;
  return parseMemory(content, {
    filePath: header.filePath,
    scope: header.scope,
    ...(header.team ? { team: header.team } : {}),
    mtimeMs: header.mtimeMs,
    bytes: header.bytes,
  });
}
