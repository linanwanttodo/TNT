import { withFileMutexAsync } from "../util/fileMutex.js";

const LOCK_WAIT_MS = 2000;
const LOCK_POLL_MS = 25;
const LOCK_STALE_MS = 10_000;

export interface PermissionWriteLockOptions {
  /** How long to wait for a held lock before writing anyway. */
  waitMs?: number;
  /** How often to retry while the lock is held. */
  pollMs?: number;
  /** A lock older than this belongs to a process that is gone. */
  staleMs?: number;
}

/**
 * Runs fn while holding an exclusive lock file, so two writers appending to
 * the same YAML - a second session, a hook, the TUI and a headless run - queue
 * up instead of each overwriting the other's read-modify-write.
 *
 * Two degraded paths, both logged rather than hidden: a lock older than
 * staleMs is broken instead of waited on forever (whatever created it may be
 * gone), and a wait past waitMs proceeds anyway - refusing to record a
 * permission the user just granted is worse than a rare lost append, and the
 * write itself is atomic either way.
 */
export async function withPermissionWriteLock<T>(
  lockPath: string,
  fn: () => Promise<T>,
  options: PermissionWriteLockOptions = {},
): Promise<T> {
  return withFileMutexAsync(lockPath, fn, {
    timeoutMs: options.waitMs ?? LOCK_WAIT_MS,
    pollMs: options.pollMs ?? LOCK_POLL_MS,
    staleMs: options.staleMs ?? LOCK_STALE_MS,
    runOnTimeout: true,
  });
}
