import fs from "fs";
import path from "path";

import { writeFileAtomically } from "core/util/atomicWrite.js";
import { setConfigFilePermissions } from "core/util/paths.js";
import { SettingsService } from "core/settings/service.js";
import YAML from "yaml";

import { t } from "../i18n/index.js";
import { logger } from "../utils/logger.js";

import { env } from "./env.js";
import { loadSettings } from "./settings.js";

/**
 * The selected model is one setting (`model` in settings.json) shared by
 * the CLI and the GUI. The legacy `model:` key in config.yaml is read as
 * the dual-read fallback for the compatibility window and is no longer
 * written for the default config; an explicitly named config file
 * (`--config`) keeps its own selection in that file, as before.
 */
export function defaultConfigPath(): string {
  return path.join(env.continueHome, "config.yaml");
}

function isDefaultConfig(file: string): boolean {
  return path.resolve(file) === path.resolve(defaultConfigPath());
}

function readYamlModelName(file: string): string | null {
  try {
    if (!fs.existsSync(file)) return null;
    const parsed: unknown = YAML.parse(fs.readFileSync(file, "utf-8"));
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
      return null;
    }
    const selected = (parsed as Record<string, unknown>).model;
    return typeof selected === "string" && selected.trim()
      ? selected.trim()
      : null;
  } catch (error) {
    logger.warn("Failed to read the selected model", { error, path: file });
    return null;
  }
}

export function readSelectedModelName(
  file: string = defaultConfigPath(),
): string | null {
  if (!isDefaultConfig(file)) return readYamlModelName(file);
  // loadSettings already merges the legacy config.yaml model underneath
  // settings, so this is the single exit both surfaces read.
  return loadSettings().model ?? readYamlModelName(file);
}

function declaredYamlModels(file: string): string[] {
  try {
    const doc = YAML.parseDocument(fs.readFileSync(file, "utf-8"));
    const models = doc.get("models");
    return YAML.isSeq(models)
      ? models.items
          .map((model) => (YAML.isMap(model) ? model.get("name") : null))
          .filter((name): name is string => typeof name === "string")
      : [];
  } catch {
    return [];
  }
}

export function writeSelectedModelName(
  modelName: string,
  file: string = defaultConfigPath(),
): void {
  if (!isDefaultConfig(file)) {
    writeYamlSelectedModelName(modelName, file);
    return;
  }

  const settings = loadSettings();
  // Name validation only: settings.models names are accepted here, but
  // the CLI runtime model table is still generated from config.yaml, so
  // a settings-only model passes this check yet cannot actually be
  // selected/run in the CLI yet (re-audit #20). Do not read this as
  // "settings models are usable in the CLI".
  const declared = new Set([
    ...(settings.models ?? []).map((model) => model.name),
    ...declaredYamlModels(file),
  ]);
  if (declared.size > 0 && !declared.has(modelName)) {
    throw new Error(
      t("config.selectedModelUnknown", { model: modelName, path: file }),
    );
  }

  // Writes go to settings only; config.yaml stays as the read fallback.
  new SettingsService({ globalDir: env.continueHome }).writeValue(
    "model",
    modelName,
    { layer: "user" },
  );
}

function writeYamlSelectedModelName(modelName: string, file: string): void {
  if (!fs.existsSync(file)) {
    throw new Error(t("config.selectedModelFileMissing", { path: file }));
  }

  const doc = YAML.parseDocument(fs.readFileSync(file, "utf-8"));
  const declared = declaredYamlModels(file);
  if (!declared.includes(modelName)) {
    throw new Error(
      t("config.selectedModelUnknown", { model: modelName, path: file }),
    );
  }

  doc.set("model", modelName);
  writeFileAtomically(file, doc.toString());
  setConfigFilePermissions(file);
}
