import { t } from "core/i18n/index.js";
import { backgroundJobService } from "core/services/BackgroundJobService.js";
import { getCurrentSession } from "core/session/index.js";
import { Box, Text, useInput } from "ink";
import React, { useEffect, useState } from "react";

import { currentEngineSessionId } from "../engine/context.js";
import { buildTaskBoard, type BoardItem } from "../services/taskBoard.js";

import { themedBoxStyles } from "./styles.js";
import { symbols } from "./symbols.js";
import { useTheme, type Theme } from "./theme/tokens.js";

interface TaskBoardSelectorProps {
  onCancel: () => void;
}

function statusColor(theme: Theme, item: BoardItem): string {
  if (item.status === "done") return theme.status.success;
  if (item.status === "failed") return theme.status.error;
  if (item.status === "active") return theme.status.warning;
  return theme.text.secondary;
}

export function TaskBoardSelector({ onCancel }: TaskBoardSelectorProps) {
  const theme = useTheme();
  const [items, setItems] = useState<BoardItem[]>(() =>
    buildTaskBoard(undefined, currentEngineSessionId()),
  );
  const [selected, setSelected] = useState(0);
  const [notice, setNotice] = useState<string | undefined>();

  const refresh = () => {
    try {
      setItems(
        buildTaskBoard(getCurrentSession().history, currentEngineSessionId()),
      );
    } catch {
      setItems(buildTaskBoard(undefined, currentEngineSessionId()));
    }
  };

  useEffect(() => {
    const interval = setInterval(refresh, 1000);
    return () => clearInterval(interval);
  }, []);

  useInput((input, key) => {
    if (key.escape || (key.ctrl && input === "c")) {
      onCancel();
      return;
    }
    if (input === "x") {
      const item = items[selected];
      if (item?.source === "job" && item.cancelable) {
        setNotice(
          backgroundJobService.cancelJob(item.id, currentEngineSessionId())
            ? t("taskBoard.jobCancelled")
            : t("taskBoard.jobStopped"),
        );
        refresh();
      } else {
        setNotice(t("taskBoard.onlyRunning"));
      }
      return;
    }
    if (key.upArrow) {
      setSelected((index) =>
        items.length === 0 ? 0 : (index - 1 + items.length) % items.length,
      );
      return;
    }
    if (key.downArrow) {
      setSelected((index) =>
        items.length === 0 ? 0 : (index + 1) % items.length,
      );
    }
  });

  return (
    <Box {...themedBoxStyles(theme)} flexDirection="column">
      <Text color={theme.accent} bold>
        {t("taskBoard.title", { count: items.length })}
      </Text>
      <Text color={theme.text.secondary}>{t("taskBoard.hint")}</Text>
      <Text> </Text>
      {items.length === 0 ? (
        <Text color={theme.text.secondary}>{t("taskBoard.none")}</Text>
      ) : (
        items.map((item, index) => (
          <Box key={item.id} flexDirection="row" gap={1}>
            <Text color={index === selected ? theme.border.focus : undefined}>
              {index === selected ? `${symbols().selected} ` : "  "}
            </Text>
            <Text color={statusColor(theme, item)}>
              {item.status.padEnd(7)}
            </Text>
            <Text color={theme.border.focus}>{item.source.padEnd(8)}</Text>
            <Text>{item.title.slice(0, 70)}</Text>
            <Text color={theme.text.subtle}>{item.id}</Text>
          </Box>
        ))
      )}
      {notice ? <Text color={theme.status.warning}>{notice}</Text> : null}
    </Box>
  );
}
