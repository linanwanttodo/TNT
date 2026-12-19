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
  | { kind: "reveal" }
  | { kind: "create"; sessionId: string | undefined };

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
  | { ok: true; transferredFrom?: TntSurface }
  | { ok: false; owner: TntSurface };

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

  ownerOf(sessionId: string): TntSurface | undefined {
    return this.owners.get(sessionId);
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
      return { ok: true };
    }
    if (opts.transfer) {
      this.owners.set(sessionId, surface);
      return { ok: true, transferredFrom: current };
    }
    return { ok: false, owner: current };
  }

  release(sessionId: string, surface: TntSurface): void {
    if (this.owners.get(sessionId) === surface) {
      this.owners.delete(sessionId);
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
    return released;
  }
}
