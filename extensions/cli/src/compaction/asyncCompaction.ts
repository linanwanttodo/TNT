import type { ChatHistoryItem } from "core/index.js";

import type { CompactionResult } from "./index.js";

/**
 * Background preparation for compaction.
 *
 * Synchronous compaction makes the user wait out a summary call at the
 * exact moment the conversation is longest. Instead, once usage passes a
 * configurable fraction of the compaction trigger (default 70%), the
 * trajectory is snapshotted and summarized in the background while the
 * foreground keeps working. At the trigger, the prepared summary is
 * swapped in and everything that arrived after the snapshot is appended
 * verbatim, so the blocking work left is a prefix check and a persist.
 *
 * Safety rules, in order:
 * - The foreground request is never touched while preparing: no history
 *   rewrite, no tool-result trim, so the cached prefix stays byte-stable.
 * - A prepared result is only applied when the current history still
 *   starts with the exact snapshot items. Any divergence (edit, fork,
 *   another compaction) discards it and the synchronous path runs.
 * - Failure, timeout, hook refusal, or an abandoned summary all discard
 *   the preparation; the synchronous path is the fallback, unchanged.
 * - Stop cancels the background summary through its own controller.
 */

export type AsyncCompactionStatus =
  "idle" | "preparing" | "ready" | "failed" | "blocked";

export interface PreparedCompaction {
  status: Exclude<AsyncCompactionStatus, "idle">;
  /** Snapshot items, by reference; the prefix check compares against these. */
  snapshot: ChatHistoryItem[];
  startedAt: number;
  controller: AbortController;
  promise: Promise<CompactionResult | undefined>;
  result?: CompactionResult;
  error?: Error;
}

export interface AsyncCompactionInfo {
  status: AsyncCompactionStatus;
  snapshotLength?: number;
  startedAt?: number;
}

function sameItem(a: ChatHistoryItem, b: ChatHistoryItem): boolean {
  if (a === b) return true;
  try {
    return JSON.stringify(a) === JSON.stringify(b);
  } catch {
    return false;
  }
}

/** Whether `current` still begins with every snapshot item, in order. */
export function historyExtendsSnapshot(
  snapshot: ChatHistoryItem[],
  current: ChatHistoryItem[],
): boolean {
  if (current.length < snapshot.length) return false;
  for (let i = 0; i < snapshot.length; i++) {
    if (!sameItem(snapshot[i], current[i])) return false;
  }
  return true;
}

/**
 * The history to install at the switch point: the prepared compaction of
 * the snapshot plus every item that arrived after it, verbatim. Returns
 * undefined when the preparation cannot be used (abandoned summary, or
 * the current history no longer extends the snapshot).
 */
export function mergePreparedCompaction(
  prepared: PreparedCompaction,
  current: ChatHistoryItem[],
): ChatHistoryItem[] | undefined {
  if (!prepared.result || prepared.result.abandoned) return undefined;
  if (!historyExtendsSnapshot(prepared.snapshot, current)) return undefined;
  return [
    ...prepared.result.compactedHistory,
    ...current.slice(prepared.snapshot.length),
  ];
}

export class AsyncCompactionManager {
  private readonly bySession = new WeakMap<object, PreparedCompaction>();

  status(session: object): AsyncCompactionInfo {
    const prepared = this.bySession.get(session);
    if (!prepared) return { status: "idle" };
    return {
      status: prepared.status,
      snapshotLength: prepared.snapshot.length,
      startedAt: prepared.startedAt,
    };
  }

  get(session: object): PreparedCompaction | undefined {
    return this.bySession.get(session);
  }

  /**
   * Start preparing a summary of `snapshot` unless one is already in
   * flight or settled for a snapshot this history still extends. A failed
   * or blocked preparation is not retried until the history has grown
   * past the snapshot it failed on, so a broken summarizer is not called
   * every round.
   */
  maybePrepare(
    session: object,
    snapshot: ChatHistoryItem[],
    run: (signal: AbortSignal) => Promise<CompactionResult | undefined>,
    options: { timeoutMs?: number } = {},
  ): PreparedCompaction | undefined {
    const existing = this.bySession.get(session);
    if (existing) {
      if (existing.status === "preparing" || existing.status === "ready") {
        return existing;
      }
      // failed | blocked: only retry once the conversation has moved on.
      if (snapshot.length <= existing.snapshot.length) {
        return existing;
      }
    }

    const controller = new AbortController();
    const prepared: PreparedCompaction = {
      status: "preparing",
      snapshot: [...snapshot],
      startedAt: Date.now(),
      controller,
      promise: Promise.resolve(undefined),
    };
    const timeoutMs = options.timeoutMs;
    const timer =
      timeoutMs !== undefined && timeoutMs > 0
        ? setTimeout(() => controller.abort(), timeoutMs)
        : undefined;
    timer?.unref?.();

    prepared.promise = (async () => {
      try {
        const result = await run(controller.signal);
        if (timer) clearTimeout(timer);
        if (controller.signal.aborted) {
          prepared.status = "failed";
          prepared.error = new Error("Background compaction cancelled");
          return undefined;
        }
        if (result === undefined) {
          // The run declined (for example a hook refusal): not a failure,
          // and not retried for this snapshot.
          prepared.status = "blocked";
          return undefined;
        }
        prepared.result = result;
        prepared.status = "ready";
        return result;
      } catch (error) {
        if (timer) clearTimeout(timer);
        prepared.status = "failed";
        prepared.error =
          error instanceof Error ? error : new Error(String(error));
        return undefined;
      }
    })();
    this.bySession.set(session, prepared);
    return prepared;
  }

  /** Drop the preparation for a session, cancelling it if still running. */
  cancel(session: object): boolean {
    const prepared = this.bySession.get(session);
    if (!prepared) return false;
    this.bySession.delete(session);
    if (prepared.status === "preparing") {
      prepared.controller.abort();
    }
    return true;
  }

  /** Take (and clear) the preparation, whatever state it is in. */
  take(session: object): PreparedCompaction | undefined {
    const prepared = this.bySession.get(session);
    if (prepared) this.bySession.delete(session);
    return prepared;
  }
}
