import { t } from "core/i18n/index.js";
import type { TeamTaskView } from "core/index.js";
import { Box, Text, useInput } from "ink";
import React, {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";

import {
  getCurrentTeamRunId,
  getSessionTeamRuns,
  listTeamTasks,
  subscribeTeamRunChanges,
} from "../session/index.js";
import { taskUpdateTool } from "../tools/teamTasks.js";

import { themedBoxStyles } from "./styles.js";
import { useTheme, type Theme } from "./theme/tokens.js";

interface TeamTasksSelectorProps {
  onCancel: () => void;
}

type InputHandler = Parameters<typeof useInput>[0];

function statusColor(theme: Theme, task: TeamTaskView): string {
  if (task.status === "completed") return theme.status.success;
  if (task.status === "in_progress") return theme.status.warning;
  return task.blocked ? theme.text.subtle : theme.text.secondary;
}

export function TeamTasksSelector({ onCancel }: TeamTasksSelectorProps) {
  const theme = useTheme();
  const [runId] = useState(() => getCurrentTeamRunId());
  const [tasks, setTasks] = useState<TeamTaskView[]>(() =>
    runId ? listTeamTasks(runId) : [],
  );
  const [members, setMembers] = useState<string[]>([]);
  const [selectedIndex, setSelectedIndex] = useState(0);
  const [memberIndex, setMemberIndex] = useState(0);
  const [detail, setDetail] = useState(false);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");

  const refresh = useCallback(() => {
    if (!runId) return;
    setTasks(listTeamTasks(runId));
    setMembers(
      getSessionTeamRuns()
        .find((run) => run.runId === runId)
        ?.members.map((member) => member.name) ?? [],
    );
  }, [runId]);

  useEffect(() => {
    refresh();
    return subscribeTeamRunChanges(refresh);
  }, [refresh]);

  const selected = tasks[selectedIndex];
  const owner = members[memberIndex] ?? "lead";
  const canUpdate = Boolean(
    selected && !selected.blocked && selected.status !== "completed",
  );

  const updateSelected = useCallback(
    async (status: "in_progress" | "completed") => {
      if (!runId || !selected || !canUpdate || busy) return;
      setBusy(true);
      setMessage("");
      try {
        const result = await taskUpdateTool.run({
          task_id: selected.taskId,
          status,
          owner,
        });
        const text = typeof result === "string" ? result : result.content;
        setMessage(text);
        refresh();
      } catch (error) {
        setMessage(error instanceof Error ? error.message : String(error));
      } finally {
        setBusy(false);
      }
    },
    [runId, selected, canUpdate, busy, owner, refresh],
  );

  const inputRef = useRef<InputHandler>(() => {});
  inputRef.current = (input, key) => {
    if (busy) return;
    if (key.escape || (key.ctrl && input === "c")) {
      if (detail) setDetail(false);
      else onCancel();
      return;
    }
    if (detail && selected) {
      if (input === "b") {
        setDetail(false);
        return;
      }
      if (key.leftArrow || key.rightArrow) {
        if (members.length > 0) {
          const delta = key.leftArrow ? -1 : 1;
          setMemberIndex(
            (current) => (current + delta + members.length) % members.length,
          );
        }
        return;
      }
      if (input === " ") {
        void updateSelected("in_progress");
        return;
      }
      if (input === "c") {
        void updateSelected("completed");
        return;
      }
      return;
    }
    if (tasks.length === 0) return;
    if (key.upArrow) {
      setSelectedIndex(
        (current) => (current - 1 + tasks.length) % tasks.length,
      );
      return;
    }
    if (key.downArrow) {
      setSelectedIndex((current) => (current + 1) % tasks.length);
      return;
    }
    if (input === "r") {
      refresh();
      setMessage(t("teamTasks.refreshed"));
      return;
    }
    if (key.return) setDetail(true);
  };
  // Keep a single stable subscription: Ink re-registers its listener in a
  // passive effect, so an inline handler rebuilt each render can be replaced a
  // keypress late and drop fast input. Dispatch through the latest handler.
  const handleInput = useCallback<InputHandler>(
    (input, key) => inputRef.current(input, key),
    [],
  );
  useInput(handleInput);

  const summary = useMemo(() => {
    const completed = tasks.filter(
      (task) => task.status === "completed",
    ).length;
    const active = tasks.filter((task) => task.status === "in_progress").length;
    return t("teamTasks.summary", {
      completed,
      total: tasks.length,
      active,
    });
  }, [tasks]);

  if (!runId) {
    return (
      <Box {...themedBoxStyles(theme)} flexDirection="column">
        <Text color={theme.accent} bold>
          {t("teamTasks.title")}
        </Text>
        <Text color={theme.text.secondary}>{t("teamTasks.noRun")}</Text>
        <Text color={theme.text.subtle}>{t("teamTasks.escReturn")}</Text>
      </Box>
    );
  }

  if (tasks.length === 0) {
    return (
      <Box {...themedBoxStyles(theme)} flexDirection="column">
        <Text color={theme.accent} bold>
          {t("teamTasks.title")}
        </Text>
        <Text color={theme.text.secondary}>{t("teamTasks.none")}</Text>
        <Text color={theme.text.subtle}>{t("teamTasks.refreshHint")}</Text>
      </Box>
    );
  }

  if (detail && selected) {
    return (
      <Box {...themedBoxStyles(theme)} flexDirection="column">
        <Text color={theme.accent} bold>
          {t("teamTasks.detailTitle")}
        </Text>
        <Text color={theme.text.secondary}>{summary}</Text>
        <Text> </Text>
        <Text bold>{selected.subject}</Text>
        <Text color={theme.text.secondary}>
          {t("teamTasks.id", { id: selected.taskId })}
        </Text>
        <Text color={statusColor(theme, selected)}>
          {selected.blocked
            ? t("teamTasks.blocked", { status: selected.status })
            : selected.status}
        </Text>
        <Text>
          {t("teamTasks.owner", {
            owner: selected.owner ?? t("teamTasks.unassigned"),
          })}
        </Text>
        {selected.dependsOn.length > 0 && (
          <Text>
            {t("teamTasks.dependsOn", {
              tasks: selected.dependsOn.join(", "),
            })}
          </Text>
        )}
        {selected.description && (
          <Box marginTop={1} flexDirection="column">
            <Text color={theme.text.secondary}>
              {t("teamTasks.description")}
            </Text>
            <Text>{selected.description}</Text>
          </Box>
        )}
        <Box marginTop={1} flexDirection="column">
          <Text>{t("teamTasks.actAs", { owner })}</Text>
          <Text color={theme.text.subtle}>{t("teamTasks.detailHint")}</Text>
          {selected.blocked && (
            <Text color={theme.status.warning}>
              {t("teamTasks.blockedNote")}
            </Text>
          )}
          {message && <Text color={theme.text.secondary}>{message}</Text>}
        </Box>
      </Box>
    );
  }

  return (
    <Box {...themedBoxStyles(theme)} flexDirection="column">
      <Text color={theme.accent} bold>
        {t("teamTasks.title")}
      </Text>
      <Text color={theme.text.secondary}>{summary}</Text>
      <Text color={theme.text.subtle}>{t("teamTasks.listHint")}</Text>
      <Text> </Text>
      {tasks.map((task, index) => (
        <Box key={task.taskId} flexDirection="row" gap={1}>
          <Text
            color={index === selectedIndex ? theme.border.focus : undefined}
          >
            {index === selectedIndex ? "> " : "  "}
          </Text>
          <Text color={statusColor(theme, task)}>{task.status.padEnd(11)}</Text>
          <Text bold={index === selectedIndex}>{task.subject}</Text>
          {task.owner && <Text color={theme.text.subtle}>@{task.owner}</Text>}
          {task.blocked && (
            <Text color={theme.status.warning}>
              {t("teamTasks.blockedTag")}
            </Text>
          )}
        </Box>
      ))}
      {message && <Text color={theme.text.secondary}>{message}</Text>}
    </Box>
  );
}
