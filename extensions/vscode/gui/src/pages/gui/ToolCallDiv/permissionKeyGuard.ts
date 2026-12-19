/**
 * Guard for the permission card's number-key shortcuts (audit #16).
 *
 * The card used to listen globally and steal focus on mount, so typing
 * a digit in the composer (or anywhere) could approve a tool call —
 * including "Always". Number keys now answer only when the user is not
 * typing: focus inside the card, or no editable element focused at all.
 *
 * With several cards mounted at once, every card's document listener
 * used to fire on one keypress, approving all of them with a single
 * digit (audit round2). Cards register here on mount; a keypress is
 * answered by exactly one card — the one containing focus, or failing
 * that the most recently mounted (current) card.
 */

export interface PermissionKeyEventLike {
  key: string;
  metaKey?: boolean;
  ctrlKey?: boolean;
  altKey?: boolean;
  repeat?: boolean;
  target?: unknown;
}

interface ElementLike {
  tagName?: string;
  isContentEditable?: boolean;
  dataset?: Record<string, string | undefined>;
  getAttribute?: (name: string) => string | null;
  closest?: (selector: string) => unknown;
}

function asElement(value: unknown): ElementLike | null {
  if (!value || typeof value !== "object") return null;
  return value as ElementLike;
}

export function isEditableElement(value: unknown): boolean {
  const element = asElement(value);
  if (!element) return false;
  const tag = element.tagName?.toUpperCase();
  if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") {
    return true;
  }
  if (element.isContentEditable) return true;
  // Rich-text composers: the event target may be a child node of the
  // contenteditable root.
  try {
    return Boolean(
      element.closest?.(
        '[contenteditable="true"], [contenteditable=""], input, textarea, select',
      ),
    );
  } catch {
    return false;
  }
}

/**
 * Index (0-4) of the permission action a keydown should trigger, or -1
 * to ignore the key. `activeElement` is document.activeElement. Focus
 * inside the card and focus on any non-editable element both count as
 * "not typing"; an editable target/active element always wins.
 */
export function permissionActionIndexForKey(
  event: PermissionKeyEventLike,
  activeElement: unknown,
): number {
  if (event.metaKey || event.ctrlKey || event.altKey || event.repeat) {
    return -1;
  }
  const index = ["1", "2", "3", "4", "5"].indexOf(event.key);
  if (index < 0) return -1;
  // Typing somewhere editable: digits are text, never an approval.
  if (isEditableElement(event.target)) return -1;
  if (isEditableElement(activeElement)) return -1;
  return index;
}

/** Mount order of live permission cards; the last entry is current. */
const mountedCards: string[] = [];
/** Mount count per card id (the same card can render in two places). */
const mountedCounts = new Map<string, number>();

/**
 * Register a mounted permission card; returns the unregister function
 * for unmount. Re-registering an id makes it the current card.
 */
export function registerPermissionCard(cardId: string): () => void {
  mountedCounts.set(cardId, (mountedCounts.get(cardId) ?? 0) + 1);
  const existing = mountedCards.indexOf(cardId);
  if (existing >= 0) mountedCards.splice(existing, 1);
  mountedCards.push(cardId);
  let released = false;
  return () => {
    if (released) return;
    released = true;
    const count = (mountedCounts.get(cardId) ?? 1) - 1;
    if (count > 0) {
      mountedCounts.set(cardId, count);
      return;
    }
    mountedCounts.delete(cardId);
    const at = mountedCards.indexOf(cardId);
    if (at >= 0) mountedCards.splice(at, 1);
  };
}

/** Id of the card containing `activeElement`, if focus is inside one. */
function focusedCardId(activeElement: unknown): string | null {
  const element = asElement(activeElement);
  if (!element?.closest) return null;
  try {
    const card = asElement(element.closest("[data-permission-card-id]"));
    if (!card) return null;
    return (
      card.dataset?.permissionCardId ??
      card.getAttribute?.("data-permission-card-id") ??
      null
    );
  } catch {
    return null;
  }
}

/**
 * Like permissionActionIndexForKey, but scoped to one card: with
 * several cards mounted, only the focused card — or, when focus is in
 * no card, the most recently mounted one — answers a digit. Every
 * other card gets -1, so one keypress can never approve them all.
 */
export function permissionActionIndexForCard(
  cardId: string,
  event: PermissionKeyEventLike,
  activeElement: unknown,
): number {
  const index = permissionActionIndexForKey(event, activeElement);
  if (index < 0) return -1;
  if (!mountedCards.includes(cardId)) return -1;
  const focused = focusedCardId(activeElement);
  if (focused !== null) {
    return focused === cardId ? index : -1;
  }
  return mountedCards[mountedCards.length - 1] === cardId ? index : -1;
}
