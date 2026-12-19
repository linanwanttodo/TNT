/**
 * Guard for the permission card's number-key shortcuts (audit #16).
 *
 * The card used to listen globally and steal focus on mount, so typing
 * a digit in the composer (or anywhere) could approve a tool call —
 * including "Always". Number keys now answer only when the user is not
 * typing: focus inside the card, or no editable element focused at all.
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
