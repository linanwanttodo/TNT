import { randomUUID } from "crypto";
import * as fs from "fs";
import * as path from "path";

/**
 * Cross-process mutex around a small read-modify-write of a shared file.
 *
 * The lock is an O_EXCL file holding a pid + nonce. An abandoned lock is
 * broken by renaming it aside first and re-checking its age: unlinking by
 * path after a staleness check lets a second contender delete the fresh
 * lock a successor just created, which is the race that lets two writers
 * in at once. If the parked lock turns out to be fresh it is linked back
 * before the copy is removed.
 */
export interface FileMutexOptions {
  /** How long to wait for the lock before giving up. */
  timeoutMs?: number;
  /** A lock older than this is treated as abandoned. */
  staleMs?: number;
  /** How often to retry while the lock is held. */
  pollMs?: number;
  /** Run the body without the lock when timeoutMs elapses instead of throwing. */
  runOnTimeout?: boolean;
}

const DEFAULT_TIMEOUT_MS = 5_000;
const DEFAULT_STALE_MS = 30_000;
const DEFAULT_POLL_MS = 10;

function sleepSync(ms: number): void {
  Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, ms);
}

function isLockHeld(error: unknown): boolean {
  const code = (error as NodeJS.ErrnoException).code;
  return (
    code === "EEXIST" ||
    (process.platform === "win32" && (code === "EPERM" || code === "EACCES"))
  );
}

function writeTokenSync(lockPath: string, token: string): void {
  const fd = fs.openSync(lockPath, "wx");
  try {
    fs.writeSync(fd, token);
  } finally {
    fs.closeSync(fd);
  }
}

/** Move an abandoned lock aside without ever deleting a live one. */
export function breakStaleLockFile(lockPath: string, staleMs: number): boolean {
  let stat: fs.Stats;
  try {
    stat = fs.statSync(lockPath);
  } catch {
    return false;
  }
  if (Date.now() - stat.mtimeMs <= staleMs) return false;
  const parked = `${lockPath}.stale.${process.pid}.${randomUUID()}`;
  try {
    fs.renameSync(lockPath, parked);
  } catch {
    return false;
  }
  let parkedFresh = false;
  try {
    parkedFresh = Date.now() - fs.statSync(parked).mtimeMs <= staleMs;
  } catch {
    parkedFresh = false;
  }
  if (parkedFresh) {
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
  return !parkedFresh;
}

function releaseToken(lockPath: string, token: string): void {
  try {
    if (fs.readFileSync(lockPath, "utf8") === token) {
      fs.unlinkSync(lockPath);
    }
  } catch {
    // Already gone; nothing safe to release.
  }
}

export function withFileMutexSync<T>(
  lockPath: string,
  fn: () => T,
  options: FileMutexOptions = {},
): T {
  const timeoutMs = options.timeoutMs ?? DEFAULT_TIMEOUT_MS;
  const staleMs = options.staleMs ?? DEFAULT_STALE_MS;
  const pollMs = options.pollMs ?? DEFAULT_POLL_MS;
  fs.mkdirSync(path.dirname(lockPath), { recursive: true });
  const token = `${process.pid}:${randomUUID()}`;
  const deadline = Date.now() + timeoutMs;
  let acquired = false;
  for (;;) {
    try {
      writeTokenSync(lockPath, token);
      acquired = true;
      break;
    } catch (error) {
      if (!isLockHeld(error)) throw error;
    }
    if (breakStaleLockFile(lockPath, staleMs)) continue;
    if (Date.now() >= deadline) {
      if (options.runOnTimeout) break;
      throw new Error(`Timed out waiting for the file lock (${lockPath})`);
    }
    sleepSync(pollMs);
  }
  try {
    return fn();
  } finally {
    if (acquired) releaseToken(lockPath, token);
  }
}

export async function withFileMutexAsync<T>(
  lockPath: string,
  fn: () => Promise<T>,
  options: FileMutexOptions = {},
): Promise<T> {
  const timeoutMs = options.timeoutMs ?? DEFAULT_TIMEOUT_MS;
  const staleMs = options.staleMs ?? DEFAULT_STALE_MS;
  const pollMs = options.pollMs ?? DEFAULT_POLL_MS;
  await fs.promises.mkdir(path.dirname(lockPath), { recursive: true });
  const token = `${process.pid}:${randomUUID()}`;
  const deadline = Date.now() + timeoutMs;
  let acquired = false;
  for (;;) {
    try {
      const handle = await fs.promises.open(lockPath, "wx");
      try {
        await handle.writeFile(token, "utf8");
      } finally {
        await handle.close().catch(() => {});
      }
      acquired = true;
      break;
    } catch (error) {
      if (!isLockHeld(error)) throw error;
    }
    if (breakStaleLockFile(lockPath, staleMs)) continue;
    if (Date.now() >= deadline) {
      if (options.runOnTimeout) break;
      throw new Error(`Timed out waiting for the file lock (${lockPath})`);
    }
    await new Promise((resolve) => setTimeout(resolve, pollMs));
  }
  try {
    return await fn();
  } finally {
    if (acquired) releaseToken(lockPath, token);
  }
}
