/**
 * The chat models a surface can offer, and the switch between them.
 *
 * The TUI reaches these through a React hook and a full-screen picker; the web
 * UI and any other headless surface needs the same two operations without the
 * terminal's navigation, so the recipe lives here once: the model list, and a
 * switch that leaves the service container and the saved selection in the state
 * the next turn reads.
 */
import {
  defaultConfigPath,
  writeSelectedModelName,
} from "core/config/modelSelection.js";
import { t } from "core/i18n/index.js";
import type {
  ConfigServiceState,
  ModelServiceState,
} from "core/services/types.js";

import {
  DEFAULT_CONTEXT_LENGTH,
  mapProtocolToProvider,
  normalizeApiBase,
  responsesApiFlagFor,
  type ProviderSetup,
} from "../config/providerSetup.js";

import {
  addDeclaredModel,
  readDeclaredModels,
  updateDeclaredModel,
} from "./modelConfigStore.js";

import { SERVICE_NAMES, serviceContainer } from "./index.js";
import { services } from "./index.js";

/** One choice in the list, with the flag that says which one is in use. */
export interface ChatModelOption {
  index: number;
  name: string;
  provider: string;
  current: boolean;
}

/**
 * The chat models the current assistant offers, in the order `switchChatModel`
 * takes an index from.
 * @returns the list, empty when no assistant is loaded.
 */
export function listChatModels(): ChatModelOption[] {
  const current = services.model.getCurrentModelIndex();
  return services.model.getAvailableChatModels().map((model) => ({
    index: model.index,
    name: model.name,
    provider: model.provider,
    current: model.index === current,
  }));
}

/**
 * Move the process to another chat model, the way the /model screen does.
 * @param index - a position in `listChatModels`.
 * @returns the model now in use.
 * @throws when the index is not in the list, or the model service cannot switch.
 */
export async function switchChatModel(index: number): Promise<ChatModelOption> {
  const options = listChatModels();
  const target = options.find((option) => option.index === index);
  if (!target) {
    throw new Error(
      t("services.noChatModelAtIndex", {
        index,
        count: options.length,
      }),
    );
  }

  const state = await services.model.switchModel(index);
  serviceContainer.set<ModelServiceState>(SERVICE_NAMES.MODEL, state);

  const info = services.model.getModelInfo();
  if (info?.name) {
    // A selection that cannot be written down is still the model this process
    // now runs: the terminal's saved choice simply stays as it was.
    try {
      const configState = services.config.getState();
      writeSelectedModelName(
        info.name,
        configState.configPath ?? defaultConfigPath(),
      );
      serviceContainer.set<ConfigServiceState>(SERVICE_NAMES.CONFIG, {
        ...configState,
        selectedModel: info.name,
      });
    } catch (error) {
      const { logger } = await import("core/util/log.js");
      logger.debug("Failed to save the selected model:", error as Error);
    }
  }

  return { ...target, current: true };
}

/**
 * The model ids a provider setup names. The field takes several ids separated
 * by spaces, so one setup can register a whole family under one provider.
 */
export function providerSetupModelIds(setup: ProviderSetup): string[] {
  return setup.model.split(/\s+/).filter((id) => id !== "");
}

/**
 * Write every model a setup names into config.yaml and move the chat onto the
 * first of them. The store validates, writes and reloads the model service, so
 * the entries are selectable the moment this resolves.
 *
 * Adding a model that is already declared updates its entry instead of
 * failing: the wizard is also how a key, URL or provider is corrected, and
 * re-running it must not close on a duplicate-name error nobody can see.
 */
export async function applyProviderSetup(
  setup: ProviderSetup,
): Promise<{ models: string[]; selected: string | null }> {
  const apiBase = normalizeApiBase(setup.protocol, setup.apiBase);
  const provider = mapProtocolToProvider(setup.protocol, apiBase);
  const ids = Array.from(new Set(providerSetupModelIds(setup)));
  const useResponsesApi = responsesApiFlagFor(setup.protocol, apiBase);
  const declared = new Map(
    readDeclaredModels().map((entry) => [entry.name, entry]),
  );

  const fields = {
    provider,
    ...(apiBase ? { apiBase } : {}),
    ...(setup.apiKey ? { apiKey: setup.apiKey } : {}),
    ...(typeof useResponsesApi === "boolean" ? { useResponsesApi } : {}),
  };

  for (const id of ids) {
    const existing = declared.get(id);
    if (existing) {
      // Correcting a URL or key must not demote a model that was also set up
      // for another role, and must not overwrite a hand-tuned context length.
      await updateDeclaredModel(id, {
        ...fields,
        model: id,
        roles: Array.from(new Set([...(existing.roles ?? []), "chat"])),
      });
    } else {
      await addDeclaredModel({
        ...fields,
        name: id,
        model: id,
        roles: ["chat"],
        contextLength: DEFAULT_CONTEXT_LENGTH,
      });
    }
  }

  const options = listChatModels();
  const target = options.find((entry) => ids.includes(entry.name));
  if (!target) {
    throw new Error(
      t("models.reloadFailed", { models: ids.join(", ") || "(none)" }),
    );
  }
  const chosen = await switchChatModel(target.index);
  return { models: ids, selected: chosen.name };
}
