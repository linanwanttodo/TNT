import { createHash } from "crypto";
import * as fs from "fs";
import * as path from "path";

/**
 * What a file looked like the last time the model was shown or written it.
 * The write tools refuse to act on a file that has since changed on disk,
 * because the alternative is silently overwriting work done outside TNT - the
 * user's editor, a formatter, a git operation, a background job.
 */
type FileStamp = {
  size: number;
  mtimeMs: number;
  ino: number;
  /**
   * Content digest. Size, mtime and inode can all stay the same across an
   * external write (a formatter that preserves length, a coarse filesystem
   * clock, an editor that keeps the inode), so the digest is what makes the
   * change observable. Omitted for files too large to hash on every check.
   */
  hash?: string;
};

const MAX_HASH_BYTES = 4 * 1024 * 1024;
const MAX_SNAPSHOT_BYTES = 64 * 1024;
const MAX_SNAPSHOTS = 24;
const MAX_DIGEST_CACHE = 256;
const snapshots = new Map<string, string>();
const digestCache = new Map<string, string>();

const lastSeen = new Map<string, FileStamp | undefined>();

/**
 * The stamp a change was already announced at. Without it every turn of a long
 * task repeats one stale file, and a note that repeats stops being a signal; with
 * it, the same change is mentioned once and a later change is mentioned again.
 */
const announced = new Map<string, FileStamp | undefined>();

function sameStamp(
  a: FileStamp | undefined,
  b: FileStamp | undefined,
): boolean {
  if (!a || !b) return a === b;
  return (
    a.size === b.size &&
    a.mtimeMs === b.mtimeMs &&
    a.ino === b.ino &&
    (a.hash === undefined || b.hash === undefined || a.hash === b.hash)
  );
}

function hashOf(
  filePath: string,
  size: number,
  mtimeMs: number,
  ino: number,
): string | undefined {
  if (size > MAX_HASH_BYTES) return undefined;
  const cacheKey = `${filePath}\u0000${size}\u0000${mtimeMs}\u0000${ino}`;
  const cached = digestCache.get(cacheKey);
  if (cached !== undefined) {
    digestCache.delete(cacheKey);
    digestCache.set(cacheKey, cached);
    return cached;
  }
  try {
    const digest = createHash("sha256")
      .update(fs.readFileSync(filePath))
      .digest("hex");
    digestCache.set(cacheKey, digest);
    while (digestCache.size > MAX_DIGEST_CACHE) {
      const oldest = digestCache.keys().next().value;
      if (oldest === undefined) break;
      digestCache.delete(oldest);
    }
    return digest;
  } catch {
    return undefined;
  }
}

function stampOf(filePath: string): FileStamp | undefined {
  try {
    const stat = fs.statSync(filePath);
    return {
      size: stat.size,
      mtimeMs: stat.mtimeMs,
      ino: stat.ino,
      hash: hashOf(filePath, stat.size, stat.mtimeMs, stat.ino),
    };
  } catch {
    return undefined;
  }
}

/**
 * Symlinks and relative paths must not give the same file two records, so every
 * key is the resolved path the read tool used.
 */
function seenKey(filePath: string): string {
  try {
    return fs.realpathSync(filePath);
  } catch {
    return path.resolve(filePath);
  }
}

function snapshotOf(filePath: string): string | undefined {
  try {
    if (fs.statSync(filePath).size > MAX_SNAPSHOT_BYTES) {
      return undefined;
    }
    const content = fs.readFileSync(filePath, "utf-8");
    return content.includes("\u0000") ? undefined : content;
  } catch {
    return undefined;
  }
}

function rememberSnapshot(filePath: string): void {
  const content = snapshotOf(filePath);
  snapshots.delete(filePath);
  if (content === undefined) {
    return;
  }
  snapshots.set(filePath, content);
  while (snapshots.size > MAX_SNAPSHOTS) {
    const oldest = snapshots.keys().next().value;
    if (oldest === undefined) break;
    snapshots.delete(oldest);
  }
}

export function markFileAsSeen(filePath: string): void {
  const key = seenKey(filePath);
  lastSeen.set(key, stampOf(key));
  rememberSnapshot(key);
  // Re-reading is the reset: a change after this point is news again.
  announced.delete(key);
}

export function hasSeenFile(filePath: string): boolean {
  return lastSeen.has(seenKey(filePath));
}

export interface ChangedFile {
  path: string;
  /** The file is gone rather than different. */
  deleted: boolean;
  /** The content the model was shown, when a bounded snapshot exists. */
  previous?: string;
}

/**
 * Files the model was shown that are no longer what it was shown, each reported
 * once per change. Order is by path so the same set of changes produces the same
 * text every run.
 */
export function changedFilesSinceSeen(): ChangedFile[] {
  const changed: ChangedFile[] = [];

  for (const [key, seen] of lastSeen) {
    if (!seen) continue;
    const current = stampOf(key);
    if (sameStamp(current, seen)) continue;
    if (announced.has(key) && sameStamp(announced.get(key), current)) continue;

    announced.set(key, current);
    changed.push({
      path: key,
      deleted: !current,
      previous: snapshots.get(key),
    });
  }

  return changed.sort((a, b) =>
    a.path < b.path ? -1 : a.path > b.path ? 1 : 0,
  );
}

/**
 * Only positive evidence of a change counts. A file recorded while it was not
 * on disk has no stamp to compare, and refusing then would turn a test fixture
 * or a vanished file into a bogus "someone else edited this" message.
 */
export function changedSinceSeen(filePath: string): boolean {
  const key = seenKey(filePath);
  const seen = lastSeen.get(key);
  if (!seen) return false;
  const current = stampOf(key);
  if (!current) return true;
  if (
    current.size !== seen.size ||
    current.mtimeMs !== seen.mtimeMs ||
    current.ino !== seen.ino
  ) {
    return true;
  }
  // The stamp looks unchanged; the digest catches an external write that kept
  // the length and the timestamp.
  return (
    current.hash !== undefined &&
    seen.hash !== undefined &&
    current.hash !== seen.hash
  );
}

export function forgetSeenFiles(): void {
  lastSeen.clear();
  announced.clear();
  snapshots.clear();
  digestCache.clear();
}
