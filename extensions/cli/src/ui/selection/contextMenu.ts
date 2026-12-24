export type ContextMenuAction = "copy" | "paste" | "selectAll";

export type ContextMenuTarget = "transcript" | "composer";

export interface ContextMenuAvailability {
  hasSelection: boolean;
  targetHasText: boolean;
}

export type ContextMenuLabelKey =
  "selection.menuCopy" | "selection.menuPaste" | "selection.menuSelectAll";

export interface ContextMenuItem {
  id: ContextMenuAction;
  labelKey: ContextMenuLabelKey;
  enabled: boolean;
}

export function contextMenuItems(
  availability: ContextMenuAvailability,
): ContextMenuItem[] {
  return [
    {
      id: "copy",
      labelKey: "selection.menuCopy",
      enabled: availability.hasSelection,
    },
    { id: "paste", labelKey: "selection.menuPaste", enabled: true },
    {
      id: "selectAll",
      labelKey: "selection.menuSelectAll",
      enabled: availability.targetHasText,
    },
  ];
}

/**
 * Windows terminals and some Linux setups paste on right click; pressing the
 * menu off restores that behaviour while the app owns the mouse.
 */
export function contextMenuEnabled(
  env: NodeJS.ProcessEnv = process.env,
): boolean {
  return env.TNT_RIGHT_CLICK_MENU !== "0";
}

/** Moves the highlight inside the menu, skipping disabled entries. */
export function moveMenuIndex(
  index: number,
  delta: 1 | -1,
  items: ReadonlyArray<{ enabled: boolean }>,
): number {
  if (items.length === 0) return 0;
  let next = index;
  for (let step = 0; step < items.length; step++) {
    next = (next + delta + items.length) % items.length;
    if (items[next]?.enabled) return next;
  }
  return index;
}

export function firstEnabledIndex(
  items: ReadonlyArray<{ enabled: boolean }>,
): number {
  const index = items.findIndex((item) => item.enabled);
  return index === -1 ? 0 : index;
}

export interface ContextMenuActionHandlers {
  copy: (target: ContextMenuTarget) => void;
  paste: () => void;
  selectAll: (target: ContextMenuTarget) => void;
}

/** Route one menu entry to the surface the menu was opened over. */
export function performContextMenuAction(
  action: ContextMenuAction,
  target: ContextMenuTarget,
  handlers: ContextMenuActionHandlers,
): void {
  if (action === "copy") handlers.copy(target);
  else if (action === "paste") handlers.paste();
  else handlers.selectAll(target);
}
