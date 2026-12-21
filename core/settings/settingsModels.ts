import type { AssistantUnrolled, ModelConfig } from "@tnt/config-yaml";

import type { SettingsModel, TntSettings } from "./schema";
import type { SecretStorePort } from "./secrets";
import { SettingsService } from "./service";
import { createSharedSecretStore } from "./sharedSecretStore";

/**
 * Unified-settings models in the runtime model table, shared by every
 * surface: the editor merges them into the loaded config so the model
 * picker offers them and a turn can run on them, and the CLI merges them
 * into its own table the same way. One conversion, one precedence rule
 * (settings win by name over config-file entries, new names append), one
 * key resolution path (plaintext / $env / $secret through the shared
 * secret store) — the surfaces cannot drift apart.
 */

const MODEL_ROLES = new Set([
  "chat",
  "autocomplete",
  "embed",
  "rerank",
  "edit",
  "apply",
  "summarize",
  "subagent",
  "search",
]);

/** Marker stamped on converted entries; serialization keys off it. */
export const SETTINGS_MODEL_SOURCE_FILE = "settings.json";

function isRecord(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === "object" && !Array.isArray(value);
}

function isSecretRef(value: unknown): boolean {
  return isRecord(value) && typeof value.$secret === "string";
}

/** Settings capabilities may be a list or a {capability: true} record. */
function convertCapabilities(
  value: unknown,
): ModelConfig["capabilities"] | undefined {
  if (Array.isArray(value)) {
    const list = value.filter(
      (entry): entry is string => typeof entry === "string",
    );
    return list.length > 0 ? (list as ModelConfig["capabilities"]) : undefined;
  }
  if (isRecord(value)) {
    const list = Object.entries(value)
      .filter(([, enabled]) => enabled === true)
      .map(([name]) => name);
    return list.length > 0 ? (list as ModelConfig["capabilities"]) : undefined;
  }
  return undefined;
}

export type SettingsModelWarning =
  | { kind: "invalidModelField"; message: string }
  | { kind: "missingProviderModel"; name: string; message: string }
  | { kind: "missingSecretApiKey"; name: string; message: string };

export interface SettingsModelsMergeResult {
  config: AssistantUnrolled;
  /** Human-readable, secret-free problems (skipped or keyless models). */
  warnings: string[];
  /**
   * Typed forms of `warnings`, so hosts can localize the copy while core
   * stays i18n-free.
   */
  warningDetails: SettingsModelWarning[];
  /** settings.model, when set: the cross-surface default chat model. */
  defaultModelName?: string;
  /** Names that came from settings (for selection/serialization logic). */
  settingsModelNames: string[];
}

/**
 * Merge settings models into an unrolled config. Never throws on a bad
 * settings file: load errors for model fields and unusable entries come
 * back as warnings and the config-file models keep working.
 */
export async function mergeSettingsModelsIntoConfig(
  config: AssistantUnrolled,
  options: {
    globalDir: string;
    cwd?: string;
    secretStore?: SecretStorePort;
    isProjectTrusted?: (cwd: string) => boolean;
  },
): Promise<SettingsModelsMergeResult> {
  const warningDetails: SettingsModelWarning[] = [];
  let settings: TntSettings;
  let service: SettingsService;
  try {
    service = new SettingsService({
      globalDir: options.globalDir,
      cwd: options.cwd,
      // Default to the shared store so $secret resolves identically in
      // every process; a host may inject a store that also falls back to
      // a legacy location.
      secretStore:
        options.secretStore ?? createSharedSecretStore(options.globalDir),
      isProjectTrusted: options.isProjectTrusted,
    });
    const loaded = service.load();
    settings = loaded.settings;
    for (const error of loaded.errors) {
      if (error.key.startsWith("models")) {
        warningDetails.push({
          kind: "invalidModelField",
          message: `Ignoring invalid settings model field ${error.key}: ${error.message}`,
        });
      }
    }
  } catch {
    return {
      config,
      warnings: warningDetails.map((warning) => warning.message),
      warningDetails,
      settingsModelNames: [],
    };
  }

  const entries = settings.models ?? [];
  const defaultModelName =
    typeof settings.model === "string" && settings.model
      ? settings.model
      : undefined;
  if (entries.length === 0) {
    return {
      config,
      warnings: warningDetails.map((warning) => warning.message),
      warningDetails,
      defaultModelName,
      settingsModelNames: [],
    };
  }

  const models: (ModelConfig | null)[] = [...(config.models ?? [])];
  const settingsModelNames: string[] = [];
  for (const entry of entries) {
    const converted = await convertSettingsModel(
      service,
      settings,
      entry,
      warningDetails,
    );
    if (!converted) continue;
    settingsModelNames.push(converted.name);
    const index = models.findIndex((model) => model?.name === converted.name);
    if (index >= 0) models[index] = converted;
    else models.push(converted);
  }
  return {
    config: { ...config, models },
    warnings: warningDetails.map((warning) => warning.message),
    warningDetails,
    defaultModelName,
    settingsModelNames,
  };
}

async function convertSettingsModel(
  service: SettingsService,
  settings: TntSettings,
  entry: SettingsModel,
  warningDetails: SettingsModelWarning[],
): Promise<ModelConfig | null> {
  if (!entry.provider || !entry.model) {
    warningDetails.push({
      kind: "missingProviderModel",
      name: entry.name,
      message: `Settings model "${entry.name}" has no provider/model and was skipped.`,
    });
    return null;
  }
  const providerEntry = settings.providers?.[entry.provider];
  const apiKey = await service.resolveModelApiKey(entry);
  if (
    apiKey === undefined &&
    (isSecretRef(entry.apiKey) || isSecretRef(providerEntry?.apiKey))
  ) {
    warningDetails.push({
      kind: "missingSecretApiKey",
      name: entry.name,
      message:
        `Settings model "${entry.name}" references a $secret apiKey that is not in the shared secret store; ` +
        "the model is listed but has no key until the secret is saved again from the settings page.",
    });
  }
  const roles = (entry.roles ?? []).filter((role) => MODEL_ROLES.has(role));
  const completionOptions = isRecord(entry.completionOptions)
    ? entry.completionOptions
    : undefined;
  const capabilities = convertCapabilities(entry.capabilities);
  const model: ModelConfig = {
    name: entry.name,
    provider: entry.provider,
    model: entry.model,
    apiBase: entry.apiBase ?? providerEntry?.apiBase,
    apiKey,
    ...(roles.length > 0 ? { roles: roles as ModelConfig["roles"] } : {}),
    ...(capabilities ? { capabilities } : {}),
    ...(completionOptions
      ? {
          defaultCompletionOptions:
            completionOptions as ModelConfig["defaultCompletionOptions"],
        }
      : {}),
    ...(isRecord(entry.requestOptions)
      ? {
          requestOptions: entry.requestOptions as ModelConfig["requestOptions"],
        }
      : {}),
    ...(isRecord(entry.chatOptions)
      ? { chatOptions: entry.chatOptions as ModelConfig["chatOptions"] }
      : {}),
    ...(typeof entry.contextLength === "number"
      ? { contextLength: entry.contextLength }
      : {}),
    sourceFile: SETTINGS_MODEL_SOURCE_FILE,
  };
  return model;
}
