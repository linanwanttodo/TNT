import React, { useEffect, useRef } from "react";

import {
  useSubagentBarOptional,
  type SubagentBarController,
} from "../contexts/SubagentBarContext.js";
import {
  currentSessionIdSafe,
  useSubagentTree,
} from "../hooks/useSubagentTree.js";
import { selectSubagentTreeEntries } from "../subagentTree.js";

import { SubagentTree } from "./SubagentTree.js";

interface SubagentTreeIndicatorProps {
  /** Defaults to the session the compositor currently owns. */
  parentSessionId?: string;
  /** False once the parent turn ends, which folds finished agents. */
  active?: boolean;
  /** A click or Enter on a row: open that agent's transcript. */
  onOpen?: (entryId?: string) => void;
}

const DETACHED_BAR: SubagentBarController = {
  selectedId: null,
  setRows: () => {},
  setOpenHandler: () => {},
  move: () => false,
  confirm: () => false,
  clear: () => {},
};

/**
 * The live delegated-agent tree under the composer. Kept separate from the
 * presentation so fixture states render without the event bus.
 */
const SubagentTreeIndicator: React.FC<SubagentTreeIndicatorProps> = ({
  parentSessionId,
  active = true,
  onOpen,
}) => {
  const resolvedParent = parentSessionId ?? currentSessionIdSafe();
  const entries = useSubagentTree({ parentSessionId: resolvedParent });
  const bar = useSubagentBarOptional() ?? DETACHED_BAR;
  // The rows the composer's arrows walk are exactly the rows painted: the
  // folded tail is summarised as "+N", so it is not selectable.
  const visibleIds = selectSubagentTreeEntries(entries, {
    now: Date.now(),
    active,
  }).visible.map((entry) => entry.id);
  const rowKey = visibleIds.join("|");

  useEffect(() => {
    bar.setRows(visibleIds);
    bar.setOpenHandler((id) => onOpen?.(id));
    // The effect keys on the painted identity rather than the array, which is
    // rebuilt on every render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [rowKey, onOpen]);

  // Leaving the screen drops the highlight so the keys return to the composer.
  // The controller is rebuilt every render, so the unmount cleanup reads it
  // through a ref instead of re-running on each pass.
  const barRef = useRef(bar);
  barRef.current = bar;
  useEffect(() => () => barRef.current.clear(), []);

  return (
    <SubagentTree
      entries={entries}
      active={active}
      selectedId={bar.selectedId}
      onOpen={(entry) => onOpen?.(entry.id)}
    />
  );
};

export { SubagentTreeIndicator };
