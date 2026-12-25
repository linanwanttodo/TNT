import { randomUUID } from "crypto";
import * as fs from "fs";
import * as path from "path";

/**
 * Cross-process lock around a synchronous read-modify-write of a shared file
 * (settings, the model list). Several windows and CLI processes share one
 * state directory, and an unlocked re-read/write drops the other writer's
 * change.
 *
 * The lock is an O_EXCL file holding a pid + nonce. An abandoned lock is
 * broken by renaming it aside first and re-checking its age: unlinking by
 * path after a staleness check lets a second contender delete the fresh lock
 * a successor just created, which is the race that lets two writers in at
 * once.
 */
export interface FileLockOptions {
  /** How long to wait for the lock before giving up. */
  timeoutMs?: number;
  /** A lock older than this is treated as abandoned. */
  staleMs?: number;
}

const DEFAULT_TIMEOUT_MS = 5_000;
const DEFAULT_STALE_MS = 30_000;

function sleep(ms: number): void {
  Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, ms);
}

/** Move an abandoned lock aside without ever deleting a live one. */
function breakStaleLock(lockPath: string, staleMs: number): boolean {
  let stat: fs.Stats;
  try {
    stat = fs.statSync(lockPath);
  } catch {
    return false; // Released already; the caller retries the create.
  }
  if (Date.now() - stat.mtimeMs <= staleMs) return false;
  const parked = `${lockPath}.stale.${process.pid}.${randomUUID()}`;
  try {
    fs.renameSync(lockPath, parked);
  } catch {
    return false;
  }
  let parkedNew = false;
  try {
    const parkedStat = fs.statSync(parked);
    parkedNew = Date.now() - parkedStat.mtimeMs <= staleMs;
  } catch {
    parkedNew = false;
  }
  if (parkedNew) {
    // A successor took the lock between the stat and the rename: hang it
    // back so its holder keeps exclusion.
    try {
      fs.linkSync(parked, lockPath);
    } catch {
      // Another contender already made a new lock; the parked one is spent.
    }
  }
  try {
    fs.rmSync(parked, { force: true });
  } catch {
    // The parked file is a copy at worst; the live lock is untouched.
  }
  return true;
}

export function withFileLockSync<T>(
  lockPath: string,
  fn: () => T,
  options: FileLockOptions = {},
): T {
  const timeoutMs = options.timeoutMs ?? DEFAULT_TIMEOUT_MS;
  const staleMs = options.staleMs ?? DEFAULT_STALE_MS;
  const token = `${process.pid}:${randomUUID()}`;
  fs.mkdirSync(path.dirname(lockPath), { recursive: true });
  const deadline = Date.now() + timeoutMs;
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
      if (breakStaleLock(lockPath, staleMs)) continue;
      if (Date.now() >= deadline) {
        throw new Error(`Timed out waiting for the file lock (${lockPath})`);
      }
      sleep(10);
    }
  }
  try {
    return fn();
  } finally {
    try {
      if (fs.readFileSync(lockPath, "utf8") === token) {
        fs.unlinkSync(lockPath);
      }
    } catch {
      // Already gone; nothing to release.
    }
  }
}
