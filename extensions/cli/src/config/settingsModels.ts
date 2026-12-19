import { AssistantUnrolled, ModelConfig } from "@tnt/config-yaml";
import { SettingsService } from "core/settings/service.js";
import type { SettingsModel } from "core/settings/schema.js";

import { logger } from "../utils/logger.js";

import { env } from "./env.js";
import { loadSettings } from "./settings.js";
import { isProjectTrusted } from "./trust.js";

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

/**
 * Merge unified-settings models into the CLI runtime model table
 * (external audit I17: settings.models used to have no runtime
 * consumer — a model added in the settings UI passed name validation
 * yet could never be selected or run).
 *
 * Settings entries win by name over config.yaml entries (the same
 * precedence loadSettings documents); new names append. apiKeys are
 * resolved through the settings service: plaintext and $env refs
 * (process env > global .env > project .env files) and the shared
 * providers.<provider> fallback all work. A $secret reference points
 * into the editor's secret storage, which the CLI process cannot read
 * (no shared secret store exists); such a model is still listed and
 * selectable, but a warning names it and its key stays unset until the
 * entry uses $env or a plaintext key in the user layer.
 */
export async function mergeSettingsModels(
  config: AssistantUnrolled,
  cwd: string = process.cwd(),
): Promise<AssistantUnrolled> {
  // Runs the one-time migration and applies settings env first.
  loadSettings(cwd);
  const service = new SettingsService({
    globalDir: env.continueHome,
    cwd,
    isProjectTrusted,
  });
  const { settings, errors } = service.load();
  for (const error of errors) {
    if (error.key.startsWith("models")) {
      logger.warn("Ignoring invalid settings model field", error);
    }
  }
  const entries = settings.models ?? [];
  if (entries.length === 0) return config;

  const models: (ModelConfig | null)[] = [...(config.models ?? [])];
  for (const entry of entries) {
    const converted = await convertSettingsModel(service, settings, entry);
    if (!converted) continue;
    const index = models.findIndex((model) => model?.name === converted.name);
    if (index >= 0) models[index] = converted;
    else models.push(converted);
  }
  return { ...config, models };
}

async function convertSettingsModel(
  service: SettingsService,
  settings: ReturnType<SettingsService["load"]>["settings"],
  entry: SettingsModel,
): Promise<ModelConfig | null> {
  if (!entry.provider || !entry.model) {
    logger.warn(
      "Skipping settings model without provider/model; it cannot run",
      { name: entry.name },
    );
    console.warn(
      `Warning: settings model "${entry.name}" has no provider/model and was skipped.`,
    );
    return null;
  }
  const providerEntry = settings.providers?.[entry.provider];
  const apiKey = await service.resolveModelApiKey(entry);
  if (
    apiKey === undefined &&
    (isSecretRef(entry.apiKey) || isSecretRef(providerEntry?.apiKey))
  ) {
    console.warn(
      `Warning: settings model "${entry.name}" uses a $secret apiKey stored in the editor's secret storage, ` +
        "which the CLI cannot read. The model is listed but has no key in the CLI; " +
        'use {"$env": "NAME"} or a plaintext apiKey in the user settings layer for CLI use.',
    );
  }
  const roles = (entry.roles ?? []).filter((role) => MODEL_ROLES.has(role));
  const completionOptions = isRecord(entry.completionOptions)
    ? entry.completionOptions
    : undefined;
  const model: ModelConfig = {
    name: entry.name,
    provider: entry.provider,
    model: entry.model,
    apiBase: entry.apiBase ?? providerEntry?.apiBase,
    apiKey,
    ...(roles.length > 0 ? { roles: roles as ModelConfig["roles"] } : {}),
    ...(convertCapabilities(entry.capabilities)
      ? { capabilities: convertCapabilities(entry.capabilities) }
      : {}),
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
    sourceFile: "settings.json",
  };
  return model;
}
