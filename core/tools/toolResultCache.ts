import { randomBytes } from "crypto";
import fs from "fs";
import path from "path";

import { getSessionRoot } from "../session/paths.js";
import { activeSessionId } from "../session/index.js";
import { parseEnvNumber } from "../util/truncateOutput.js";
import { logger } from "../util/log.js";

/**
 * A session's oversized tool results live as files under the session's
 * `tool-results` directory. This module keeps the index that turns those
 * files into cached entries: it names each result, tracks when the model last
 * referenced it, evicts entries past the configured caps or after a few idle
 * iterations, and remembers what was evicted so a later Read can say how to
 * recover the output instead of answering "file does not exist".
 *
 * The index sits beside `tool-results` rather than inside it: that directory
 * is also inspected by legacy cleanup and tests, which count only result
 * files there.
 */

export const TOOL_RESULT_FILE_PREFIX = "result-";
export const TOOL_RESULT_FILE_SUFFIX = ".txt";
export const TOOL_RESULT_INDEX_FILE = "tool-result-cache.json";
export const TOOL_RESULT_URI_SCHEME = "tnt-result://";

export const DEFAULT_TOOL_RESULT_CACHE_MAX_ENTRIES = 50;
export const DEFAULT_TOOL_RESULT_CACHE_MAX_BYTES = 16 * 1024 * 1024;
export const DEFAULT_TOOL_RESULT_CACHE_IDLE_ITERATIONS = 5;

/** How many evicted records stay around to explain a later miss. */
const MAX_EVICTED_RECORDS = 100;

const RESULT_ID = /^[A-Za-z0-9._-]{1,128}$/;
const RESULT_FILE = new RegExp(
  `^${TOOL_RESULT_FILE_PREFIX}([A-Za-z0-9._-]+)${TOOL_RESULT_FILE_SUFFIX.replace(".", "\\.")}$`,
);

export interface ToolResultCacheLimits {
  maxEntries: number;
  maxBytes: number;
  idleIterations: number;
}

export function toolResultCacheLimits(): ToolResultCacheLimits {
  return {
    maxEntries: parseEnvNumber(
      process.env.TNT_TOOL_RESULT_CACHE_MAX_ENTRIES,
      DEFAULT_TOOL_RESULT_CACHE_MAX_ENTRIES,
    ),
    maxBytes: parseEnvNumber(
      process.env.TNT_TOOL_RESULT_CACHE_MAX_BYTES,
      DEFAULT_TOOL_RESULT_CACHE_MAX_BYTES,
    ),
    idleIterations: parseEnvNumber(
      process.env.TNT_TOOL_RESULT_CACHE_IDLE_ITERATIONS,
      DEFAULT_TOOL_RESULT_CACHE_IDLE_ITERATIONS,
    ),
  };
}

export interface CachedToolResultEntry {
  id: string;
  toolName: string;
  callId?: string;
  fileName: string;
  /** Absolute path of the result file, inside or outside the cache dir. */
  path: string;
  bytes: number;
  createdAt: string;
  lastReferencedIteration: number;
  referenceCount: number;
}

export type ToolResultEvictionReason =
  "idle" | "entries" | "bytes" | "missing" | "replaced";

export interface EvictedToolResultEntry {
  id: string;
  toolName: string;
  fileName: string;
  path?: string;
  bytes: number;
  evictedAt: string;
  reason: ToolResultEvictionReason;
}

interface ToolResultCacheIndex {
  version: 1;
  iteration: number;
  /** Least recently referenced first, so eviction reads from the front. */
  entries: CachedToolResultEntry[];
  evicted: EvictedToolResultEntry[];
}

export type ToolResultLookup =
  | { status: "found"; entry: CachedToolResultEntry; filePath: string }
  | { status: "evicted"; evicted: EvictedToolResultEntry }
  | { status: "missing" };

function emptyIndex(): ToolResultCacheIndex {
  return { version: 1, iteration: 0, entries: [], evicted: [] };
}

function isValidResultId(id: string): boolean {
  return RESULT_ID.test(id) && id !== "." && id !== "..";
}

/** The cache id in a `tnt-result://<id>` reference, if the text is one. */
export function parseToolResultUri(value: string): string | undefined {
  if (!value.startsWith(TOOL_RESULT_URI_SCHEME)) return undefined;
  const id = value.slice(TOOL_RESULT_URI_SCHEME.length);
  return isValidResultId(id) ? id : undefined;
}

export function toolResultUri(id: string): string {
  return `${TOOL_RESULT_URI_SCHEME}${id}`;
}

/** A path-shaped reference to a result file within this cache. */
function resultIdFromPath(dir: string, filePath: string): string | undefined {
  if (path.resolve(path.dirname(filePath)) !== path.resolve(dir)) {
    return undefined;
  }
  const match = RESULT_FILE.exec(path.basename(filePath));
  return match && isValidResultId(match[1]) ? match[1] : undefined;
}

export function formatToolResultCacheMiss(options: {
  ref: string;
  evicted?: EvictedToolResultEntry;
  cacheDir?: string;
}): string {
  const { evicted } = options;
  const lines = [
    `Error: cached tool result ${options.ref} is no longer available`,
  ];
  if (evicted) {
    const evictedPath =
      evicted.path ??
      (options.cacheDir ? path.join(options.cacheDir, evicted.fileName) : "");
    const where = evictedPath ? ` (it was ${evictedPath})` : "";
    lines.push(
      `Why: it was evicted from this session's tool-result cache by the ${evicted.reason} limit at ${evicted.evictedAt}${where}; the cache only keeps recent, bounded results`,
    );
    if (evicted.toolName) {
      lines.push(`Original tool: ${evicted.toolName} (cache id ${evicted.id})`);
    }
  } else {
    lines.push(
      "Why: it is not in this session's tool-result cache any more; results are kept only until a cap or the idle-iteration limit is reached",
    );
  }
  lines.push(
    `Next step: re-run the tool call that produced this output to regenerate it. Re-running read-only work (Read, Search, git status, test runs) is safe; do not repeat a command that changes state just to recover its output -- inspect the affected files or results instead. Cached results can be recalled while present with Read on ${TOOL_RESULT_URI_SCHEME}<id>.`,
  );
  return lines.join("\n");
}

export class ToolResultCache {
  private readonly dir: string;
  private readonly indexPath: string;

  constructor(options: { dir: string; indexPath?: string }) {
    this.dir = options.dir;
    this.indexPath =
      options.indexPath ??
      path.join(path.dirname(options.dir), TOOL_RESULT_INDEX_FILE);
  }

  /**
   * Store one result and return its id and path. A result larger than the
   * byte cap is not cached. Storing under an id or call id that already has an
   * entry replaces the old file, so a retried call never leaves a stale twin.
   */
  store(options: {
    toolName: string;
    content: string;
    id?: string;
    callId?: string;
    /** Store the result at this path instead of the cache's own folder. */
    filePath?: string;
  }): { id: string; path: string } | undefined {
    const limits = toolResultCacheLimits();
    const bytes = Buffer.byteLength(options.content, "utf-8");
    if (bytes > limits.maxBytes) return undefined;
    const id = options.id ?? randomBytes(6).toString("hex");
    if (!isValidResultId(id)) return undefined;
    let writtenPath: string | undefined;
    try {
      const filePath =
        options.filePath !== undefined
          ? options.filePath
          : path.join(
              this.dir,
              `${TOOL_RESULT_FILE_PREFIX}${id}${TOOL_RESULT_FILE_SUFFIX}`,
            );
      const targetDir = path.dirname(filePath);
      fs.mkdirSync(targetDir, { recursive: true, mode: 0o700 });
      try {
        fs.chmodSync(targetDir, 0o700);
      } catch {
        // Filesystems without POSIX modes; the file mode below still applies.
      }
      const index = this.load();
      index.entries = index.entries.map((entry) => ({
        ...entry,
        path: entry.path ?? path.join(this.dir, entry.fileName),
      }));
      const superseded = index.entries.filter(
        (entry) =>
          entry.id === id ||
          entry.path === filePath ||
          (options.callId !== undefined && entry.callId === options.callId),
      );
      for (const entry of superseded) {
        index.entries.splice(index.entries.indexOf(entry), 1);
        this.removeFile(entry);
        this.recordEviction(index, entry, "replaced");
      }
      index.evicted = index.evicted.filter(
        (record) => record.id !== id && record.path !== filePath,
      );
      const fileName = path.basename(filePath);
      const temp = `${filePath}.${process.pid}.tmp`;
      fs.writeFileSync(temp, options.content, {
        encoding: "utf-8",
        mode: 0o600,
      });
      fs.renameSync(temp, filePath);
      writtenPath = filePath;
      index.entries.push({
        id,
        toolName: options.toolName,
        callId: options.callId,
        fileName,
        path: filePath,
        bytes,
        createdAt: new Date().toISOString(),
        lastReferencedIteration: index.iteration,
        referenceCount: 0,
      });
      this.enforceCaps(index, id);
      if (!this.save(index)) {
        // Without a persisted index the new entry would be an orphan on disk
        // that the next load adopts as untracked; drop it so both sides agree.
        this.removeFile({ path: filePath });
        writtenPath = undefined;
        return undefined;
      }
      writtenPath = undefined;
      return { id, path: filePath };
    } catch (error) {
      if (writtenPath) this.removeFile({ path: writtenPath });
      logger.warn("Could not store a tool result in the cache", { error });
      return undefined;
    }
  }

  /** Find an entry without changing its eviction state. */
  lookup(ref: string): ToolResultLookup {
    try {
      return this.resolve(this.load(), ref);
    } catch {
      return { status: "missing" };
    }
  }

  /**
   * Reference a cached result: the model read it (or named its id). A hit
   * moves the entry to the most-recent end and restarts its idle clock, which
   * is what protects a referenced result from eviction.
   */
  touch(ref: string): ToolResultLookup {
    try {
      const index = this.load();
      const uriId = parseToolResultUri(ref);
      const id = uriId ?? resultIdFromPath(this.dir, ref);
      let result = this.resolve(index, ref);
      if (result.status === "found") {
        const { entry } = result;
        entry.lastReferencedIteration = index.iteration;
        entry.referenceCount += 1;
        index.entries.splice(index.entries.indexOf(entry), 1);
        index.entries.push(entry);
        this.save(index);
        return result;
      }
      if (
        result.status === "missing" ||
        (result.status === "evicted" && result.evicted.reason === "missing")
      ) {
        // An entry whose file vanished from disk is a miss, not a hit: retire
        // it now so the next lookup can explain what happened.
        const entryId = result.status === "missing" ? id : result.evicted.id;
        const entry = index.entries.find((item) => item.id === entryId);
        if (entry) {
          index.entries.splice(index.entries.indexOf(entry), 1);
          this.removeFile(entry);
          this.recordEviction(index, entry, "missing");
          this.save(index);
          result = {
            status: "evicted",
            evicted: index.evicted[index.evicted.length - 1],
          };
        }
      }
      return result;
    } catch {
      return { status: "missing" };
    }
  }

  /**
   * One model round passed: age every entry and evict the ones nobody has
   * referenced for the configured number of iterations. Returns how many were
   * evicted.
   */
  advanceIteration(): number {
    if (!fs.existsSync(this.indexPath)) return 0;
    try {
      const limits = toolResultCacheLimits();
      const index = this.load();
      index.iteration += 1;
      let evicted = 0;
      for (const entry of [...index.entries]) {
        if (
          index.iteration - entry.lastReferencedIteration >=
          limits.idleIterations
        ) {
          index.entries.splice(index.entries.indexOf(entry), 1);
          this.removeFile(entry);
          this.recordEviction(index, entry, "idle");
          evicted += 1;
        }
      }
      evicted += this.enforceCaps(index);
      this.save(index);
      return evicted;
    } catch {
      return 0;
    }
  }

  get directory(): string {
    return this.dir;
  }

  get indexFilePath(): string {
    return this.indexPath;
  }

  private resolve(index: ToolResultCacheIndex, ref: string): ToolResultLookup {
    const uriId = parseToolResultUri(ref);
    const id = uriId ?? resultIdFromPath(this.dir, ref);
    const refPath = path.resolve(ref);
    const entry =
      (id !== undefined
        ? index.entries.find((item) => item.id === id)
        : undefined) ??
      index.entries.find((item) => path.resolve(item.path) === refPath);
    if (entry) {
      if (fs.existsSync(entry.path)) {
        return { status: "found", entry, filePath: entry.path };
      }
      const evicted: EvictedToolResultEntry = {
        id: entry.id,
        toolName: entry.toolName,
        fileName: entry.fileName,
        path: entry.path,
        bytes: entry.bytes,
        evictedAt: new Date().toISOString(),
        reason: "missing",
      };
      return { status: "evicted", evicted };
    }
    const fileName =
      id !== undefined
        ? `${TOOL_RESULT_FILE_PREFIX}${id}${TOOL_RESULT_FILE_SUFFIX}`
        : undefined;
    const evicted = index.evicted.find(
      (record) =>
        (id !== undefined &&
          (record.id === id || record.fileName === fileName)) ||
        (record.path !== undefined && path.resolve(record.path) === refPath),
    );
    if (evicted) return { status: "evicted", evicted };
    return { status: "missing" };
  }

  private load(): ToolResultCacheIndex {
    let index = emptyIndex();
    if (fs.existsSync(this.indexPath)) {
      try {
        const parsed = JSON.parse(
          fs.readFileSync(this.indexPath, "utf-8"),
        ) as Partial<ToolResultCacheIndex>;
        if (parsed && parsed.version === 1) {
          index = {
            version: 1,
            iteration: Number.isFinite(parsed.iteration)
              ? Number(parsed.iteration)
              : 0,
            entries: Array.isArray(parsed.entries) ? parsed.entries : [],
            evicted: Array.isArray(parsed.evicted) ? parsed.evicted : [],
          };
        }
      } catch {
        index = emptyIndex();
      }
    }
    this.adoptUntrackedFiles(index);
    // Index files written before entries carried a full path still resolve.
    index.entries = index.entries.map((entry) => ({
      ...entry,
      path: entry.path ?? path.join(this.dir, entry.fileName),
    }));
    return index;
  }

  /**
   * Result files written before the index existed (or by another process)
   * still belong to the cache: adopt them oldest first so the caps can bound
   * them, and keep foreign files in the directory untouched.
   */
  private adoptUntrackedFiles(index: ToolResultCacheIndex): void {
    let names: string[];
    try {
      names = fs.readdirSync(this.dir);
    } catch {
      return;
    }
    const adopted: { entry: CachedToolResultEntry; mtimeMs: number }[] = [];
    const maxBytes = toolResultCacheLimits().maxBytes;
    for (const name of names) {
      const match = RESULT_FILE.exec(name);
      if (!match || !isValidResultId(match[1])) continue;
      const id = match[1];
      if (index.entries.some((entry) => entry.id === id)) continue;
      const full = path.join(this.dir, name);
      try {
        const stat = fs.lstatSync(full);
        if (!stat.isFile()) continue;
        // A result over the byte cap was spilled outside the cache on purpose;
        // adopting it would make enforceCaps delete the file the model was
        // just told holds the full output.
        if (stat.size > maxBytes) continue;
        adopted.push({
          mtimeMs: stat.mtimeMs,
          entry: {
            id,
            toolName: "unknown",
            fileName: name,
            path: full,
            bytes: stat.size,
            createdAt: new Date(stat.mtimeMs).toISOString(),
            lastReferencedIteration: index.iteration,
            referenceCount: 0,
          },
        });
      } catch {
        // Vanished between readdir and stat; nothing to adopt.
      }
    }
    adopted.sort((a, b) => a.mtimeMs - b.mtimeMs);
    for (const { entry } of adopted) {
      index.entries.push(entry);
      index.evicted = index.evicted.filter((record) => record.id !== entry.id);
    }
  }

  private enforceCaps(index: ToolResultCacheIndex, protectId?: string): number {
    const limits = toolResultCacheLimits();
    let evicted = 0;
    const totalBytes = () =>
      index.entries.reduce((sum, entry) => sum + entry.bytes, 0);
    while (
      index.entries.length > limits.maxEntries ||
      totalBytes() > limits.maxBytes
    ) {
      const victim = index.entries.find((entry) => entry.id !== protectId);
      if (!victim) break;
      const reason: ToolResultEvictionReason =
        index.entries.length > limits.maxEntries ? "entries" : "bytes";
      index.entries.splice(index.entries.indexOf(victim), 1);
      this.removeFile(victim);
      this.recordEviction(index, victim, reason);
      evicted += 1;
    }
    return evicted;
  }

  private recordEviction(
    index: ToolResultCacheIndex,
    entry: CachedToolResultEntry,
    reason: ToolResultEvictionReason,
  ): void {
    index.evicted.push({
      id: entry.id,
      toolName: entry.toolName,
      fileName: entry.fileName,
      path: entry.path,
      bytes: entry.bytes,
      evictedAt: new Date().toISOString(),
      reason,
    });
    if (index.evicted.length > MAX_EVICTED_RECORDS) {
      index.evicted.splice(0, index.evicted.length - MAX_EVICTED_RECORDS);
    }
  }

  private removeFile(entry: Pick<CachedToolResultEntry, "path">): void {
    try {
      fs.rmSync(entry.path, { force: true });
    } catch {
      // Best effort: a file that cannot be removed no longer has an index
      // entry and is adopted again on the next load.
    }
  }

  private save(index: ToolResultCacheIndex): boolean {
    try {
      fs.mkdirSync(path.dirname(this.indexPath), {
        recursive: true,
        mode: 0o700,
      });
      const temp = `${this.indexPath}.${process.pid}.tmp`;
      fs.writeFileSync(temp, JSON.stringify(index), {
        encoding: "utf-8",
        mode: 0o600,
      });
      fs.renameSync(temp, this.indexPath);
      return true;
    } catch (error) {
      // A cache that cannot persist its index must not fail the tool call.
      logger.warn("Could not persist the tool-result cache index", { error });
      return false;
    }
  }
}

/**
 * The cache a session's tool results live in. The directory is not created
 * here: read-only callers (Read looking up a reference, the loop advancing
 * the iteration) must not create session folders on their own.
 */
export function sessionToolResultCache(sessionId: string): ToolResultCache {
  const root = getSessionRoot(sessionId);
  return new ToolResultCache({
    dir: path.join(root, "tool-results"),
    indexPath: path.join(root, TOOL_RESULT_INDEX_FILE),
  });
}

/** The current session's cache, or undefined outside a session. */
export function currentSessionToolResultCache(): ToolResultCache | undefined {
  const sessionId = activeSessionId();
  if (!sessionId) return undefined;
  try {
    return sessionToolResultCache(sessionId);
  } catch {
    return undefined;
  }
}

/** Advance the current session's cache one model round; no session, no-op. */
export function advanceCurrentSessionToolResultCache(): number {
  try {
    return currentSessionToolResultCache()?.advanceIteration() ?? 0;
  } catch {
    return 0;
  }
}
