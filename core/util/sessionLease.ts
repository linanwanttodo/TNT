import { randomUUID } from "crypto";
import * as fs from "fs";
import * as path from "path";

import { withFileMutexSync } from "./fileMutex.js";
import { getSessionsFolderPath } from "./paths.js";

/**
 * Cross-process writer lease for a session.
 *
 * Two editor windows run two extension hosts sharing one sessions
 * directory; an in-memory ownership registry in either host cannot see
 * the other, so both could open and write the same session file
 * (last writer wins, silently). A lease file per session, held while
 * a host displays the session or runs a turn on it, makes the second
 * host refuse instead. The lease carries the holder's pid and an
 * expiry refreshed by heartbeat; a crashed holder's lease expires and
 * can be taken over, so no stale lock can wedge a session forever.
 *
 * This is a writer-exclusion lease, not a data lock: reads are always
 * allowed, and a holder that stops heartbeating (window closed,
 * process killed) loses the session after the TTL.
 */

export interface SessionLeaseInfo {
  sessionId: string;
  ownerId: string;
  pid: number;
  surface?: string;
  acquiredAt: number;
  heartbeatAt: number;
  expiresAt: number;
}

export type LeaseAcquireResult =
  | { ok: true; lease: SessionLeaseInfo }
  | { ok: false; heldBy: SessionLeaseInfo };

export const SESSION_LEASE_TTL_MS = 30_000;
export const SESSION_LEASE_HEARTBEAT_MS = 10_000;

const SESSION_ID_PATTERN = /^[A-Za-z0-9][A-Za-z0-9._-]*$/;

export function assertValidSessionId(sessionId: string): void {
  if (
    typeof sessionId !== "string" ||
    !SESSION_ID_PATTERN.test(sessionId) ||
    sessionId.includes("..")
  ) {
    throw new Error(`Invalid session id: ${sessionId}`);
  }
}

export class SessionLeaseStore {
  private readonly ttlMs: number;
  private readonly now: () => number;

  constructor(
    private readonly dir: string,
    opts: { ttlMs?: number; now?: () => number } = {},
  ) {
    this.ttlMs = opts.ttlMs ?? SESSION_LEASE_TTL_MS;
    this.now = opts.now ?? Date.now;
  }

  private leasePath(sessionId: string): string {
    assertValidSessionId(sessionId);
    return path.join(this.dir, `${sessionId}.json`);
  }

  private read(sessionId: string): SessionLeaseInfo | null {
    try {
      const parsed = JSON.parse(
        fs.readFileSync(this.leasePath(sessionId), "utf8"),
      ) as SessionLeaseInfo;
      if (
        !parsed ||
        typeof parsed.ownerId !== "string" ||
        typeof parsed.expiresAt !== "number"
      ) {
        return null;
      }
      return parsed;
    } catch {
      return null;
    }
  }

  private isLive(lease: SessionLeaseInfo): boolean {
    return lease.expiresAt > this.now();
  }

  /** Current live holder other than `ownerId`, or null. */
  foreignHolder(sessionId: string, ownerId: string): SessionLeaseInfo | null {
    const lease = this.read(sessionId);
    if (!lease || lease.ownerId === ownerId || !this.isLive(lease)) {
      return null;
    }
    return lease;
  }

  private withMutation<T>(sessionId: string, fn: () => T): T {
    fs.mkdirSync(this.dir, { recursive: true });
    return withFileMutexSync(`${this.leasePath(sessionId)}.mutex`, fn, {
      timeoutMs: 5_000,
      staleMs: 10_000,
    });
  }

  acquire(
    sessionId: string,
    ownerId: string,
    surface?: string,
  ): LeaseAcquireResult {
    return this.withMutation(sessionId, () =>
      this.acquireLocked(sessionId, ownerId, surface),
    );
  }

  private acquireLocked(
    sessionId: string,
    ownerId: string,
    surface?: string,
  ): LeaseAcquireResult {
    const target = this.leasePath(sessionId);
    for (let attempt = 0; attempt < 5; attempt++) {
      const existing = this.read(sessionId);
      if (existing && this.isLive(existing)) {
        if (existing.ownerId !== ownerId) {
          return { ok: false, heldBy: existing };
        }
        // Already ours: refresh in place.
        const refreshed = this.refreshLocked(sessionId, ownerId, surface);
        if (refreshed) {
          return { ok: true, lease: refreshed };
        }
        continue;
      }
      // Expired or corrupt leftovers: move aside atomically, then verify
      // what we moved. A contender that published a live lease between
      // our read and the rename must have it hung back, or we would delete
      // a lease its owner believes it holds.
      const moved = this.parkLeaseFile(target, ownerId);
      if (moved.state === "retry") continue;
      if (moved.state === "live-foreign") {
        return { ok: false, heldBy: moved.lease };
      }
      const now = this.now();
      const lease: SessionLeaseInfo = {
        sessionId,
        ownerId,
        pid: process.pid,
        surface,
        acquiredAt: now,
        heartbeatAt: now,
        expiresAt: now + this.ttlMs,
      };
      // Publish with link(): the lease appears atomically with its
      // full contents, and exactly one contender wins the create.
      const tmp = `${target}.tmp-${randomUUID()}`;
      try {
        fs.writeFileSync(tmp, JSON.stringify(lease));
        fs.linkSync(tmp, target);
        return { ok: true, lease };
      } catch (error) {
        if ((error as NodeJS.ErrnoException).code === "EEXIST") {
          continue; // Another contender won; loop to observe it.
        }
        throw error;
      } finally {
        fs.rmSync(tmp, { force: true });
      }
    }
    const holder = this.read(sessionId);
    if (holder && holder.ownerId !== ownerId) {
      return { ok: false, heldBy: holder };
    }
    throw new Error(`Could not acquire the lease for session ${sessionId}`);
  }

  /**
   * Move the lease file aside and inspect it. A live lease owned by
   * someone else is linked back before the parked copy is removed.
   */
  private parkLeaseFile(
    target: string,
    ownerId: string,
  ):
    | { state: "cleared" }
    | { state: "retry" }
    | { state: "live-foreign"; lease: SessionLeaseInfo } {
    const trash = `${target}.expired-${randomUUID()}`;
    try {
      fs.renameSync(target, trash);
    } catch (error) {
      return (error as NodeJS.ErrnoException).code === "ENOENT"
        ? { state: "cleared" }
        : { state: "retry" };
    }
    let moved: SessionLeaseInfo | null = null;
    try {
      const parsed = JSON.parse(
        fs.readFileSync(trash, "utf8"),
      ) as SessionLeaseInfo;
      if (
        parsed &&
        typeof parsed.ownerId === "string" &&
        typeof parsed.expiresAt === "number"
      ) {
        moved = parsed;
      }
    } catch {
      moved = null;
    }
    if (moved && moved.ownerId !== ownerId && this.isLive(moved)) {
      try {
        fs.linkSync(trash, target);
      } catch {
        // Someone else already published a new lease; theirs stands.
      }
      try {
        fs.rmSync(trash, { force: true });
      } catch {
        // A leftover parked copy does not hold the lease.
      }
      return { state: "live-foreign", lease: moved };
    }
    try {
      fs.rmSync(trash, { force: true });
    } catch {
      // Same as above; the stale lease is no longer at target.
    }
    return { state: "cleared" };
  }

  /**
   * Heartbeat: extends our lease. Returns the updated lease, or null
   * when the lease is no longer ours (expired and taken over, or
   * released) - the caller must stop treating itself as the writer.
   */
  refresh(
    sessionId: string,
    ownerId: string,
    surface?: string,
  ): SessionLeaseInfo | null {
    return this.withMutation(sessionId, () =>
      this.refreshLocked(sessionId, ownerId, surface),
    );
  }

  private refreshLocked(
    sessionId: string,
    ownerId: string,
    surface?: string,
  ): SessionLeaseInfo | null {
    const existing = this.read(sessionId);
    if (!existing || existing.ownerId !== ownerId) {
      return null;
    }
    const now = this.now();
    const updated: SessionLeaseInfo = {
      ...existing,
      surface: surface ?? existing.surface,
      heartbeatAt: now,
      expiresAt: now + this.ttlMs,
    };
    const target = this.leasePath(sessionId);
    const tmp = `${target}.tmp-${randomUUID()}`;
    try {
      fs.writeFileSync(tmp, JSON.stringify(updated));
      fs.renameSync(tmp, target);
    } finally {
      fs.rmSync(tmp, { force: true });
    }
    // The mutation lock serializes takeover and refresh, so a holder
    // whose lease was taken over can never clobber the new holder.
    const after = this.read(sessionId);
    return after && after.ownerId === ownerId ? updated : null;
  }

  release(sessionId: string, ownerId: string): void {
    this.withMutation(sessionId, () => {
      const existing = this.read(sessionId);
      if (!existing || existing.ownerId !== ownerId) {
        return;
      }
      const target = this.leasePath(sessionId);
      // Move aside first, then verify it was ours, so a lease taken over
      // after expiry is not deleted from under its new holder.
      const trash = `${target}.released-${randomUUID()}`;
      try {
        fs.renameSync(target, trash);
      } catch {
        return;
      }
      try {
        const moved = JSON.parse(
          fs.readFileSync(trash, "utf8"),
        ) as SessionLeaseInfo;
        if (moved.ownerId !== ownerId) {
          // Not ours after all; put it back if the slot is still free.
          try {
            fs.linkSync(trash, target);
          } catch {
            // Someone else already holds a lease; theirs stands.
          }
        }
      } catch {
        // Corrupt moved file: nothing worth restoring.
      } finally {
        fs.rmSync(trash, { force: true });
      }
    });
  }

  /** All live leases, optionally excluding one owner. */
  listLive(excludeOwnerId?: string): SessionLeaseInfo[] {
    let names: string[];
    try {
      names = fs.readdirSync(this.dir);
    } catch {
      return [];
    }
    const live: SessionLeaseInfo[] = [];
    for (const name of names) {
      if (!name.endsWith(".json")) {
        continue;
      }
      const sessionId = name.slice(0, -".json".length);
      let lease: SessionLeaseInfo | null;
      try {
        lease = this.read(sessionId);
      } catch {
        continue;
      }
      if (lease && this.isLive(lease) && lease.ownerId !== excludeOwnerId) {
        live.push(lease);
      }
    }
    return live;
  }
}

let defaultStore: SessionLeaseStore | undefined;

/** Lease store beside the session files (`sessions/.leases/`). */
export function defaultSessionLeaseStore(): SessionLeaseStore {
  if (!defaultStore) {
    defaultStore = new SessionLeaseStore(
      path.join(getSessionsFolderPath(), ".leases"),
    );
  }
  return defaultStore;
}
