import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type RefObject,
} from "react";

import type { ScrollViewMetrics } from "../components/ScrollView.js";
import { KeypressPriority } from "../contexts/KeypressContext.js";
import { getComposerSelectionChannel } from "../selection/composerChannel.js";
import {
  type ContextMenuAction,
  type ContextMenuItem,
  type ContextMenuTarget,
  contextMenuEnabled,
  contextMenuItems,
  firstEnabledIndex,
  moveMenuIndex,
  performContextMenuAction,
} from "../selection/contextMenu.js";
import { setTerminalFocused } from "../selection/highlight.js";
import type { TranscriptGeometry } from "../selection/inkSelection.js";
import { dispatchClick } from "../utils/clickRegions.js";
import type { MouseEvent } from "../utils/mouse.js";
import { WheelFrameBatch } from "../utils/wheelFrameBatch.js";
import { WheelScrollAccelerator } from "../utils/wheelScroll.js";

import { useLayoutRevision } from "./layoutDirty.js";
import { useKeypress, type Key } from "./useKeypress.js";
import { useMouseEvents } from "./useMouseEvents.js";
import {
  useTranscriptSelection,
  type TranscriptSelection,
} from "./useTranscriptSelection.js";

interface ChatViewportOptions {
  /** Only the chat screen owns the mouse wheel and the scroll keys. */
  isActive: boolean;
  /** One line of feedback for a copy, shown above the composer. */
  onStatusMessage?: (message: string) => void;
}

interface ViewportState {
  contentHeight: number;
  viewportHeight: number;
  /** Rows hidden above the window; ignored while following the tail. */
  scrollTop: number;
  following: boolean;
}

export interface ContextMenuState {
  row: number;
  col: number;
  items: ContextMenuItem[];
  selectedIndex: number;
}

interface OpenContextMenu {
  row: number;
  col: number;
  target: ContextMenuTarget;
  selectedIndex: number;
}

export interface ChatViewport {
  /** Rows hidden above the window, already clamped to the content. */
  scrollTop: number;
  /** True while the window is at the live tail. */
  following: boolean;
  maxScrollTop: number;
  viewportHeight: number;
  contentHeight: number;
  /** Whether the terminal is reporting mouse events to the app. */
  mouseCapture: boolean;
  /** Drag and keyboard selection over the transcript. */
  selection: TranscriptSelection;
  /** Right-click menu for the transcript and the composer, when open. */
  contextMenu: ContextMenuState | null;
  runContextMenuAction: (action: ContextMenuAction) => void;
  /**
   * Where the transcript publishes its layout for hit testing. Owned here
   * because both the drag and the component that draws the rows need it.
   */
  geometry: RefObject<TranscriptGeometry | null>;
  onMetrics: (metrics: ScrollViewMetrics) => void;
  scrollBy: (rows: number) => void;
  scrollTo: (row: number) => void;
  jumpToBottom: () => void;
  /**
   * Compensates for a measured height replacing an estimate above the window,
   * so the rows on screen do not move. Not used while following the tail: the
   * offset there is derived from the new content height anyway.
   */
  onContentShift: (rows: number) => void;
}

const INITIAL_STATE: ViewportState = {
  contentHeight: 0,
  viewportHeight: 0,
  scrollTop: 0,
  following: true,
};

function maxScrollTopOf(state: ViewportState): number {
  return Math.max(0, state.contentHeight - state.viewportHeight);
}

/**
 * The transcript's scroll state.
 *
 * The offset is measured in terminal rows from the top of the transcript, not
 * in messages. Layout reports the real content height, the viewport clamps
 * the offset to it, and a view that is at the end keeps following new rows.
 * Whole-message stepping cannot be correct because a single answer can be
 * taller than the screen.
 */
export function useChatViewport({
  isActive,
  onStatusMessage,
}: ChatViewportOptions): ChatViewport {
  const [state, setState] = useState<ViewportState>(INITIAL_STATE);
  const geometry = useRef<TranscriptGeometry | null>(null);
  // The mouse belongs to the app by default: the wheel scrolls the
  // transcript viewport and a click expands a folded thought or places the
  // caret. Ctrl+T lends it back to the terminal for native drag-select;
  // TNT_ENABLE_MOUSE=0 starts with the terminal owning it.
  const [mouseCapture, setMouseCapture] = useState(
    process.env.TNT_ENABLE_MOUSE !== "0",
  );
  // A nested panel can change height without rendering this hook; the returned
  // revision is unused on purpose - its re-render is what lets ScrollView
  // measure the layout that was just committed.
  useLayoutRevision();
  const wheelRef = useRef<WheelScrollAccelerator | null>(null);
  wheelRef.current ??= new WheelScrollAccelerator("auto");
  const [contextMenu, setContextMenu] = useState<OpenContextMenu | null>(null);
  const contextMenuRef = useRef<OpenContextMenu | null>(null);
  const [, setFocusRevision] = useState(0);

  const onMetrics = useCallback((metrics: ScrollViewMetrics) => {
    setState((previous) => {
      if (
        previous.contentHeight === metrics.contentHeight &&
        previous.viewportHeight === metrics.viewportHeight
      ) {
        return previous;
      }

      return {
        ...previous,
        contentHeight: metrics.contentHeight,
        viewportHeight: metrics.viewportHeight,
      };
    });
  }, []);

  const scrollTo = useCallback((row: number) => {
    if (!Number.isFinite(row)) return;

    setState((previous) => {
      const maxScrollTop = maxScrollTopOf(previous);
      const next = Math.round(Math.max(0, Math.min(maxScrollTop, row)));
      const following = next >= maxScrollTop;

      if (previous.scrollTop === next && previous.following === following) {
        return previous;
      }

      return { ...previous, scrollTop: next, following };
    });
  }, []);

  const scrollBy = useCallback((rows: number) => {
    if (!Number.isFinite(rows) || rows === 0) return;

    setState((previous) => {
      const maxScrollTop = maxScrollTopOf(previous);
      // A following view starts from the tail, so the end of the content is
      // the origin of the first wheel notch.
      const start = previous.following
        ? maxScrollTop
        : Math.min(previous.scrollTop, maxScrollTop);
      const next = Math.round(
        Math.max(0, Math.min(maxScrollTop, start + rows)),
      );
      const following = next >= maxScrollTop;

      if (previous.scrollTop === next && previous.following === following) {
        return previous;
      }

      return { ...previous, scrollTop: next, following };
    });
  }, []);

  const onContentShift = useCallback((rows: number) => {
    if (!Number.isFinite(rows) || rows === 0) return;

    setState((previous) => {
      if (previous.following) return previous;
      const maxScrollTop = maxScrollTopOf(previous);
      const next = Math.round(
        Math.max(0, Math.min(maxScrollTop, previous.scrollTop + rows)),
      );
      if (next === previous.scrollTop) return previous;
      return { ...previous, scrollTop: next };
    });
  }, []);

  const jumpToBottom = useCallback(() => {
    setState((previous) => {
      const maxScrollTop = maxScrollTopOf(previous);
      if (previous.following && previous.scrollTop === maxScrollTop) {
        return previous;
      }

      return { ...previous, scrollTop: maxScrollTop, following: true };
    });
  }, []);

  const visibleScrollTop = state.following
    ? maxScrollTopOf(state)
    : Math.min(state.scrollTop, maxScrollTopOf(state));

  const page = Math.max(1, state.viewportHeight - 1);

  const selection = useTranscriptSelection({
    isActive,
    geometry: () => geometry.current,
    contentHeight: state.contentHeight,
    scrollTop: visibleScrollTop,
    scrollBy,
    onClick: dispatchClick,
    onStatusMessage,
  });

  const itemsForMenu = useCallback(
    (menu: OpenContextMenu): ContextMenuItem[] => {
      const composer = getComposerSelectionChannel();
      return contextMenuItems({
        hasSelection:
          menu.target === "composer"
            ? !!composer?.hasSelection()
            : selection.hasSelection,
        targetHasText:
          menu.target === "composer"
            ? !!composer?.hasText()
            : state.contentHeight > 0,
      });
    },
    [selection.hasSelection, state.contentHeight],
  );

  const closeContextMenu = useCallback(() => {
    contextMenuRef.current = null;
    setContextMenu(null);
  }, []);

  const openContextMenu = useCallback(
    (target: ContextMenuTarget, row: number, col: number) => {
      const menu: OpenContextMenu = { row, col, target, selectedIndex: 0 };
      const items = itemsForMenu(menu);
      menu.selectedIndex = firstEnabledIndex(items);
      contextMenuRef.current = menu;
      setContextMenu(menu);
    },
    [itemsForMenu],
  );

  const runContextMenuAction = useCallback(
    (action: ContextMenuAction) => {
      const menu = contextMenuRef.current;
      if (!menu) return;
      const composer = getComposerSelectionChannel();
      performContextMenuAction(action, menu.target, {
        copy: (target) => {
          if (target === "composer") composer?.copySelection();
          else selection.copySelection();
        },
        paste: () => composer?.pasteClipboard(),
        selectAll: (target) => {
          if (target === "composer") composer?.selectAll();
          else selection.selectAll();
        },
      });
      closeContextMenu();
    },
    [closeContextMenu, selection],
  );

  // Wheel events arrive in bursts faster than a frame; the batch applies one
  // net delta per frame instead of one render per notch.
  const wheelBatchRef = useRef<WheelFrameBatch | null>(null);
  wheelBatchRef.current ??= new WheelFrameBatch(scrollBy);
  useEffect(() => () => wheelBatchRef.current?.dispose(), []);

  const handleKeypress = useCallback(
    (key: Key): boolean | undefined => {
      const openMenu = contextMenuRef.current;
      if (openMenu) {
        if (key.name === "escape") {
          closeContextMenu();
          return true;
        }
        if (key.name === "up" || key.name === "down") {
          const items = itemsForMenu(openMenu);
          const next: OpenContextMenu = {
            ...openMenu,
            selectedIndex: moveMenuIndex(
              openMenu.selectedIndex,
              key.name === "down" ? 1 : -1,
              items,
            ),
          };
          contextMenuRef.current = next;
          setContextMenu(next);
          return true;
        }
        if (key.name === "enter") {
          const item = itemsForMenu(openMenu)[openMenu.selectedIndex];
          if (item?.enabled) {
            runContextMenuAction(item.id);
            return true;
          }
        }
        closeContextMenu();
        return false;
      }
      const composer = getComposerSelectionChannel();
      if (composer?.hasSelection()) {
        if (key.name === "escape") {
          composer.clearSelection();
          return true;
        }
        if (key.ctrl && key.shift && key.name === "c") {
          composer.copySelection();
          return true;
        }
        if (key.ctrl && key.shift && key.name === "a") {
          composer.selectAll();
          return true;
        }
        if (key.insertable) composer.clearSelection();
      }
      // Selection keys come first: while a range is highlighted, Shift+arrows
      // grow it instead of moving the view under it.
      if (selection.handleKeypress(key)) {
        return true;
      }
      if (key.ctrl && key.name === "t") {
        setMouseCapture((previous) => !previous);
        return true;
      }
      if (key.name === "pageup") {
        scrollBy(-page);
        return true;
      }
      if (key.name === "pagedown") {
        scrollBy(page);
        return true;
      }
      if (key.name === "end" && (key.ctrl || key.shift)) {
        jumpToBottom();
        return true;
      }
      if (key.name === "home" && (key.ctrl || key.shift)) {
        scrollTo(0);
        return true;
      }
      return undefined;
    },
    [
      closeContextMenu,
      itemsForMenu,
      jumpToBottom,
      page,
      runContextMenuAction,
      scrollBy,
      scrollTo,
      selection,
    ],
  );

  useKeypress(handleKeypress, {
    isActive,
    priority: KeypressPriority.Critical,
  });

  const handleRightClick = useCallback(
    (event: MouseEvent) => {
      const composer = getComposerSelectionChannel();
      const onComposer = !!composer?.hitTest(event.row, event.col);
      if (contextMenuEnabled()) {
        openContextMenu(
          onComposer ? "composer" : "transcript",
          event.row,
          event.col,
        );
        return;
      }
      if (onComposer && composer?.hasSelection()) {
        composer.copySelection();
      } else if (!onComposer && selection.hasSelection) {
        selection.copySelection();
      } else {
        composer?.pasteClipboard();
      }
    },
    [openContextMenu, selection],
  );

  const handleMouseEvent = useCallback(
    (event: MouseEvent) => {
      if (event.name === "focus-in" || event.name === "focus-out") {
        setTerminalFocused(event.name === "focus-in");
        setFocusRevision((revision) => revision + 1);
        return;
      }
      if (event.name === "scroll-up") {
        wheelBatchRef.current!.add(-wheelRef.current!.next(-1, Date.now()));
        return;
      }
      if (event.name === "scroll-down") {
        wheelBatchRef.current!.add(wheelRef.current!.next(1, Date.now()));
        return;
      }
      if (contextMenuRef.current) {
        if (event.name === "left-release") {
          dispatchClick(event.row, event.col);
          closeContextMenu();
        } else if (event.name === "right-press") {
          closeContextMenu();
        }
        return;
      }
      if (event.name === "right-press") {
        handleRightClick(event);
        return;
      }
      const composer = getComposerSelectionChannel();
      if (
        process.platform === "darwin" &&
        event.name === "left-press" &&
        event.ctrl
      ) {
        handleRightClick(event);
        return;
      }
      if (event.name === "left-press") {
        // Pressing anywhere starts a new gesture: old highlights in either
        // surface are canceled before the press is interpreted.
        selection.clearSelection();
        composer?.clearSelection();
      }
      if (composer?.handleMouse(event)) return;
      if (
        event.name === "left-press" ||
        event.name === "left-drag" ||
        event.name === "left-release"
      ) {
        selection.handleMouse(event);
      }
    },
    [closeContextMenu, handleRightClick, selection],
  );

  useMouseEvents(handleMouseEvent, { isActive: isActive && mouseCapture });

  const menuItems = contextMenu ? itemsForMenu(contextMenu) : [];

  return {
    scrollTop: visibleScrollTop,
    following: state.following,
    maxScrollTop: maxScrollTopOf(state),
    viewportHeight: state.viewportHeight,
    contentHeight: state.contentHeight,
    mouseCapture,
    selection,
    contextMenu: contextMenu
      ? {
          row: contextMenu.row,
          col: contextMenu.col,
          items: menuItems,
          selectedIndex: contextMenu.selectedIndex,
        }
      : null,
    runContextMenuAction,
    geometry,
    onMetrics,
    scrollBy,
    scrollTo,
    jumpToBottom,
    onContentShift,
  };
}
