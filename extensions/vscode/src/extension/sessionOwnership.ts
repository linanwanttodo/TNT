/**
 * Tracks the session the IDE sidebar is currently displaying.
 *
 * The extension host shares one sessions directory with other VS Code
 * windows and may still be saving a session after the sidebar switched
 * away; this registry feeds lease reconciliation and the stale-save
 * guard. With a single local surface, a display load is always accepted;
 * `rollback()` clears a claim whose load failed so it cannot leave a
 * ghost current session behind.
 */
export type LoadClaim = { rollback: () => void };

export class SessionOwnership {
  private current: string | undefined;

  currentSessionOf(): string | undefined {
    return this.current;
  }

  beginLoad(sessionId: string): LoadClaim {
    const previous = this.current;
    this.current = sessionId;
    return {
      rollback: () => {
        if (this.current === sessionId) {
          this.current = previous;
        }
      },
    };
  }

  /** Records a session the sidebar displays without a history/load. */
  noteDisplayed(sessionId: string): void {
    this.current = sessionId;
  }

  forget(sessionId: string): void {
    if (this.current === sessionId) {
      this.current = undefined;
    }
  }

  clearCurrent(): void {
    this.current = undefined;
  }

  releaseAll(): void {
    this.current = undefined;
  }
}

export const sessionOwnership = new SessionOwnership();
