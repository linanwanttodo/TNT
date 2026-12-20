import { randomUUID } from "crypto";
import * as fs from "fs";
import * as path from "path";

/**
 * Cross-process lock around a sessions.json read-modify-write, via an
 * O_EXCL lock file beside the index. Several windows and CLI processes
 * share one state directory; without this, two writers interleaving
 * their re-read/merge/write can drop each other's rows even though each
 * merge is correct in isolation. The critical section is a small
 * synchronous read+atomic rename, so spinning briefly is fine. A lock
 * older than the stale threshold is treated as abandoned by a crashed
 * holder and broken.
 *
 * Shared by every sessions.json writer (the history index flush and the
 * retention index prune) so they exclude each other, not just
 * themselves. Callers must re-read the index inside the lock: merging
 * into a snapshot taken before it is the lost-update this prevents.
 */
const SESSIONS_LOCK_TIMEOUT_MS = 5_000;
const SESSIONS_LOCK_STALE_MS = 30_000;

export function withSessionsListLock<T>(listPath: string, fn: () => T): T {
  const lockPath = `${listPath}.lock`;
  fs.mkdirSync(path.dirname(lockPath), { recursive: true });
  const token = `${process.pid}:${randomUUID()}`;
  const deadline = Date.now() + SESSIONS_LOCK_TIMEOUT_MS;
  for (;;) {
    try {
      const fd = fs.openSync(lockPath, "wx");
      try {
        fs.writeSync(fd, token);
      } finally {
        fs.closeSync(fd);
      }
      break;
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code !== "EEXIST") {
        throw error;
      }
      try {
        const stat = fs.statSync(lockPath);
        if (Date.now() - stat.mtimeMs > SESSIONS_LOCK_STALE_MS) {
          fs.unlinkSync(lockPath);
          continue;
        }
      } catch {
        continue; // Holder released it; retry the create.
      }
      if (Date.now() >= deadline) {
        throw new Error(
          `Timed out waiting for the sessions.json lock (${lockPath})`,
        );
      }
      // Synchronous sleep: the whole index-write path is synchronous.
      Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 10);
    }
  }
  try {
    return fn();
  } finally {
    try {
      // Only remove the lock if it is still ours (it may have been
      // broken as stale and re-acquired by someone else).
      if (fs.readFileSync(lockPath, "utf-8") === token) {
        fs.unlinkSync(lockPath);
      }
    } catch {
      // Already gone; nothing to release.
    }
  }
}
