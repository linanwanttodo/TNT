import { t } from "core/i18n/index.js";
import { getCurrentSessionId } from "core/session/index.js";
import { sessionStore } from "core/session/store.js";
import {
  treeRows,
  type SessionTreeRow,
  type SessionTreeView,
} from "core/session/tree.js";
import { logger } from "core/util/log.js";
import { Box, Text, useInput } from "ink";
import React, { useEffect, useMemo, useState } from "react";

import type { BranchMove } from "../session/branchSwitch.js";

import { useTerminalSize } from "./hooks/useTerminalSize.js";
import { themedBoxStyles } from "./styles.js";
import { symbols } from "./symbols.js";
import { useTheme } from "./theme/tokens.js";

interface TreeSelectorProps {
  /** Leave the picker without moving. */
  onExit: () => void;
  /**
   * Move to an entry: `switch` carries a summary of the branch being
   * left, `derive` starts a new branch with no summary.
   */
  onSelect: (entryId: string, mode: BranchMove) => Promise<void>;
  /** Injected for tests; the real picker reads the current session. */
  loadTree?: () => SessionTreeView | null;
}

function defaultLoadTree(): SessionTreeView | null {
  return sessionStore.readTree(getCurrentSessionId());
}

function rowLabel(row: SessionTreeRow): string {
  if (row.node.branchSummary) return t("tree.branchSummary");
  if (row.node.compaction) return t("tree.compaction");
  return row.node.role;
}

function rowColor(
  theme: ReturnType<typeof useTheme>,
  row: SessionTreeRow,
): string {
  if (row.current) return theme.accent;
  if (row.node.role === "user") return theme.user;
  return theme.text.primary;
}

/**
 * The session tree: every entry the transcript holds, including the ones the
 * conversation is not currently on. Enter continues from the selected entry
 * and `d` starts a new branch there.
 */
export function TreeSelector({
  onExit,
  onSelect,
  loadTree = defaultLoadTree,
}: TreeSelectorProps) {
  const theme = useTheme();
  const { rows: terminalHeight, columns: terminalWidth } = useTerminalSize();
  const [rows, setRows] = useState<SessionTreeRow[]>([]);
  const [loading, setLoading] = useState(true);
  const [selectedIndex, setSelectedIndex] = useState(0);
  const [busy, setBusy] = useState(false);

  // The rows and the starting cursor are set together: the entry the
  // conversation is on, which is where a reader going back usually starts.
  // Selecting it in a second pass would paint a frame with the cursor on the
  // first entry and move it afterwards.
  useEffect(() => {
    let mounted = true;
    try {
      const loaded = loadTree();
      const nextRows = loaded ? treeRows(loaded) : [];
      if (!mounted) return;
      const current = nextRows.findIndex((row) => row.current);
      setRows(nextRows);
      setSelectedIndex(current >= 0 ? current : nextRows.length - 1);
    } catch (error) {
      logger.error("Could not read the session tree", error);
      if (mounted) setRows([]);
    } finally {
      if (mounted) setLoading(false);
    }
    return () => {
      mounted = false;
    };
  }, [loadTree]);

  // Frame, title, hint and the blank lines around them.
  const visibleRows = Math.max(3, terminalHeight - 8);
  const scrollOffset = useMemo(() => {
    if (rows.length <= visibleRows) return 0;
    return Math.min(
      Math.max(0, selectedIndex - visibleRows + 1),
      rows.length - visibleRows,
    );
  }, [rows.length, selectedIndex, visibleRows]);

  const move = async (mode: BranchMove) => {
    const row = rows[selectedIndex];
    if (!row || busy) return;
    setBusy(true);
    try {
      await onSelect(row.id, mode);
    } finally {
      setBusy(false);
    }
  };

  useInput((input, key) => {
    if (busy) return;
    if (key.escape || (key.ctrl && input === "c")) {
      onExit();
      return;
    }
    if (key.upArrow || input === "k") {
      setSelectedIndex((prev) => (prev > 0 ? prev - 1 : rows.length - 1));
      return;
    }
    if (key.downArrow || input === "j") {
      setSelectedIndex((prev) => (prev < rows.length - 1 ? prev + 1 : 0));
      return;
    }
    if (key.return) {
      void move("switch");
      return;
    }
    if (input === "d") {
      void move("derive");
    }
  });

  if (loading) {
    return (
      <Box {...themedBoxStyles(theme)}>
        <Text color={theme.accent}>{t("tree.loading")}</Text>
      </Box>
    );
  }

  if (rows.length === 0) {
    return (
      <Box {...themedBoxStyles(theme)}>
        <Text color={theme.status.warning}>{t("tree.empty")}</Text>
        <Text color={theme.text.secondary}>{t("session.pressEsc")}</Text>
      </Box>
    );
  }

  const marker = symbols().selected;
  const shown = rows.slice(scrollOffset, scrollOffset + visibleRows);

  return (
    <Box {...themedBoxStyles(theme)} width={terminalWidth}>
      <Box>
        <Text bold color={theme.accent}>
          {t("tree.title")}
        </Text>
        <Text color={theme.text.secondary}>
          {" "}
          ({selectedIndex + 1}/{rows.length})
        </Text>
      </Box>
      <Text color={theme.text.secondary}>{t("tree.hint")}</Text>
      <Text> </Text>
      {shown.map((row) => {
        const selected = rows[selectedIndex]?.id === row.id;
        const cursor = selected ? `${marker} ` : "  ";
        const label = `[${rowLabel(row)}]`;
        return (
          <Text
            key={row.id}
            wrap="truncate-end"
            color={rowColor(theme, row)}
            bold={selected}
          >
            {cursor}
            {row.prefix}
            {label} {row.node.preview || "-"}
            {row.current ? ` (${t("tree.current")})` : ""}
          </Text>
        );
      })}
    </Box>
  );
}
