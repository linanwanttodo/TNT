import { t } from "core/i18n/index.js";
import {
  loadMarkdownSkills,
  type Skill,
  type SkillDiagnostic,
} from "core/utils/loadMarkdownSkills.js";
import { setSkillEnabled } from "core/utils/skillsState.js";
import { Box, Text, useInput, type Key } from "ink";
import React, { useEffect, useMemo, useState } from "react";

import { buildSkillInvocationInput } from "../utils/skillInvocation.js";

import {
  filterSkillRows,
  toSkillRows,
  type SkillRow,
} from "./skillsBrowserModel.js";
import { symbols } from "./symbols.js";
import { useTheme } from "./theme/tokens.js";

/** Rows visible at once; the selection scrolls inside this window. */
const MAX_VISIBLE_ROWS = 10;

interface SkillsBrowserProps {
  onCancel: () => void;
  onRun: (input: string) => void;
}

/**
 * `/skills`: the inline skills panel. Lists every skill with its scope, one-line
 * description and explicit-only marker, filters as the user types, runs a skill
 * on Enter and toggles enablement with Space without leaving the panel.
 */
export const SkillsBrowser: React.FC<SkillsBrowserProps> = ({
  onCancel,
  onRun,
}) => {
  const theme = useTheme();
  const [skills, setSkills] = useState<Skill[] | null>(null);
  const [diagnostics, setDiagnostics] = useState<SkillDiagnostic[]>([]);
  const [query, setQuery] = useState("");
  const [selected, setSelected] = useState(0);
  const [status, setStatus] = useState<{
    message: string;
    error?: boolean;
  } | null>(null);

  const reload = async () => {
    const loaded = await loadMarkdownSkills();
    setSkills(loaded.skills);
    setDiagnostics(loaded.diagnostics);
  };

  useEffect(() => {
    let stale = false;
    void loadMarkdownSkills().then((loaded) => {
      if (stale) return;
      setSkills(loaded.skills);
      setDiagnostics(loaded.diagnostics);
    });
    return () => {
      stale = true;
    };
  }, []);

  const allRows = useMemo(() => toSkillRows(skills ?? []), [skills]);
  const rows = useMemo(() => filterSkillRows(allRows, query), [allRows, query]);

  useEffect(() => {
    setSelected((prev) => Math.min(prev, Math.max(rows.length - 1, 0)));
  }, [rows.length]);

  const windowStart = Math.max(
    0,
    Math.min(selected - (MAX_VISIBLE_ROWS - 1), rows.length - MAX_VISIBLE_ROWS),
  );
  const visibleRows = rows.slice(windowStart, windowStart + MAX_VISIBLE_ROWS);

  const toggleSelected = (row: SkillRow) => {
    if (!row.absolutePath) return;
    const enabled = !row.enabled;
    try {
      setSkillEnabled(row.absolutePath, enabled);
      setStatus({
        message: t(enabled ? "skills.enabledDone" : "skills.disabledDone", {
          name: row.name,
        }),
      });
      void reload();
    } catch (error) {
      setStatus({
        message: t("plugin.enableFailed", {
          name: row.name,
          message: (error as Error).message,
        }),
        error: true,
      });
    }
  };

  const runSelected = (row: SkillRow) => {
    if (!row.enabled) {
      setStatus({
        message: t("skills.browser.disabledRun", { name: row.name }),
        error: true,
      });
      return;
    }
    onRun(buildSkillInvocationInput(row.name));
  };

  const handleKey = (input: string, key: Key) => {
    if (key.escape || (key.ctrl && input === "c")) {
      onCancel();
      return;
    }
    if (key.upArrow) {
      setSelected((prev) => Math.max(prev - 1, 0));
      return;
    }
    if (key.downArrow) {
      setSelected((prev) => Math.min(prev + 1, Math.max(rows.length - 1, 0)));
      return;
    }
    if (key.return) {
      const row = rows[selected];
      if (row) runSelected(row);
      return;
    }
    if (input === " " && query === "") {
      const row = rows[selected];
      if (row) toggleSelected(row);
      return;
    }
    if (key.backspace || key.delete) {
      setQuery((prev) => Array.from(prev).slice(0, -1).join(""));
      setSelected(0);
      return;
    }
    if (!key.ctrl && !key.meta && input && input.trim() !== "") {
      setQuery((prev) => prev + input);
      setSelected(0);
    }
  };

  useInput(handleKey);

  if (skills === null) {
    return (
      <Box flexDirection="column" paddingX={1}>
        <Text dimColor>{t("skills.browser.loading")}</Text>
      </Box>
    );
  }

  return (
    <Box flexDirection="column" paddingX={1}>
      <Text bold>{t("skills.browser.title", { count: allRows.length })}</Text>
      <Box height={1} />
      <Text dimColor>
        {t("skills.browser.searchLabel")}
        {query}
        {"_"}
      </Text>
      {diagnostics.length > 0 && (
        <Text color={theme.status.warning}>
          {t("skills.browser.warnings", { count: diagnostics.length })}
        </Text>
      )}
      <Box height={1} />

      {skills.length === 0 && (
        <Text color={theme.status.warning}>{t("skills.none")}</Text>
      )}
      {skills.length > 0 && rows.length === 0 && (
        <Text dimColor>{t("plugins.browser.noMatches")}</Text>
      )}

      {visibleRows.map((row, index) => {
        const isSelected = windowStart + index === selected;
        return (
          <Box key={row.path} flexDirection="column">
            <Box>
              <Text color={isSelected ? "cyan" : "white"} bold={isSelected}>
                {isSelected ? "› " : "  "}
                {row.enabled ? symbols().check : " "} {row.name.padEnd(24)}
              </Text>
              <Text color={isSelected ? "cyan" : "gray"}>
                [{row.group}] {row.description}
              </Text>
              {row.explicitOnly && (
                <Text color="magenta"> [{t("skills.explicitOnly")}]</Text>
              )}
              {!row.enabled && (
                <Text color={theme.status.warning}>
                  {" "}
                  [{t("plugin.stateDisabled")}]
                </Text>
              )}
            </Box>
            <Text color="gray" dimColor>
              {"      "}
              {row.path}
            </Text>
          </Box>
        );
      })}

      <Box height={1} />
      <Text color="gray" dimColor>
        {rows.length > 0
          ? `${t("skills.browser.hints")} (${Math.min(selected + 1, rows.length)}/${rows.length})`
          : t("skills.browser.hints")}
      </Text>
      {status !== null && (
        <Text color={status.error ? "red" : "green"}>{status.message}</Text>
      )}
    </Box>
  );
};
