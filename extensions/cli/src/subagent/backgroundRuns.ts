/**
 * Session-level registry of background subagent runs.
 *
 * A background run deliberately does not follow the dispatching turn's abort
 * signal: it is meant to outlive that turn, so linking it to the turn made a
 * same-turn stop kill work the user asked to run in the background, while a
 * run dispatched in an earlier turn could not be stopped at all because the
 * next turn's signal was a different object. The registry is the middle
 * ground: runs register here under their parent session when dispatched, and
 * an explicit stop entry point (the turn runner's requestStop, the TUI
 * interrupt, a host's pause) calls stopAllBackgroundSubagents for the
 * session. Nothing else ends a registered run except its own completion or
 * a per-run stop.
 *
 * This module imports nothing so stop entry points can reach it without
 * pulling the executor (and everything it drags in) into their load graph.
 */

interface BackgroundRunEntry {
  parentSessionId: string;
  /** Stops the run; false when it had already reached a terminal state. */
  stop: () => boolean;
}

const entries = new Map<string, BackgroundRunEntry>();

export function registerBackgroundSubagentRun(
  runId: string,
  parentSessionId: string,
  stop: () => boolean,
): void {
  entries.set(runId, { parentSessionId, stop });
}

export function unregisterBackgroundSubagentRun(runId: string): void {
  entries.delete(runId);
}

/** How many background runs a session (or the whole process) still holds. */
export function backgroundSubagentRunCount(parentSessionId?: string): number {
  if (parentSessionId === undefined) {
    return entries.size;
  }
  let count = 0;
  for (const entry of entries.values()) {
    if (entry.parentSessionId === parentSessionId) {
      count += 1;
    }
  }
  return count;
}

/**
 * Stops every background run of one session, across however many turns ago
 * each was dispatched. Without a session id it stops every registered run,
 * which is the single-session process case; a host serving several sessions
 * passes the session it is stopping. Returns how many runs were stopped.
 */
export function stopAllBackgroundSubagents(parentSessionId?: string): number {
  let stopped = 0;
  for (const [runId, entry] of [...entries]) {
    if (
      parentSessionId !== undefined &&
      entry.parentSessionId !== parentSessionId
    ) {
      continue;
    }
    // Removed either way: a run that reports itself already terminal is
    // done being stoppable, and keeping it would leak one entry per run.
    entries.delete(runId);
    if (entry.stop()) {
      stopped += 1;
    }
  }
  return stopped;
}

/** Test seam: forget every registered run, so cases cannot leak into each other. */
export function clearBackgroundSubagentRegistry(): void {
  entries.clear();
}
