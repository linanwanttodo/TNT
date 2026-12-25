import type { ToolRunContext } from "./types.js";

import { engineServices } from "../engine/context.js";

/**
 * How often the running output is republished while a tool is still working.
 */
const LIVE_OUTPUT_INTERVAL_MS = 100;

/** Upper bound on the live text; older characters are dropped first. */
export const MAX_LIVE_OUTPUT_CHARS = 200_000;

function capText(text: string): string {
  return text.length > MAX_LIVE_OUTPUT_CHARS
    ? text.slice(text.length - MAX_LIVE_OUTPUT_CHARS)
    : text;
}

/**
 * Publishes a tool's output while the tool is still running.
 *
 * A command that takes a minute used to show nothing until it finished, so
 * the surface could not tell a slow command from a stuck one. Republishing
 * on every chunk would re-render the whole transcript for a command that
 * prints thousands of lines, so the text is republished on a timer instead.
 */
export class LiveToolOutput {
  private text = "";
  private dirty = false;
  private timer: NodeJS.Timeout | undefined;
  private lastPublish = 0;

  constructor(private readonly context?: ToolRunContext) {}

  /** Adds to the end of the published text. */
  append(chunk: string): void {
    if (!chunk) return;
    this.text = capText(this.text + chunk);
    this.markDirty();
  }

  /** Replaces the published text. */
  replace(text: string): void {
    this.text = capText(text);
    this.markDirty();
  }

  /** Publishes the text now, if it changed since the last publish. */
  flush(): void {
    this.clearTimer();
    if (!this.dirty) return;
    this.dirty = false;
    this.lastPublish = Date.now();
    this.publish();
  }

  /** Drops the pending publish without sending it. */
  dispose(): void {
    this.clearTimer();
  }

  private markDirty(): void {
    this.dirty = true;
    if (!this.context?.toolCallId) return;
    if (Date.now() - this.lastPublish >= LIVE_OUTPUT_INTERVAL_MS) {
      this.flush();
      return;
    }
    if (!this.timer) {
      this.timer = setTimeout(() => {
        this.timer = undefined;
        this.flush();
      }, LIVE_OUTPUT_INTERVAL_MS);
      this.timer.unref();
    }
  }

  private clearTimer(): void {
    if (!this.timer) return;
    clearTimeout(this.timer);
    this.timer = undefined;
  }

  private publish(): void {
    const toolCallId = this.context?.toolCallId;
    if (!toolCallId) return;
    try {
      engineServices().chatHistory.addToolResult(
        toolCallId,
        this.text,
        "calling",
      );
    } catch {
      // The live text is an extra; the tool's own result still arrives.
    }
  }
}
