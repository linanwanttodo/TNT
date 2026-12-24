import { t } from "core/i18n/index.js";
import { Text } from "ink";
import React from "react";

interface RemoteModeBadgeProps {
  isRemoteMode?: boolean;
}

/**
 * The remote-mode marker stays in the composer and status rows: update
 * notices moved to the intro banner, so this is the only badge those rows
 * still carry.
 */
export const RemoteModeBadge: React.FC<RemoteModeBadgeProps> = ({
  isRemoteMode = false,
}) => {
  if (!isRemoteMode) return null;
  return <Text color="cyan">{t("intro.remoteMode")}</Text>;
};
