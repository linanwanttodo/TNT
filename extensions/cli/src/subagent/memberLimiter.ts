/**
 * Bounded concurrency for subagent dispatches.
 *
 * Two ceilings share one FIFO semaphore implementation:
 *
 * - the team member limiter, which keeps a lead from unpacking a large
 *   roster into unbounded parallel work; and
 * - the global subagent limiter, which bounds ordinary (and workflow)
 *   outermost dispatches process-wide. Nested dispatches never take a
 *   global slot — see `acquireGlobalSlotForDispatch` in dispatchScope.ts —
 *   so a team lead holding one global slot can always dispatch members
 *   (bounded by the member limiter instead) without deadlocking against
 *   itself when the global ceiling is full.
 *
 * Waiting is FIFO: a dispatch that arrives while every slot is held waits
 * for the next release rather than being dropped, and a slot is transferred
 * directly to the next waiter so the count can never exceed the limit
 * between a release and a resume.
 *
 * A queued dispatch takes an abort signal: a caller cancelled while queued
 * must not leave the dispatch parked on the FIFO, where it would wake after
 * a release and settle only when some other dispatch's slot frees up.
 */
export const MAX_CONCURRENT_TEAM_MEMBERS = 8;

/** Default process-wide ceiling for outermost subagent dispatches. */
export const DEFAULT_SUBAGENT_CONCURRENCY = 8;

/**
 * The global ceiling, overridable per process with
 * `TNT_SUBAGENT_CONCURRENCY`. Anything that is not a positive integer
 * (unset, blank, non-numeric, fractional, zero or negative) falls back to
 * the default rather than failing a dispatch over a typo in the shell.
 */
export function resolveSubagentConcurrencyLimit(
  raw: string | undefined = process.env.TNT_SUBAGENT_CONCURRENCY,
): number {
  if (raw === undefined || raw.trim() === "") {
    return DEFAULT_SUBAGENT_CONCURRENCY;
  }
  const parsed = Number(raw);
  return Number.isInteger(parsed) && parsed > 0
    ? parsed
    : DEFAULT_SUBAGENT_CONCURRENCY;
}

/**
 * One FIFO counting semaphore. `label` names the slot in the cancellation
 * message a queued waiter rejects with.
 */
export class ConcurrencySemaphore {
  private limit: number;
  private activeCount = 0;
  private readonly waiters: Array<() => void> = [];

  constructor(
    limit: number,
    private readonly label: string,
  ) {
    this.limit = Math.max(1, Math.floor(limit) || 1);
  }

  get active(): number {
    return this.activeCount;
  }

  get queued(): number {
    return this.waiters.length;
  }

  get capacity(): number {
    return this.limit;
  }

  async acquire(
    /**
     * Fires when the dispatch is cancelled while queued: the waiter leaves
     * the FIFO without taking a slot and the promise rejects, so the caller
     * settles as cancelled instead of running with an already-aborted
     * controller.
     */
    signal?: AbortSignal,
  ): Promise<void> {
    if (signal?.aborted) {
      throw new Error(
        `cancelled by the user while waiting for a ${this.label} slot`,
      );
    }
    if (this.activeCount < this.limit) {
      this.activeCount += 1;
      return;
    }
    await new Promise<void>((resolve, reject) => {
      const waiter = () => {
        signal?.removeEventListener("abort", onAbort);
        resolve();
      };
      const onAbort = () => {
        const index = this.waiters.indexOf(waiter);
        if (index >= 0) {
          this.waiters.splice(index, 1);
        }
        reject(
          new Error(
            `cancelled by the user while waiting for a ${this.label} slot`,
          ),
        );
      };
      signal?.addEventListener("abort", onAbort, { once: true });
      this.waiters.push(waiter);
    });
  }

  release(): void {
    const next = this.waiters.shift();
    if (next) {
      // The slot moves to the waiter; the active count stays unchanged.
      next();
      return;
    }
    this.activeCount = Math.max(0, this.activeCount - 1);
  }

  async withSlot<T>(task: () => Promise<T>, signal?: AbortSignal): Promise<T> {
    await this.acquire(signal);
    try {
      return await task();
    } finally {
      this.release();
    }
  }

  /** Test seam. Resets to a clean state; assumes no waiter is parked. */
  reset(nextLimit: number): void {
    this.limit = Math.max(1, Math.floor(nextLimit) || 1);
    this.activeCount = 0;
    this.waiters.length = 0;
  }
}

const teamMemberSemaphore = new ConcurrencySemaphore(
  MAX_CONCURRENT_TEAM_MEMBERS,
  "member",
);

const globalSubagentSemaphore = new ConcurrencySemaphore(
  resolveSubagentConcurrencyLimit(),
  "subagent",
);

export function getActiveTeamMemberCount(): number {
  return teamMemberSemaphore.active;
}

export function acquireTeamMemberSlot(signal?: AbortSignal): Promise<void> {
  return teamMemberSemaphore.acquire(signal);
}

export function releaseTeamMemberSlot(): void {
  teamMemberSemaphore.release();
}

export function withTeamMemberSlot<T>(task: () => Promise<T>): Promise<T> {
  return teamMemberSemaphore.withSlot(task);
}

/** Test seam. Resets the process-wide member limiter to a clean state. */
export function resetTeamMemberLimiter(
  nextLimit: number = MAX_CONCURRENT_TEAM_MEMBERS,
): void {
  teamMemberSemaphore.reset(nextLimit);
}

/** Outermost dispatches currently holding a global slot. */
export function getActiveSubagentCount(): number {
  return globalSubagentSemaphore.active;
}

/** Outermost dispatches currently queued for a global slot. */
export function getQueuedSubagentCount(): number {
  return globalSubagentSemaphore.queued;
}

/** The global ceiling currently in force. */
export function getSubagentConcurrencyLimit(): number {
  return globalSubagentSemaphore.capacity;
}

export function acquireSubagentSlot(signal?: AbortSignal): Promise<void> {
  return globalSubagentSemaphore.acquire(signal);
}

export function releaseSubagentSlot(): void {
  globalSubagentSemaphore.release();
}

export function withSubagentSlot<T>(
  task: () => Promise<T>,
  signal?: AbortSignal,
): Promise<T> {
  return globalSubagentSemaphore.withSlot(task, signal);
}

/**
 * Test seam. Resets the global limiter to a clean state; with no explicit
 * limit it re-reads `TNT_SUBAGENT_CONCURRENCY`, so a test can set the
 * environment and observe the resolution the next process would get.
 */
export function resetSubagentLimiter(nextLimit?: number): void {
  globalSubagentSemaphore.reset(nextLimit ?? resolveSubagentConcurrencyLimit());
}
