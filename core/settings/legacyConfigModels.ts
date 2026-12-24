import fs from "fs";
import path from "path";

import YAML from "yaml";

/**
 * Legacy config.yaml models for the unified settings view. The CLI writes
 * model definitions to `config.yaml` and the selection to `settings.json`;
 * the runtime table already merges both (see `mergeSettingsModelsIntoConfig`),
 * and this is the same aggregation for the settings view both surfaces read,
 * so a model defined only in config.yaml is not missing from the editor.
 *
 * Settings entries win by name; the legacy file is never written here.
 */
export interface LegacyConfigModels {
  models?: Record<string, unknown>[];
  model?: string;
  providers?: Record<string, unknown>;
}

const cache = new Map<string, { mtimeMs: number; value: LegacyConfigModels }>();

export function readLegacyConfigModels(globalDir: string): LegacyConfigModels {
  const file = path.join(globalDir, "config.yaml");
  try {
    const stat = fs.statSync(file);
    const cached = cache.get(file);
    if (cached && cached.mtimeMs === stat.mtimeMs) {
      return cached.value;
    }
    const parsed: unknown = YAML.parse(fs.readFileSync(file, "utf-8"));
    const record =
      parsed && typeof parsed === "object" && !Array.isArray(parsed)
        ? (parsed as Record<string, unknown>)
        : {};
    const value: LegacyConfigModels = {
      models: Array.isArray(record.models)
        ? (record.models.filter(
            (model): model is Record<string, unknown> =>
              !!model &&
              typeof model === "object" &&
              typeof (model as Record<string, unknown>).name === "string",
          ) as Record<string, unknown>[])
        : undefined,
      model:
        typeof record.model === "string" && record.model.trim()
          ? record.model.trim()
          : undefined,
      providers:
        record.providers &&
        typeof record.providers === "object" &&
        !Array.isArray(record.providers)
          ? (record.providers as Record<string, unknown>)
          : undefined,
    };
    cache.set(file, { mtimeMs: stat.mtimeMs, value });
    return value;
  } catch {
    return {};
  }
}

export function mergeLegacyConfigModels<T extends Record<string, unknown>>(
  settings: T,
  globalDir: string,
): T {
  const legacy = readLegacyConfigModels(globalDir);
  const merged: Record<string, unknown> = { ...settings };
  if (legacy.models?.length) {
    const byName = new Map<string, Record<string, unknown>>();
    for (const model of legacy.models) {
      byName.set(String(model.name), model);
    }
    for (const model of Array.isArray(merged.models)
      ? (merged.models as Record<string, unknown>[])
      : []) {
      if (model && typeof model.name === "string") {
        byName.set(model.name, model);
      }
    }
    merged.models = [...byName.values()];
  }
  if (!merged.model && legacy.model) {
    merged.model = legacy.model;
  }
  if (!merged.providers && legacy.providers) {
    merged.providers = legacy.providers;
  }
  return merged as T;
}
