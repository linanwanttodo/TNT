import { t } from "core/i18n/index.js";
import {
  ModelServiceState,
  SERVICE_NAMES,
  UpdateServiceState,
} from "core/services/types.js";
import { getVersion } from "core/startup/version.js";
import { Box, Text } from "ink";
import React from "react";

import { BrandBanner } from "./components/BrandBanner.js";
import { UpdateBanner } from "./components/UpdateBanner.js";
import { useService, useServices } from "./hooks/useService.js";
import { useTerminalSize } from "./hooks/useTerminalSize.js";
import { useTheme } from "./theme/tokens.js";

const IntroMessage: React.FC = () => {
  const theme = useTheme();
  const { columns } = useTerminalSize();
  const { services } = useServices<{ update: UpdateServiceState }>([
    SERVICE_NAMES.UPDATE,
  ]);
  const modelService = useService<ModelServiceState>(SERVICE_NAMES.MODEL);
  // A run with no chat model has nothing to answer with. Say so here, where
  // the reader looks first, and name the command that opens the setup; the
  // first-install wizard covers the case where the config is missing
  // entirely, this covers a cancelled or emptied one.
  const modelMissing =
    modelService.state === "error" ||
    (modelService.state === "ready" && !modelService.value?.model);

  return (
    <Box
      flexDirection="column"
      alignItems="center"
      width={columns}
      paddingX={1}
      paddingY={1}
    >
      {/* The model and workspace are already in the status bar. */}
      <BrandBanner version={getVersion()} />
      <UpdateBanner state={services.update} />
      {modelMissing ? (
        <Box marginTop={1}>
          <Text color={theme.accent}>{t("intro.noModel")}</Text>
        </Box>
      ) : null}
    </Box>
  );
};

export { IntroMessage };
