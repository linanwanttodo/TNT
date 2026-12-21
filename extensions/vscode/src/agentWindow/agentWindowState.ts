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

/** VS Code configuration fallback when no unified-settings layer sets it. */
export const DEFAULT_WINDOW_VSCODE_CONFIG = "tnt.defaultWindow";

export function resolveDefaultWindow(value: unknown): DefaultWindow {
  return value === "agent" ? "agent" : "ide";
}

/**
 * Extract `ui.defaultWindow` from one unified-settings file's text.
 * Accepts the nested form (`{"ui": {"defaultWindow": "agent"}}`) and
 * the flat dotted key. Returns undefined for missing/malformed files so
 * a broken settings file never blocks activation.
 */
export function defaultWindowFromSettingsText(
  text: string | undefined,
): DefaultWindow | undefined {
  if (!text) {
    return undefined;
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(text);
  } catch {
    return undefined;
  }
  if (typeof parsed !== "object" || parsed === null) {
    return undefined;
  }
  const record = parsed as Record<string, unknown>;
  const ui =
    typeof record.ui === "object" && record.ui !== null
      ? (record.ui as Record<string, unknown>)
      : undefined;
  const value = ui?.defaultWindow ?? record[DEFAULT_WINDOW_SETTING_KEY];
  return value === "agent" || value === "ide" ? value : undefined;
}

/**
 * Resolve the default window from unified-settings layers (given
 * lowest precedence first: user, project, local) with the VS Code
 * configuration as fallback for installs that only set that.
 */
export function resolveDefaultWindowFromLayers(
  layerTextsLowToHigh: (string | undefined)[],
  vscodeConfigValue: unknown,
): DefaultWindow {
  for (let i = layerTextsLowToHigh.length - 1; i >= 0; i--) {
    const fromLayer = defaultWindowFromSettingsText(layerTextsLowToHigh[i]);
    if (fromLayer) {
      return fromLayer;
    }
  }
  return resolveDefaultWindow(vscodeConfigValue);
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
 * Handle for an optimistic display-load claim. The claim is taken before
 * the session file is read (so a concurrent load on the other surface is
 * refused), but if the read fails the caller must `rollback()` so a
 * nonexistent session does not stay registered as the surface's current
 * session (a "ghost" that then blocks the other surface and clear-all).
 */
export type LoadClaim =
  | { ok: true; transferredFrom?: TntSurface; rollback: () => void }
  | { ok: false; owner: TntSurface };

/**
 * Single-writer ownership for sessions shared between the IDE sidebar and
 * the Agent window. Ownership here is per extension host (both surfaces
 * live in the same host); a second VS Code window has its own host and
 * its own registry, so VsCodeMessenger additionally requires the
 * on-disk session lease (core/util/sessionLease) before displaying or
 * writing a session. This registry arbitrates surfaces within the
 * host, the lease arbitrates hosts.
 */
export class SessionOwnership {
  private owners = new Map<string, TntSurface>();
  /**
   * Session each surface is currently *displaying*. This is deliberately
   * narrow: it is only set by display actions (a display-purpose
   * history/load, an explicit acquire/transfer, runTurn/compact on the
   * displayed session) — never by a write. A write such as renaming a
   * different session from the history list (fetch + save) must not
   * hijack "current", or the surface would suddenly count as displaying
   * a session it never opened and block the other surface from it.
   */
  private currentBySurface = new Map<TntSurface, string>();
  /**
   * Sessions a surface may still hold a stale in-memory copy of because
   * the session was transferred away from it while it was displaying it
   * (or it was moved to a fresh session). Its GUI state was not
   * necessarily updated — e.g. the sidebar keeps showing the session
   * after the Agent panel that took it over closes — so writes from
   * that copy would silently overwrite the other surface's newer
   * version. Writes are refused until the surface display-loads the
   * session again (which replaces its copy with the on-disk one).
   */
  private staleBySurface = new Map<TntSurface, Set<string>>();

  ownerOf(sessionId: string): TntSurface | undefined {
    return this.owners.get(sessionId);
  }

  currentSessionOf(surface: TntSurface): string | undefined {
    return this.currentBySurface.get(surface);
  }

  isStale(sessionId: string, surface: TntSurface): boolean {
    return this.staleBySurface.get(surface)?.has(sessionId) ?? false;
  }

  private markStale(sessionId: string, surface: TntSurface): void {
    let stale = this.staleBySurface.get(surface);
    if (!stale) {
      stale = new Set();
      this.staleBySurface.set(surface, stale);
    }
    stale.add(sessionId);
  }

  private clearStale(sessionId: string, surface: TntSurface): void {
    this.staleBySurface.get(surface)?.delete(sessionId);
  }

  private otherSurface(surface: TntSurface): TntSurface {
    return surface === "sidebar" ? "agentWindow" : "sidebar";
  }

  private surfaceLabel(surface: TntSurface): string {
    return surface === "sidebar" ? "the IDE sidebar" : "the Agent window";
  }

  /**
   * Optimistically records that a surface is loading a session to
   * display it. Loading transfers ownership unless the other surface is
   * currently displaying the same session, in which case the load is
   * refused so the two surfaces never edit one session file
   * concurrently. If reading the session then fails, the caller must
   * invoke `rollback()` on the returned claim: otherwise the failed
   * load leaves a ghost current session that blocks the other surface
   * (and clear-all) for a session nobody is displaying.
   */
  beginLoad(sessionId: string, surface: TntSurface): LoadClaim {
    const other = this.otherSurface(surface);
    if (this.currentBySurface.get(other) === sessionId) {
      return { ok: false, owner: other };
    }
    const previousOwner = this.owners.get(sessionId);
    const previousCurrent = this.currentBySurface.get(surface);
    const wasStale = this.isStale(sessionId, surface);
    this.owners.set(sessionId, surface);
    this.currentBySurface.set(surface, sessionId);
    // Displaying the session replaces any stale copy with the on-disk
    // one, so the surface may write it again.
    this.clearStale(sessionId, surface);
    const rollback = () => {
      // Only undo our own claim: if a newer load/acquire has since
      // moved this surface (or the session) elsewhere, leave it alone.
      if (this.currentBySurface.get(surface) === sessionId) {
        if (previousCurrent === undefined) {
          this.currentBySurface.delete(surface);
        } else {
          this.currentBySurface.set(surface, previousCurrent);
        }
      }
      if (this.owners.get(sessionId) === surface) {
        if (previousOwner === undefined) {
          this.owners.delete(sessionId);
        } else {
          this.owners.set(sessionId, previousOwner);
        }
      }
      if (wasStale && this.currentBySurface.get(surface) !== sessionId) {
        this.markStale(sessionId, surface);
      }
    };
    return previousOwner && previousOwner !== surface
      ? { ok: true, transferredFrom: previousOwner, rollback }
      : { ok: true, rollback };
  }

  /**
   * Records a completed display load. Prefer `beginLoad` when the read
   * can still fail; this is for callers that already have the session.
   */
  noteLoaded(sessionId: string, surface: TntSurface): AcquireResult {
    const claim = this.beginLoad(sessionId, surface);
    if (!claim.ok) {
      return claim;
    }
    return claim.transferredFrom
      ? { ok: true, transferredFrom: claim.transferredFrom }
      : { ok: true };
  }

  /**
   * Records that a surface is displaying a session it did not load
   * through history/load — a fresh session on its first runTurn, or a
   * compact of the displayed session. Establishes current/ownership so
   * the other surface cannot load the same session concurrently.
   * Callers must pass `assertCanWrite` first.
   */
  noteDisplayed(sessionId: string, surface: TntSurface): void {
    this.owners.set(sessionId, surface);
    this.currentBySurface.set(surface, sessionId);
    this.clearStale(sessionId, surface);
  }

  /**
   * The write gate every session-mutating host handler must pass
   * (history/save, agent/runTurn, conversation/compact). Pure
   * validation: it never changes current/ownership, because writes
   * also happen for sessions the surface is not displaying (renaming
   * another session from the history list, background-saving the
   * previous session after switching) and those must not hijack
   * "current". Throws when the other surface is currently displaying
   * the session, or when this surface only holds a stale copy of it
   * (transferred away earlier; see `staleBySurface`).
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
    if (this.isStale(sessionId, surface)) {
      throw new Error(
        `Session ${sessionId} was moved to ${this.surfaceLabel(other)} ` +
          `and may have changed there; refusing to overwrite it from ` +
          `${this.surfaceLabel(surface)}'s stale copy. Reopen the ` +
          `session here to load the latest version first.`,
      );
    }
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

  /** Drops ownership/current/stale tracking for a deleted session. */
  forget(sessionId: string): void {
    this.owners.delete(sessionId);
    for (const [surface, current] of this.currentBySurface) {
      if (current === sessionId) {
        this.currentBySurface.delete(surface);
      }
    }
    for (const stale of this.staleBySurface.values()) {
      stale.delete(sessionId);
    }
  }

  /**
   * Marks a surface as no longer displaying its current session (e.g.
   * the sidebar is moved to a fresh session when the Agent window
   * opens). The surface's GUI may still hold its copy of that session
   * if the move does not land, so the session is marked stale for it:
   * after the other surface edits and closes, this surface cannot
   * silently overwrite the newer version from its old copy.
   */
  clearCurrent(surface: TntSurface): void {
    const current = this.currentBySurface.get(surface);
    if (current !== undefined) {
      this.markStale(current, surface);
    }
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
      this.clearStale(sessionId, surface);
      return { ok: true };
    }
    if (opts.transfer) {
      this.owners.set(sessionId, surface);
      this.currentBySurface.set(surface, sessionId);
      this.clearStale(sessionId, surface);
      if (this.currentBySurface.get(current) === sessionId) {
        this.currentBySurface.delete(current);
        // The previous surface was displaying it and may keep its
        // in-memory copy; block writes from that stale copy until it
        // reloads the session (see `staleBySurface`).
        this.markStale(sessionId, current);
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
      this.markStale(sessionId, surface);
    }
  }

  /**
   * Frees every session of a closing surface. The surface itself is
   * gone (its GUI copy with it), so its stale marks are dropped too;
   * the *other* surface's stale marks stay — that is what stops a
   * stale sidebar from overwriting what the closing panel wrote.
   */
  releaseAll(surface: TntSurface): string[] {
    const released: string[] = [];
    for (const [sessionId, owner] of this.owners) {
      if (owner === surface) {
        this.owners.delete(sessionId);
        released.push(sessionId);
      }
    }
    this.currentBySurface.delete(surface);
    this.staleBySurface.delete(surface);
    return released;
  }
}

/**
 * Process-wide registry + which surface the shared webview protocol is
 * currently attached to. Commands (panel lifecycle) and the webview
 * provider must agree on both, so they live here instead of in
 * commands.ts where they cannot import them without a cycle.
 *
 * `activeSurface` is only the protocol-attachment hint (which webview
 * may attach, panel lifecycle). Write gates must not attribute a
 * message by it: the webview protocol stamps each message with its
 * actual sending surface, and VsCodeMessenger gates on that stamp.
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
