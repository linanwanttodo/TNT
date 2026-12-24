import { t } from "core/i18n/index.js";
import type { CommandInputRequest } from "core/services/CommandInputService.js";
import { Box, Text, useInput } from "ink";
import React, { useEffect, useState } from "react";

import { defaultBoxStyles } from "../styles.js";
import { symbols } from "../symbols.js";
import { useTheme } from "../theme/tokens.js";
import { sanitizeTerminalText } from "../utils/terminalTextSafety.js";

interface CommandInputPromptProps {
  request: CommandInputRequest;
  /** Enter sends the typed line to the waiting command. */
  onAnswer: (requestId: string, value: string) => void;
  /** Esc cancels the prompt and stops the waiting command. */
  onCancel: (requestId: string) => void;
}

/**
 * The composer while a command waits on its standard input. It replaces the
 * normal input box so the answer goes to the process rather than into a new
 * chat message; a password prompt masks every typed character.
 */
export const CommandInputPrompt: React.FC<CommandInputPromptProps> = ({
  request,
  onAnswer,
  onCancel,
}) => {
  const theme = useTheme();
  const [value, setValue] = useState("");
  const [submitted, setSubmitted] = useState(false);

  useEffect(() => {
    setValue("");
    setSubmitted(false);
  }, [request.requestId]);

  useInput((input, key) => {
    if (submitted) return;
    if (key.escape || (key.ctrl && input === "c")) {
      setSubmitted(true);
      onCancel(request.requestId);
      return;
    }
    if (key.return) {
      setSubmitted(true);
      onAnswer(request.requestId, value);
      return;
    }
    if (key.backspace || key.delete) {
      setValue((current) => current.slice(0, -1));
      return;
    }
    if (
      key.ctrl ||
      key.meta ||
      key.tab ||
      key.upArrow ||
      key.downArrow ||
      key.leftArrow ||
      key.rightArrow
    ) {
      return;
    }
    if (input) {
      setValue((current) => current + input);
    }
  });

  if (submitted) {
    return null;
  }

  const shown = request.masked
    ? "\u2022".repeat(value.length)
    : sanitizeTerminalText(value);
  const title = request.masked
    ? t("commandInput.secretTitle")
    : t("commandInput.title");
  const hint = request.masked
    ? t("commandInput.secretHint")
    : t("commandInput.hint");

  return (
    <Box
      {...defaultBoxStyles(theme.accent)}
      marginBottom={1}
      flexDirection="column"
    >
      <Box marginBottom={1}>
        <Text color={theme.accent} bold>
          ?{" "}
        </Text>
        <Text bold>{title}</Text>
      </Box>
      <Box marginLeft={2} flexDirection="column">
        <Box>
          <Text color={theme.accent}>{symbols().selected} </Text>
          <Text bold>{sanitizeTerminalText(request.prompt)}</Text>
        </Box>
        {request.command && (
          <Box marginTop={1}>
            <Text color="gray" dimColor>
              {t("commandInput.command", {
                command: sanitizeTerminalText(request.command),
              })}
            </Text>
          </Box>
        )}
        <Box marginTop={1}>
          <Text color={theme.accent}>{">"} </Text>
          <Text>{shown}</Text>
          <Text color="gray">▊</Text>
        </Box>
        <Box marginTop={1}>
          <Text color="gray" dimColor>
            {hint}
          </Text>
        </Box>
      </Box>
    </Box>
  );
};
