import { t } from "core/i18n/index.js";
import { Box, Text } from "ink";
import React from "react";

import type { UpdateServiceState } from "../../services/types.js";
import { UpdateStatus } from "../../services/types.js";
import { useTheme } from "../theme/tokens.js";

/** Bar cells; the percentage is the number the reader can check it against. */
const BAR_CELLS = 18;

/**
 * The update status sits under the startup banner. The installed version is
 * already in the banner, so this row only appears when there is something to
 * say: an available version, progress while it installs, the outcome, or a
 * failure. It never takes over the screen or the input focus.
 */
export const UpdateBanner: React.FC<{
  state: UpdateServiceState | undefined;
}> = ({ state }) => {
  const theme = useTheme();
  if (!state) return null;

  const current = state.currentVersion;
  const latest = state.latestVersion ?? current;

  if (
    state.status === UpdateStatus.IDLE &&
    state.isUpdateAvailable &&
    state.latestVersion
  ) {
    return (
      <Box
        flexDirection="column"
        alignItems="center"
        width="100%"
        marginTop={1}
      >
        <Text color={theme.claudeShimmer} wrap="truncate">
          {t("update.bannerAvailable", { current, latest })}
        </Text>
      </Box>
    );
  }

  if (state.status === UpdateStatus.UPDATING) {
    const percent = Math.max(0, Math.min(100, state.progress ?? 0));
    const filled = Math.round((percent / 100) * BAR_CELLS);
    const bar = `${"█".repeat(filled)}${"░".repeat(BAR_CELLS - filled)}`;
    return (
      <Box
        flexDirection="column"
        alignItems="center"
        width="100%"
        marginTop={1}
      >
        <Box>
          <Text color={theme.claudeShimmer}>{bar}</Text>
          <Text color={theme.text.secondary}>
            {" "}
            {t("update.bannerUpdating", { current, latest })} · {percent}%
          </Text>
        </Box>
        <Text color={theme.text.subtle}>{t("update.restartingWhenDone")}</Text>
      </Box>
    );
  }

  if (state.status === UpdateStatus.UPDATED) {
    return (
      <Box
        flexDirection="column"
        alignItems="center"
        width="100%"
        marginTop={1}
      >
        <Text color={theme.status.success} wrap="truncate">
          {t("update.bannerUpdated", { current, latest })}
        </Text>
      </Box>
    );
  }

  if (state.status === UpdateStatus.ERROR) {
    return (
      <Box
        flexDirection="column"
        alignItems="center"
        width="100%"
        marginTop={1}
      >
        <Text color={theme.status.error} wrap="truncate">
          {t("update.bannerFailed", {
            reason: state.error?.message || state.message || t("update.failed"),
          })}
        </Text>
      </Box>
    );
  }

  return null;
};
