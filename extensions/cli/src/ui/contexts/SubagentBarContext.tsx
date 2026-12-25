import { t } from "core/i18n/index.js";
import React, { createContext, useContext, useRef, useState } from "react";

/**
 * The live agent bar sits right above the composer, so its rows are reachable
 * from the same keys the composer already owns: arrows move the highlight and
 * Enter opens the row. The bar knows which rows exist and what opening one
 * means; the composer knows when the input is empty enough to lend the keys.
 * This context is the hand-off between the two.
 */
export interface SubagentBarController {
  /** Id of the highlighted row, or null when the bar is not engaged. */
  selectedId: string | null;
  /** Rows currently painted, top to bottom. */
  setRows: (ids: string[]) => void;
  /** Opens a row by id; replaced whenever the bar re-renders its handler. */
  setOpenHandler: (open: ((id: string) => void) | null) => void;
  /** Move the highlight one row; false when there is nothing to move in. */
  move: (delta: 1 | -1) => boolean;
  /** Open the highlighted row; false when none is highlighted. */
  confirm: () => boolean;
  /** Drop the highlight, handing the keys back to the composer. */
  clear: () => void;
}

const SubagentBarContext = createContext<SubagentBarController | null>(null);

export const SubagentBarProvider: React.FC<{ children: React.ReactNode }> = ({
  children,
}) => {
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const rowsRef = useRef<string[]>([]);
  const selectedRef = useRef<string | null>(null);
  const openRef = useRef<((id: string) => void) | null>(null);

  const controller: SubagentBarController = (() => {
    const setSelected = (id: string | null) => {
      selectedRef.current = id;
      setSelectedId(id);
    };
    const move = (delta: 1 | -1): boolean => {
      const rows = rowsRef.current;
      if (rows.length === 0) return false;
      const current = selectedRef.current;
      const at = current === null ? -1 : rows.indexOf(current);
      // Starting from nothing, Down lands on the first row and Up on the last,
      // which is how a list under a cursor behaves.
      let next: number;
      if (at < 0) next = delta > 0 ? 0 : rows.length - 1;
      else next = (at + delta + rows.length) % rows.length;
      setSelected(rows[next] ?? null);
      return true;
    };
    const confirm = (): boolean => {
      const current = selectedRef.current;
      if (current === null) return false;
      openRef.current?.(current);
      return true;
    };
    const clear = () => setSelected(null);
    const setRows = (ids: string[]) => {
      rowsRef.current = ids;
      const current = selectedRef.current;
      if (current !== null && !ids.includes(current)) setSelected(null);
    };
    const setOpenHandler = (open: ((id: string) => void) | null) => {
      openRef.current = open;
    };
    return {
      selectedId,
      setRows,
      setOpenHandler,
      move,
      confirm,
      clear,
    };
  })();

  return (
    <SubagentBarContext.Provider value={controller}>
      {children}
    </SubagentBarContext.Provider>
  );
};

export function useSubagentBar(): SubagentBarController {
  const controller = useContext(SubagentBarContext);
  if (!controller) {
    throw new Error(t("ui.subagentBarProvider"));
  }
  return controller;
}

/** For the composer, which also renders outside the chat screen in tests. */
export function useSubagentBarOptional(): SubagentBarController | null {
  return useContext(SubagentBarContext);
}
