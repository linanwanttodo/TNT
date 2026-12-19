/**
 * Pure state logic for the Agent window (no vscode imports, unit-tested).
 *
 * VS Code API reality check, which shapes everything here:
 * - Extensions cannot create a custom top-level window or a custom title-bar
 *   button. The closest real window is an *auxiliary window* hosting a
 *   webview panel (`workbench.action.copyEditorToNewWindow` /
 *   `moveEditorToNewWindow`), available since VS Code 1.85.
 * - Entry points are limited to contributed menus: activity bar container,
 *   `view/title`, `editor/title`, command palette and keybindings.
 * - One extension host serves every window of the same workspace, so the
 *   sidebar GUI and the Agent window GUI share one Core and one session
 *   store. To keep a single writer per session we track ownership here:
 *   whichever surface opens a session owns it, and the other surface is
 *   moved to a fresh session instead of editing the same file concurrently.
 */

export type TntSurface = "sidebar" | "agentWindow";

export type DefaultWindow = "ide" | "agent";

/** Settings key in the unified settings schema (`ui.defaultWindow`). */
export const DEFAULT_WINDOW_SETTING_KEY = "ui.defaultWindow";

/** VS Code configuration fallback used until the unified settings land. */
export const DEFAULT_WINDOW_VSCODE_CONFIG = "tnt.defaultWindow";

export function resolveDefaultWindow(value: unknown): DefaultWindow {
  return value === "agent" ? "agent" : "ide";
}

export type OpenAgentWindowAction =
  { kind: "reveal" } | { kind: "create"; sessionId: string | undefined };

export function decideOpenAgentWindow(input: {
  panelOpen: boolean;
  currentSessionId: string | undefined;
}): OpenAgentWindowAction {
  if (input.panelOpen) {
    return { kind: "reveal" };
  }
  return { kind: "create", sessionId: input.currentSessionId };
}

export type AcquireResult =
  { ok: true; transferredFrom?: TntSurface } | { ok: false; owner: TntSurface };

/**
 * Single-writer ownership for sessions shared between the IDE sidebar and
 * the Agent window. Ownership is per extension host (both surfaces live in
 * the same host), so this in-memory registry is authoritative; it does not
 * try to lock against a second VS Code window with its own extension host,
 * where the on-disk session file remains last-writer-wins (documented
 * limitation, same as before this feature).
 */
export class SessionOwnership {
  private owners = new Map<string, TntSurface>();
  /** Session each surface is currently displaying (its live writer). */
  private currentBySurface = new Map<TntSurface, string>();

  ownerOf(sessionId: string): TntSurface | undefined {
    return this.owners.get(sessionId);
  }

  currentSessionOf(surface: TntSurface): string | undefined {
    return this.currentBySurface.get(surface);
  }

  private otherSurface(surface: TntSurface): TntSurface {
    return surface === "sidebar" ? "agentWindow" : "sidebar";
  }

  private surfaceLabel(surface: TntSurface): string {
    return surface === "sidebar" ? "the IDE sidebar" : "the Agent window";
  }

  /**
   * Records that a surface loaded (is now displaying) a session. Loading
   * transfers ownership unless the other surface is currently displaying
   * the same session, in which case the load is refused so the two
   * surfaces never edit one session file concurrently.
   */
  noteLoaded(sessionId: string, surface: TntSurface): AcquireResult {
    const other = this.otherSurface(surface);
    if (this.currentBySurface.get(other) === sessionId) {
      return { ok: false, owner: other };
    }
    const previous = this.owners.get(sessionId);
    this.owners.set(sessionId, surface);
    this.currentBySurface.set(surface, sessionId);
    return previous && previous !== surface
      ? { ok: true, transferredFrom: previous }
      : { ok: true };
  }

  /**
   * The write gate every session-mutating host handler must pass
   * (history/save, agent/runTurn). Throws when the other surface is
   * currently displaying the session; otherwise claims ownership for
   * the writing surface. This is what makes the registry authoritative
   * instead of advisory.
   */
  assertCanWrite(sessionId: string, surface: TntSurface): void {
    const other = this.otherSurface(surface);
    if (this.currentBySurface.get(other) === sessionId) {
      throw new Error(
        `Session ${sessionId} is open in ${this.surfaceLabel(other)}; ` +
          `refusing to write it from ${this.surfaceLabel(surface)} ` +
          `to avoid two writers overwriting each other. Close it there ` +
          `or switch back to that surface.`,
      );
    }
    this.owners.set(sessionId, surface);
    this.currentBySurface.set(surface, sessionId);
  }

  /** Deleting a session the other surface is displaying is refused. */
  assertCanDelete(sessionId: string, surface: TntSurface): void {
    const other = this.otherSurface(surface);
    if (this.currentBySurface.get(other) === sessionId) {
      throw new Error(
        `Session ${sessionId} is open in ${this.surfaceLabel(other)}; ` +
          `refusing to delete it from ${this.surfaceLabel(surface)}.`,
      );
    }
  }

  /** Clearing all history while the other surface shows a session is refused. */
  assertCanClear(surface: TntSurface): void {
    const other = this.otherSurface(surface);
    const current = this.currentBySurface.get(other);
    if (current) {
      throw new Error(
        `Session ${current} is open in ${this.surfaceLabel(other)}; ` +
          `refusing to clear all history from ${this.surfaceLabel(surface)}.`,
      );
    }
  }

  /** Drops ownership/current tracking for a deleted session. */
  forget(sessionId: string): void {
    this.owners.delete(sessionId);
    for (const [surface, current] of this.currentBySurface) {
      if (current === sessionId) {
        this.currentBySurface.delete(surface);
      }
    }
  }

  /** Marks a surface as no longer displaying its current session
   * (e.g. the sidebar moved to a fresh session on transfer). */
  clearCurrent(surface: TntSurface): void {
    this.currentBySurface.delete(surface);
  }

  /**
   * Claim a session for a surface. With `transfer: true` (explicit user
   * action such as "open in Agent window") ownership moves; without it a
   * conflicting claim is refused so the caller can warn instead of
   * silently creating two writers.
   */
  acquire(
    sessionId: string,
    surface: TntSurface,
    opts: { transfer?: boolean } = {},
  ): AcquireResult {
    const current = this.owners.get(sessionId);
    if (!current || current === surface) {
      this.owners.set(sessionId, surface);
      this.currentBySurface.set(surface, sessionId);
      return { ok: true };
    }
    if (opts.transfer) {
      this.owners.set(sessionId, surface);
      this.currentBySurface.set(surface, sessionId);
      if (this.currentBySurface.get(current) === sessionId) {
        this.currentBySurface.delete(current);
      }
      return { ok: true, transferredFrom: current };
    }
    return { ok: false, owner: current };
  }

  release(sessionId: string, surface: TntSurface): void {
    if (this.owners.get(sessionId) === surface) {
      this.owners.delete(sessionId);
    }
    if (this.currentBySurface.get(surface) === sessionId) {
      this.currentBySurface.delete(surface);
    }
  }

  releaseAll(surface: TntSurface): string[] {
    const released: string[] = [];
    for (const [sessionId, owner] of this.owners) {
      if (owner === surface) {
        this.owners.delete(sessionId);
        released.push(sessionId);
      }
    }
    this.currentBySurface.delete(surface);
    return released;
  }
}

/**
 * Process-wide registry + which surface the shared webview protocol is
 * currently attached to. Commands (panel lifecycle) and VsCodeMessenger
 * (write gate) must agree on both, so they live here instead of in
 * commands.ts where the messenger cannot import them without a cycle.
 */
export const sessionOwnership = new SessionOwnership();

let activeSurface: TntSurface = "sidebar";

export function getActiveSurface(): TntSurface {
  return activeSurface;
}

export function setActiveSurface(surface: TntSurface): void {
  activeSurface = surface;
}

/**
 * Serializes async operations: concurrent Agent-window open/toggle
 * commands queue instead of racing past the panel-open check and
 * creating two panels (the second hijacking the shared protocol).
 */
export class SerialQueue {
  private chain: Promise<unknown> = Promise.resolve();

  run<T>(fn: () => Promise<T>): Promise<T> {
    const result = this.chain.then(fn, fn);
    this.chain = result.then(
      () => undefined,
      () => undefined,
    );
    return result;
  }
}
