/**
 * One in-flight engine operation (a turn, or a manual compaction) per
 * session, registered the moment the request arrives - before the host has
 * loaded config or built the engine.
 *
 * The registration order is the whole point. A stop pressed while config is
 * still loading used to find no turn in the map and evaporate; now it lands
 * on the pending entry as an interrupt intent, and the operation either
 * never starts or is interrupted the moment its handle exists. A second
 * operation for the same session is refused instead of overwriting the
 * first one's handle, which would have orphaned a running turn no stop
 * could reach.
 *
 * An interrupt for a session with no entry is dropped, not remembered: the
 * webview sends one on load to clear stale state, and a remembered intent
 * would kill the next legitimate turn for that session.
 */
export interface EngineOperationClaim<T> {
  readonly sessionId: string;
  /** True once a stop has been requested for this operation. */
  readonly interruptRequested: boolean;
  /**
   * Hands the registry the running operation. If a stop already landed on
   * the pending entry, `interrupt` fires immediately, before this returns.
   */
  attach(operation: T, interrupt: () => void): void;
  /** The attached operation, once there is one. */
  operation(): T | undefined;
}

interface Entry<T> {
  interruptRequested: boolean;
  operation?: T;
  interrupt?: () => void;
}

export class EngineTurnRegistry<T> {
  private readonly entries = new Map<string, Entry<T>>();
  private readonly claimEntries = new WeakMap<
    EngineOperationClaim<T>,
    Entry<T>
  >();

  /**
   * Claims the session for one operation, synchronously. Returns undefined
   * when an operation is already pending or running for the session; the
   * existing entry keeps its handle either way.
   */
  begin(sessionId: string): EngineOperationClaim<T> | undefined {
    if (this.entries.has(sessionId)) {
      return undefined;
    }
    const entry: Entry<T> = { interruptRequested: false };
    this.entries.set(sessionId, entry);
    const claim: EngineOperationClaim<T> = {
      sessionId,
      get interruptRequested() {
        return entry.interruptRequested;
      },
      attach: (operation, interrupt) => {
        entry.operation = operation;
        entry.interrupt = interrupt;
        if (entry.interruptRequested) {
          interrupt();
        }
      },
      operation: () => entry.operation,
    };
    this.claimEntries.set(claim, entry);
    return claim;
  }

  /**
   * Stops the session's operation: a pending one records the intent, a
   * running one is interrupted now. Repeat stops keep firing - the first
   * abort may not have unwound the engine yet, and the user's second press
   * must not be swallowed. Returns false when nothing is registered.
   */
  interrupt(sessionId: string): boolean {
    const entry = this.entries.get(sessionId);
    if (!entry) {
      return false;
    }
    entry.interruptRequested = true;
    entry.interrupt?.();
    return true;
  }

  /** The running operation for a session, for permission responses. */
  operationFor(sessionId: string): T | undefined {
    return this.entries.get(sessionId)?.operation;
  }

  /** Whether an operation is pending or running for the session. */
  has(sessionId: string): boolean {
    return this.entries.has(sessionId);
  }

  /** Session ids with a pending or running operation. */
  keys(): IterableIterator<string> {
    return this.entries.keys();
  }

  /**
   * Releases the session, but only for the claim that owns it: a late
   * settle from an earlier operation must not evict a newer claim.
   */
  finish(claim: EngineOperationClaim<T>): void {
    if (this.entries.get(claim.sessionId) === this.claimEntries.get(claim)) {
      this.entries.delete(claim.sessionId);
    }
  }
}
