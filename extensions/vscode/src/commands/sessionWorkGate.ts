/**
 * Mutual exclusion between engine turns and compaction for one session.
 *
 * Both rewrite the stored history, and whichever saved last would
 * silently win, so a turn and a compaction must never overlap for the
 * same session (nor two compactions). The catch is *when* each side
 * registers: a turn handler first awaits config/model loading before
 * the turn object exists, and a compaction checked only for a
 * registered turn in that window saw none and started anyway (TOCTOU).
 * So registration is a synchronous acquire taken before the first
 * await, and released when the work — including its history save — is
 * done. Acquiring never waits; the caller refuses with an explanation
 * instead of queueing work the user may no longer want.
 */
export class SessionWorkGate {
  /** Turns registered (starting or running) per session. */
  private readonly turns = new Map<string, number>();
  /** Sessions with a compaction in flight. */
  private readonly compacting = new Set<string>();

  isTurnRunning(sessionId: string): boolean {
    return (this.turns.get(sessionId) ?? 0) > 0;
  }

  isCompacting(sessionId: string): boolean {
    return this.compacting.has(sessionId);
  }

  /**
   * Register a turn before any await. Returns the release function, or
   * undefined when a compaction is in flight for the session. Turns do
   * not exclude each other here (the GUI already serialises sends, and
   * the turn registry owns that policy); they only exclude compaction,
   * so overlapping turns are counted rather than boolean-flagged — one
   * finishing must not open the gate while another is still starting.
   */
  tryAcquireTurn(sessionId: string): (() => void) | undefined {
    if (this.compacting.has(sessionId)) {
      return undefined;
    }
    this.turns.set(sessionId, (this.turns.get(sessionId) ?? 0) + 1);
    let released = false;
    return () => {
      if (released) {
        return;
      }
      released = true;
      const remaining = (this.turns.get(sessionId) ?? 1) - 1;
      if (remaining > 0) {
        this.turns.set(sessionId, remaining);
      } else {
        this.turns.delete(sessionId);
      }
    };
  }

  /**
   * Register a compaction before any await. Returns the release
   * function, or undefined when a turn is registered (even one still
   * loading its config) or a compaction is already in flight.
   */
  tryAcquireCompaction(sessionId: string): (() => void) | undefined {
    if (this.compacting.has(sessionId) || this.isTurnRunning(sessionId)) {
      return undefined;
    }
    this.compacting.add(sessionId);
    let released = false;
    return () => {
      if (released) {
        return;
      }
      released = true;
      this.compacting.delete(sessionId);
    };
  }
}
