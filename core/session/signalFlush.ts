/**
 * Signal handling for the session store's deferred state.
 *
 * `exit` hooks do not fire when a signal kills the process, so deferred
 * state must flush on SIGTERM/SIGINT. The subtlety is not swallowing the
 * signal: merely registering a handler suppresses the default
 * termination, and several other handlers in this process only clean up
 * (terminal restore, telemetry flush, shutdown callbacks) without ever
 * exiting. The previous store handler re-raised only when it was the
 * sole listener, so with any cleanup-only handler present SIGTERM was
 * swallowed and the process kept running.
 *
 * Semantics here:
 * - SIGINT flushes deferred state but keeps leases and keeps this
 *   handler installed: the TUI treats the first Ctrl+C as "press again
 *   to exit", so the process may well survive it, and releasing leases
 *   (or disarming the flush) on that first press was wrong. When this
 *   is the only SIGINT listener there is no such negotiation, so it
 *   releases and re-raises, dying by the signal as it would have
 *   without us.
 * - SIGTERM always means terminate. Flush and release, then: re-raise
 *   immediately when sole listener; otherwise give the other handlers a
 *   grace period to exit on their own (the ACP supervisor's shutdown
 *   can take seconds stopping workers), after which the remaining
 *   listeners are removed and the signal re-raised so the process
 *   still dies by SIGTERM. A second SIGTERM during the grace period
 *   escalates immediately.
 */

export type FlushSignal = "SIGTERM" | "SIGINT";

/** The slice of `process` this module needs; injectable for tests. */
export interface SignalTarget {
  on(signal: FlushSignal, listener: () => void): unknown;
  removeListener(signal: FlushSignal, listener: () => void): unknown;
  removeAllListeners(signal: FlushSignal): unknown;
  listenerCount(signal: FlushSignal): number;
}

export interface SignalFlushOptions {
  /** Synchronously write out deferred state; must not throw. */
  flush: () => void;
  /** Flush and release leases; the process is going away. */
  release: () => void;
  /** How long other SIGTERM handlers get to exit before we force it. */
  sigtermGraceMs?: number;
  target?: SignalTarget;
  /** Re-raise a signal against this process once listeners are gone. */
  killSelf?: (signal: FlushSignal) => void;
}

export const DEFAULT_SIGTERM_GRACE_MS = 10_000;

export function installSignalFlush(options: SignalFlushOptions): () => void {
  const target: SignalTarget = options.target ?? process;
  const killSelf =
    options.killSelf ??
    ((signal: FlushSignal) => process.kill(process.pid, signal));
  const graceMs = options.sigtermGraceMs ?? DEFAULT_SIGTERM_GRACE_MS;

  let terminating = false;
  let graceTimer: ReturnType<typeof setTimeout> | undefined;

  const forceTerminate = () => {
    if (graceTimer) clearTimeout(graceTimer);
    graceTimer = undefined;
    target.removeAllListeners("SIGTERM");
    killSelf("SIGTERM");
  };

  const onSigterm = () => {
    if (terminating) {
      // Second SIGTERM: the sender is done waiting for grace.
      forceTerminate();
      return;
    }
    terminating = true;
    try {
      options.release();
    } catch {
      // Best effort while dying.
    }
    if (target.listenerCount("SIGTERM") <= 1) {
      target.removeListener("SIGTERM", onSigterm);
      killSelf("SIGTERM");
      return;
    }
    graceTimer = setTimeout(forceTerminate, graceMs);
    // If the event loop drains on its own the process is exiting
    // anyway; the timer only matters while something keeps it alive.
    graceTimer.unref?.();
  };

  const onSigint = () => {
    try {
      if (target.listenerCount("SIGINT") <= 1) {
        target.removeListener("SIGINT", onSigint);
        try {
          options.release();
        } finally {
          killSelf("SIGINT");
        }
      } else {
        // Another handler owns the exit decision (double Ctrl+C in the
        // TUI); flush so nothing is lost if it does exit, but keep the
        // leases and stay installed for the next press.
        options.flush();
      }
    } catch {
      // Best effort while dying.
    }
  };

  target.on("SIGTERM", onSigterm);
  target.on("SIGINT", onSigint);

  return () => {
    if (graceTimer) clearTimeout(graceTimer);
    target.removeListener("SIGTERM", onSigterm);
    target.removeListener("SIGINT", onSigint);
  };
}
