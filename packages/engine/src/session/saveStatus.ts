/**
 * The last session-save failure, shared by the surfaces that have to show it.
 *
 * A save used to fail into the log only: the TUI kept accepting turns and a
 * headless run exited 0, so a full disk or a read-only home lost the transcript
 * without telling anyone. `saveSession` records the failure here; the TUI footer
 * subscribes to it and the headless runner checks it before exiting.
 */
export interface SessionSaveFailure {
  message: string;
  code?: string;
}

export type SaveSessionResult =
  | { ok: true; skipped: "no-session" | "empty" | null }
  | { ok: false; error: Error; attempts: number };

let lastFailure: SessionSaveFailure | null = null;
const listeners = new Set<() => void>();

function notify(): void {
  for (const listener of listeners) {
    try {
      listener();
    } catch {
      // A broken listener must not hide the save failure from the others.
    }
  }
}

export function getLastSessionSaveFailure(): SessionSaveFailure | null {
  return lastFailure;
}

export function recordSessionSaveFailure(error: unknown): void {
  const normalized = error instanceof Error ? error : new Error(String(error));
  lastFailure = {
    message: normalized.message,
    ...(typeof (normalized as NodeJS.ErrnoException).code === "string"
      ? { code: (normalized as NodeJS.ErrnoException).code }
      : {}),
  };
  notify();
}

export function clearLastSessionSaveFailure(): void {
  if (lastFailure === null) return;
  lastFailure = null;
  notify();
}

export function subscribeSessionSaveStatus(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}
