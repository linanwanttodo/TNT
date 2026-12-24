import { t } from "core/i18n/index.js";
import { Box, Text, useInput } from "ink";
import React, { ReactNode, useEffect, useMemo, useState } from "react";

import { themedBoxStyles } from "./styles.js";
import { useTheme } from "./theme/tokens.js";

export interface SelectorOption {
  id: string;
  name: string;
  displaySuffix?: string;
}

interface SelectorProps<T extends SelectorOption> {
  title: string;
  options: T[];
  selectedIndex: number;
  loading: boolean;
  error: string | null;
  loadingMessage?: string;
  notice?: string;
  currentId?: string | null;
  /**
   * Type-to-filter. The model list uses it because a configured account can
   * offer hundreds of ids and arrow keys alone cannot find one; pickers with
   * a handful of fixed entries leave it off.
   */
  searchable?: boolean;
  onSelect: (option: T) => void;
  onCancel: () => void;
  onNavigate: (newIndex: number) => void;
  renderOption?: (
    option: T,
    isSelected: boolean,
    isCurrent: boolean,
  ) => ReactNode;
}

function optionMatches<T extends SelectorOption>(
  option: T,
  needle: string,
): boolean {
  return (
    option.name.toLowerCase().includes(needle) ||
    option.id.toLowerCase().includes(needle) ||
    (option.displaySuffix?.toLowerCase().includes(needle) ?? false)
  );
}

export function Selector<T extends SelectorOption>({
  title,
  options,
  selectedIndex,
  loading,
  error,
  loadingMessage = t("selector.loading"),
  notice,
  currentId,
  searchable = false,
  onSelect,
  onCancel,
  onNavigate,
  renderOption,
}: SelectorProps<T>) {
  const theme = useTheme();
  const [query, setQuery] = useState("");
  const [matchIndex, setMatchIndex] = useState(0);

  const needle = query.trim().toLowerCase();
  const searching = searchable && needle.length > 0;
  const visible = useMemo(
    () =>
      searching
        ? options.filter((option) => optionMatches(option, needle))
        : options,
    [options, searching, needle],
  );

  useEffect(() => {
    setMatchIndex(0);
  }, [query]);

  // The highlight has to stay inside the matches; a filter that removes the
  // highlighted row would otherwise leave Enter pointing at nothing.
  useEffect(() => {
    setMatchIndex((index) =>
      visible.length === 0 ? 0 : Math.min(index, visible.length - 1),
    );
  }, [visible.length]);

  // Handle input for loading and error states
  useInput((input, key) => {
    if (loading || error) {
      if (key.escape || (key.ctrl && input === "c")) {
        onCancel();
        return;
      }
    }
  });

  useInput((input, key) => {
    if (loading || error) return; // Skip normal input handling during loading/error

    if (key.escape || (key.ctrl && input === "c")) {
      onCancel();
      return;
    }

    if (searchable) {
      if (key.ctrl && input === "u") {
        setQuery("");
        return;
      }
      if (key.backspace || key.delete) {
        // With an empty query Backspace belongs to whatever is underneath.
        if (query.length > 0) {
          setQuery((current) => current.slice(0, -1));
          return;
        }
      }
      if (
        input &&
        !key.ctrl &&
        !key.meta &&
        !key.return &&
        !key.upArrow &&
        !key.downArrow &&
        !key.tab &&
        /^[^\x00-\x1f]+$/.test(input)
      ) {
        setQuery((current) => current + input);
        return;
      }
    }

    if (key.return) {
      const chosen = searching ? visible[matchIndex] : options[selectedIndex];
      if (chosen) {
        onSelect(chosen);
      }
      return;
    }

    // loop back to the first option after the last option, and vice versa
    if (key.upArrow) {
      if (searching) {
        setMatchIndex((index) =>
          index <= 0 ? Math.max(0, visible.length - 1) : index - 1,
        );
      } else {
        onNavigate(
          selectedIndex === 0 ? options.length - 1 : selectedIndex - 1,
        );
      }
    } else if (key.downArrow) {
      if (searching) {
        setMatchIndex((index) => (index + 1) % Math.max(1, visible.length));
      } else {
        onNavigate(
          selectedIndex === options.length - 1 ? 0 : selectedIndex + 1,
        );
      }
    }
  });

  if (loading) {
    return (
      <Box {...themedBoxStyles(theme)}>
        <Text color={theme.accent} bold>
          {title}
        </Text>
        <Text> </Text>
        <Text italic color={theme.text.secondary}>
          {loadingMessage}
        </Text>
      </Box>
    );
  }

  if (error) {
    return (
      <Box {...themedBoxStyles(theme)}>
        <Text color={theme.status.error} bold>
          {t("selector.errorLabel")}
        </Text>
        <Text color={theme.status.error}>{error}</Text>
        <Text color={theme.text.secondary} dimColor>
          {t("selector.pressEscCancel")}
        </Text>
      </Box>
    );
  }

  const defaultRenderOption = (
    option: T,
    isSelected: boolean,
    isCurrent: boolean,
  ) => (
    <>
      <Text
        color={
          isSelected
            ? theme.accent
            : isCurrent
              ? theme.status.success
              : theme.text.primary
        }
        bold={isSelected}
      >
        {isSelected ? "➤ " : "  "}
        {option.name}
        {option.displaySuffix || ""}
      </Text>
      {isCurrent && (
        <Text bold color={theme.status.success}>
          {" ✔"}
        </Text>
      )}
    </>
  );

  const highlightIndex = searching
    ? Math.min(matchIndex, Math.max(0, visible.length - 1))
    : selectedIndex;

  return (
    <Box {...themedBoxStyles(theme)}>
      <Text color={theme.accent} bold>
        {title}
      </Text>
      {notice && <Text color={theme.text.secondary}>{notice}</Text>}
      {searchable ? (
        <Box marginTop={1}>
          <Text color={theme.text.secondary}>
            {t("selector.search")}:{" "}
            {query ? <Text color={theme.text.primary}>{query}</Text> : null}
            <Text color={theme.accent}>▋</Text>
          </Text>
        </Box>
      ) : null}
      <Box flexDirection="column" marginTop={1}>
        {visible.map((option, index) => {
          const isSelected = index === highlightIndex;
          const isCurrent = currentId === option.id;
          const render = renderOption || defaultRenderOption;

          return (
            <Box key={option.id}>{render(option, isSelected, isCurrent)}</Box>
          );
        })}
        {visible.length === 0 ? (
          <Text color={theme.text.secondary}>
            {t("selector.noMatch", { query })}
          </Text>
        ) : null}
      </Box>
      <Box marginTop={1}>
        <Text color={theme.text.secondary} dimColor>
          {searchable ? t("selector.searchHint") : t("selector.navigateHint")}
        </Text>
      </Box>
    </Box>
  );
}
