import { Text } from "ink";
import React from "react";

import { t } from "../../i18n/index.js";
import { useSessionSaveFailure } from "../hooks/useSessionSaveFailure.js";
import { useTheme } from "../theme/tokens.js";

/** One status-bar segment for a transcript that could not be written. */
export const SessionSaveWarning: React.FC = () => {
  const failure = useSessionSaveFailure();
  const theme = useTheme();
  if (!failure) return null;

  const reason =
    failure.message.length > 48
      ? `${failure.message.slice(0, 44)}...`
      : failure.message;
  return (
    <Text color={theme.status.error} wrap="truncate-end">
      {` ${t("session.saveFailedStatus", { reason })}`}
    </Text>
  );
};
