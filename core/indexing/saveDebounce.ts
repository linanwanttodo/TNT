/**
 * Coalesces save-triggered re-indexing per file.
 *
 * Every save used to re-index immediately, so autosave-on-delay turned a
 * typing pause into a full delete+insert round across every index, several
 * times a minute. Scheduling the same URI again within the window replaces
 * the pending run and restarts the timer; different files are independent.
 * Only the latest scheduled function runs, and it should re-read whatever
 * state (config, ignore rules, file contents) it needs at fire time.
 */
export const SAVE_REINDEX_DEBOUNCE_MS = 800;

export class SaveReindexDebouncer {
  private timers = new Map<string, ReturnType<typeof setTimeout>>();

  constructor(private readonly delayMs: number = SAVE_REINDEX_DEBOUNCE_MS) {}

  schedule(uri: string, run: () => void | Promise<void>): void {
    const existing = this.timers.get(uri);
    if (existing) {
      clearTimeout(existing);
    }
    const timer = setTimeout(() => {
      this.timers.delete(uri);
      void run();
    }, this.delayMs);
    // A pending re-index must not keep a CLI process alive on exit.
    if (typeof timer === "object" && "unref" in timer) {
      timer.unref();
    }
    this.timers.set(uri, timer);
  }

  cancel(uri: string): void {
    const existing = this.timers.get(uri);
    if (existing) {
      clearTimeout(existing);
      this.timers.delete(uri);
    }
  }

  get pendingCount(): number {
    return this.timers.size;
  }
}
