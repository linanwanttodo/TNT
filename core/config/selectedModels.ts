import { ModelRole } from "@tnt/config-yaml";

import { TntConfig, ILLM } from "..";
import { LLMConfigurationStatuses } from "../llm/constants";
import {
  GlobalContext,
  GlobalContextModelSelections,
} from "../util/GlobalContext";

export function rectifySelectedModelsFromGlobalContext(
  continueConfig: TntConfig,
  profileId: string,
  settingsDefaultModel?: string,
): TntConfig {
  const configCopy = { ...continueConfig };

  const globalContext = new GlobalContext();
  const currentSelectedModels = globalContext.get("selectedModelsByProfileId");
  const currentForProfile: GlobalContextModelSelections =
    currentSelectedModels?.[profileId] ?? {};

  let fellBack = false;

  // summarize not implemented yet
  const roles: ModelRole[] = [
    "autocomplete",
    "apply",
    "edit",
    "embed",
    "rerank",
    "chat",
    "commitMessage",
  ];

  for (const role of roles) {
    let newModel: ILLM | null = null;
    // settings.model is the cross-surface default chat model (the CLI
    // writes it on /model, the editor writes it on picker selection), so
    // it wins over the legacy per-profile record when it still resolves.
    const currentSelection =
      role === "chat" &&
      settingsDefaultModel &&
      continueConfig.modelsByRole.chat.some(
        (m) => m.title === settingsDefaultModel,
      )
        ? settingsDefaultModel
        : (currentForProfile[role] ?? null);

    if (currentSelection) {
      const match = continueConfig.modelsByRole[role].find(
        (m) => m.title === currentSelection,
      );
      if (match) {
        newModel = match;
      }
    }

    // The commit-message role is opt-in: without an explicit selection it
    // stays null so generation falls back to the selected chat model
    // (and says so) instead of silently using the first listed model.
    if (
      !newModel &&
      role !== "commitMessage" &&
      continueConfig.modelsByRole[role].length > 0
    ) {
      newModel = continueConfig.modelsByRole[role][0];
    }

    if (!(currentSelection === (newModel?.title ?? null))) {
      fellBack = true;
    }

    // Currently only check for configuration status for apply
    if (
      role === "apply" &&
      newModel?.getConfigurationStatus() !== LLMConfigurationStatuses.VALID
    ) {
      continue;
    }

    configCopy.selectedModelByRole[role] = newModel;
  }

  // In the case shared config wasn't respected,
  // Rewrite the shared config
  if (fellBack) {
    globalContext.update("selectedModelsByProfileId", {
      ...currentSelectedModels,
      [profileId]: Object.fromEntries(
        Object.entries(configCopy.selectedModelByRole).map(([key, value]) => [
          key,
          value?.title ?? null,
        ]),
      ),
    });
  }

  return configCopy;
}
