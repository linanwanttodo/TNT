/**
 * The last session-save failure, shared by the surfaces that have to show it.
 *
 * `saveSession` records a failed write here so the TUI can surface it and a
 * headless run can check it before exiting instead of losing the transcript
 * silently.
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
