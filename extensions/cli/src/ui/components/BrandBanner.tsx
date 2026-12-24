import { t } from "core/i18n/index.js";
import { Box, Text } from "ink";
import React from "react";

import { SERVICE_NAMES } from "../../services/types.js";
import type { ModelServiceState } from "../../services/types.js";
import { useServices } from "../hooks/useService.js";
import { useTerminalSize } from "../hooks/useTerminalSize.js";
import { useTheme } from "../theme/tokens.js";

import { getThinkingDepth } from "./BottomStatusBar.js";

/**
 * The intro header: a centered four-row wordmark with just the facts the
 * reader needs on entry - version, model and where to find help. No frame,
 * no fields, no hint pane.
 */
const LOGO_ROWS = [
  "███████  ██   ██  ███████",
  " █████   ███  ██   █████ ",
  "  ███    ██ █ ██    ███  ",
  "  ███    ██  ███    ███  ",
];

const COMPACT_LOGO_ROWS = ["▀██▀ █▄ █ ▀██▀", " ██  █ ▀█  ██ "];

const WIDE_LOGO_MIN_COLUMNS = 30;
const COMPACT_LOGO_MIN_COLUMNS = 20;

interface BrandBannerProps {
  version: string;
}

export const BrandBanner: React.FC<BrandBannerProps> = ({ version }) => {
  const theme = useTheme();
  const { columns } = useTerminalSize();
  const model = useServices<{ model: ModelServiceState }>([SERVICE_NAMES.MODEL])
    .services.model?.model;

  const modelName = model?.name || model?.model || "—";
  const thinking = getThinkingDepth(model);
  const logo =
    columns >= WIDE_LOGO_MIN_COLUMNS
      ? LOGO_ROWS
      : columns >= COMPACT_LOGO_MIN_COLUMNS
        ? COMPACT_LOGO_ROWS
        : [];
  const logoColor = process.env.NO_COLOR ? undefined : theme.claudeShimmer;

  return (
    <Box flexDirection="column" alignItems="center" width="100%">
      {logo.length > 0 ? (
        <Box flexDirection="column" alignItems="center">
          {logo.map((row, index) => (
            <Text key={index} color={logoColor}>
              {row}
            </Text>
          ))}
        </Box>
      ) : null}
      <Box
        flexDirection="column"
        alignItems="center"
        marginTop={logo.length > 0 ? 1 : 0}
      >
        <Text bold wrap="truncate">{`TNT CLI v${version}`}</Text>
        <Text color={theme.text.secondary} wrap="truncate-middle">
          {modelName}
          {thinking ? ` · ${thinking}` : ""}
        </Text>
        <Text color={theme.text.secondary} wrap="truncate">
          {t("intro.helpHint")}
        </Text>
      </Box>
    </Box>
  );
};
