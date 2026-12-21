import fs from "fs";
import path from "path";

const logger = {
  warn: (...args: unknown[]) => console.warn(...args),
  debug: (..._args: unknown[]) => {},
};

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

async function lockIsStale(
  lockPath: string,
  staleMs: number,
): Promise<boolean> {
  try {
    const stat = await fs.promises.stat(lockPath);
    return Date.now() - stat.mtimeMs > staleMs;
  } catch {
    // The holder released it between the failed open and this stat.
    return false;
  }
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
  const waitMs = options.waitMs ?? LOCK_WAIT_MS;
  const pollMs = options.pollMs ?? LOCK_POLL_MS;
  const staleMs = options.staleMs ?? LOCK_STALE_MS;
  const deadline = Date.now() + waitMs;
  await fs.promises.mkdir(path.dirname(lockPath), { recursive: true });

  let release: (() => Promise<void>) | undefined;
  while (release === undefined) {
    try {
      const handle = await fs.promises.open(lockPath, "wx");
      const token = `${process.pid}-${Date.now()}-${Math.random()
        .toString(36)
        .slice(2)}`;
      await handle.writeFile(token, "utf8");
      release = async () => {
        await handle.close().catch(() => {});
        // Only remove the lock if it is still ours: if this stale lock was
        // broken and a successor acquired it, deleting by path would release
        // the successor's lock and let two writers run concurrently.
        try {
          const current = await fs.promises.readFile(lockPath, "utf8");
          if (current === token) {
            await fs.promises.unlink(lockPath);
          }
        } catch {
          // Already gone or unreadable; nothing safe to release.
        }
      };
    } catch (error) {
      // Windows reports a sharing violation on the open handle as EPERM or
      // EACCES where POSIX reports EEXIST; both mean the same thing here, that
      // another writer holds the lock.
      const code = (error as NodeJS.ErrnoException).code;
      const lockHeld =
        code === "EEXIST" ||
        (process.platform === "win32" &&
          (code === "EPERM" || code === "EACCES"));
      if (!lockHeld) throw error;
      if (await lockIsStale(lockPath, staleMs)) {
        logger.debug("Breaking a stale permissions lock");
        try {
          await fs.promises.unlink(lockPath);
          continue;
        } catch (unlinkError) {
          const unlinkCode = (unlinkError as NodeJS.ErrnoException).code;
          if (unlinkCode === "ENOENT") continue;
          // Could not break the stale lock (e.g. Windows sharing violation):
          // fall through to the deadline/sleep path instead of spinning.
          logger.warn("Could not remove a stale permissions lock", unlinkError);
        }
      }
      if (Date.now() >= deadline) {
        logger.debug("Permissions lock waited too long; writing without it");
        release = async () => {};
        break;
      }
      await new Promise((resolve) => setTimeout(resolve, pollMs));
    }
  }

  try {
    return await fn();
  } finally {
    await release();
  }
}
