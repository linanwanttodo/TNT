import { AssistantUnrolled } from "@tnt/config-yaml";
import { mergeSettingsModelsIntoConfig } from "core/settings/settingsModels.js";
import { env } from "core/util/env.js";

import { t } from "../i18n/index.js";
import { logger } from "../utils/logger.js";

import { loadSettings } from "./settings.js";
import { isProjectTrusted } from "./trust.js";

/**
 * Merge unified-settings models into the CLI runtime model table. The
 * conversion, precedence (settings win by name), and key resolution live
 * in core so the editor and the CLI cannot drift: plaintext, $env, and
 * $secret (through the shared secret store under the global directory,
 * the same store the settings page writes) all resolve here.
 */
export async function mergeSettingsModels(
  config: AssistantUnrolled,
  cwd: string = process.cwd(),
): Promise<AssistantUnrolled> {
  // Runs the one-time migration and applies settings env first.
  loadSettings(cwd);
  const result = await mergeSettingsModelsIntoConfig(config, {
    globalDir: env.continueHome,
    cwd,
    isProjectTrusted,
  });
  for (const warning of result.warningDetails) {
    logger.warn(warning.message);
    if (warning.kind === "missingProviderModel") {
      console.warn(
        t("settings.modelMissingProviderModel", { name: warning.name }),
      );
    } else if (warning.kind === "missingSecretApiKey") {
      console.warn(t("settings.modelSecretApiKey", { name: warning.name }));
    }
  }
  return result.config;
}
