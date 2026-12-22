/**
 * Stop a tool's work when the run that started it was cancelled.
 *
 * `ToolRunContext.signal` is the run's abort signal. A tool that declares
 * `interruptible: "signal"` checks it before expensive work and between
 * batches; throwing a `ToolAbortError` lets the executor mark the call as
 * cancelled instead of storing a half-finished result.
 */
export class ToolAbortError extends Error {
  constructor(reason?: unknown) {
    super(
      reason instanceof Error
        ? reason.message
        : typeof reason === "string" && reason
          ? reason
          : "Tool run aborted",
    );
    this.name = "ToolAbortError";
  }
}

export function throwIfAborted(signal: AbortSignal | undefined): void {
  if (signal?.aborted) {
    throw new ToolAbortError(signal.reason);
  }
}

/** A signal that aborts when the run aborts or the tool's own timeout fires. */
export function combineAbortSignals(
  run: AbortSignal | undefined,
  local: AbortSignal | undefined,
): AbortSignal | undefined {
  if (!run) return local;
  if (!local) return run;
  return AbortSignal.any([run, local]);
}
